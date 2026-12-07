// Package mcp is the MCP servers module: MCP servers a host gives its threads' agents.
package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"
	"go.uber.org/fx"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/threadmcp"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

// Module is the MCP servers module, for a host to run.
var Module = module.Module{
	Name:        "mcp",
	Title:       "MCP servers",
	Description: "MCP servers to give the agents of this host's threads, for every thread or for chosen projects.",
	Default:     true,
	Option: fx.Options(
		fx.Provide(newService),
		module.Provide((*service).contribution),
		fx.Invoke(func(lc fx.Lifecycle, s *service, browser module.Browser, server module.Server) {
			s.browser, s.server = browser, server
			lc.Append(fx.StartStopHook(s.start, s.stop))
		}),
	),
}

type row struct {
	ID   string `gorm:"primaryKey"`
	Data []byte
}

func (row) TableName() string { return "mcp_servers" }

type service struct {
	inabav1connect.UnimplementedMcpServiceHandler
	db *gorm.DB
	// For the host's projects, whose folders may have MCP servers to import.
	threads module.Threads

	// The loopback proxy agents reach signed-in servers through, and the secret in its paths.
	listener net.Listener
	secret   string
	// The module's own tools for agents (agent.go), the thread's browser to sign in in, and the
	// inaba-server the sign-in comes back through.
	tools   *threadmcp.Server
	browser module.Browser
	server  module.Server

	mu       sync.Mutex
	settings *inabav1.McpSettings
	servers  map[string]*inabav1.McpServer
	// signIns are the host's sign-ins, by server id.
	signIns map[string]*signIn
	// pending are the sign-ins waiting for the browser, by state.
	pending map[string]*pending
	// probing are the servers being asked whether they want a sign-in.
	probing map[string]bool
	// refreshing is a lock per server id, so a slow token endpoint holds up only its own server's calls.
	refreshing sync.Map
}

func newService(store module.Store, threads module.Threads) (*service, error) {
	s := &service{db: store.DB, threads: threads, settings: &inabav1.McpSettings{}, servers: map[string]*inabav1.McpServer{}, signIns: map[string]*signIn{}, pending: map[string]*pending{}, probing: map[string]bool{}}
	if s.db == nil {
		return s, nil
	}
	if _, err := module.LoadSettings(s.db, settingsTable, s.settings); err != nil {
		return nil, err
	}
	if err := s.db.AutoMigrate(&row{}); err != nil {
		return nil, err
	}
	var rows []row
	if err := s.db.Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		m := &inabav1.McpServer{}
		if err := proto.Unmarshal(r.Data, m); err != nil {
			return nil, err
		}
		s.servers[m.Id] = m
	}
	return s, s.loadSignIns()
}

func (s *service) contribution() module.Contribution {
	return module.Contribution{
		Services:   func(server *connect.Server) { inabav1connect.RegisterMcpServiceHandler(server, s) },
		MCPServers: s.forThread,
		Routes:     map[string]http.Handler{"GET " + callbackPath: http.HandlerFunc(s.serveCallback)},
	}
}

// forThread is the servers that apply to the thread, as an agent takes them, less those its project goes without.
func (s *service) forThread(thread *inabav1.Thread, project *inabav1.Project) []provider.MCPServer {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []provider.MCPServer
	for _, m := range s.sorted() {
		if !m.Enabled || (len(m.ProjectIds) > 0 && !slices.Contains(m.ProjectIds, thread.GetProjectId())) || slices.Contains(project.GetTools().GetOffMcpServers(), m.Id) {
			continue
		}
		// One that asks for a sign-in the host does not have is left out: given as it is, it answers the agent
		// 401, and the agent's own CLI asks the person to sign in to it, where the host's sign-in is the one that counts.
		if s.signIns[m.Id] == nil && m.SignIn == inabav1.McpSignIn_MCP_SIGN_IN_SIGNED_OUT {
			continue
		}
		address := m.Url
		if s.signIns[m.Id] != nil && s.listener != nil {
			address = s.proxyURL(m.Id)
		}
		out = append(out, provider.MCPServer{Name: m.Name, Command: m.Command, Args: m.Args, Env: m.Env, URL: address, Headers: m.Headers})
	}
	return append(out, s.agentTools(thread)...)
}

func (s *service) start() error {
	if err := s.startProxy(); err != nil {
		return err
	}
	tools, err := threadmcp.Serve(s.agentServer)
	if err != nil {
		s.stopProxy()
		return fmt.Errorf("could not open the agents' MCP server tools: %w", err)
	}
	s.tools = tools
	return nil
}

func (s *service) stop() {
	if s.tools != nil {
		_ = s.tools.Close()
	}
	s.stopProxy()
}

// sorted is the servers oldest first; the caller holds s.mu.
func (s *service) sorted() []*inabav1.McpServer {
	out := make([]*inabav1.McpServer, 0, len(s.servers))
	for _, m := range s.servers {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b *inabav1.McpServer) int { return a.CreatedAt.AsTime().Compare(b.CreatedAt.AsTime()) })
	return out
}

// check reports what makes a server unusable, or one name used twice.
func (s *service) check(m *inabav1.McpServer) error {
	bad := func(msg string) error { return connect.NewError(connect.CodeInvalidArgument, msg) }
	if strings.TrimSpace(m.Name) == "" {
		return bad("an MCP server needs a name")
	}
	if (m.Command == "") == (m.Url == "") {
		return bad("an MCP server is a command or an address: set one of them")
	}
	if m.Url != "" {
		if u, err := url.Parse(m.Url); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return bad("the address must be http or https")
		}
	}
	for _, other := range s.servers {
		if other.Id != m.Id && other.Name == m.Name {
			return connect.NewError(connect.CodeAlreadyExists, "there is already an MCP server named "+m.Name)
		}
	}
	return nil
}

func cloneServer(m *inabav1.McpServer) *inabav1.McpServer {
	return proto.Clone(m).(*inabav1.McpServer)
}

// shown is the server as callers see it, without its client secret.
func shown(m *inabav1.McpServer) *inabav1.McpServer {
	m = cloneServer(m)
	m.OauthClientSecretSet, m.OauthClientSecret = m.OauthClientSecret != "", ""
	return m
}

func (s *service) save(m *inabav1.McpServer) {
	if s.db == nil {
		return
	}
	data, _ := proto.Marshal(m)
	if err := s.db.Save(&row{ID: m.Id, Data: data}).Error; err != nil {
		slog.Error("could not save an MCP server", "server", m.Id, "error", err.Error())
	}
}

func (s *service) ListMcpServers(ctx context.Context, _ *inabav1.ListMcpServersRequest) (*inabav1.ListMcpServersResponse, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res := &inabav1.ListMcpServersResponse{}
	for _, m := range s.sorted() {
		res.Servers = append(res.Servers, shown(m))
		if m.Url != "" && m.SignIn == inabav1.McpSignIn_MCP_SIGN_IN_UNSPECIFIED {
			go s.probe(m.Id)
		}
	}
	return res, nil
}

func (s *service) CreateMcpServer(ctx context.Context, req *inabav1.McpServer) (*inabav1.McpServer, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	m := cloneServer(req)
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	m.Id, m.CreatedAt, m.SignIn, m.OauthClientSecretSet = hex.EncodeToString(b), timestamppb.Now(), 0, false
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check(m); err != nil {
		return nil, err
	}
	s.servers[m.Id] = m
	s.save(m)
	go s.probe(m.Id)
	return shown(m), nil
}

func (s *service) UpdateMcpServer(ctx context.Context, req *inabav1.McpServer) (*inabav1.McpServer, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.servers[req.Id]
	if old == nil {
		return nil, connect.NewError(connect.CodeNotFound, "no MCP server "+req.Id)
	}
	m := cloneServer(req)
	m.CreatedAt, m.SignIn, m.OauthClientSecretSet = old.CreatedAt, old.SignIn, false
	if m.OauthClientSecret == "" && m.OauthClientId == old.OauthClientId {
		m.OauthClientSecret = old.OauthClientSecret
	}
	if err := s.check(m); err != nil {
		return nil, err
	}
	// A sign-in is to the address it was made at; what a server asks for is asked again when where or how it is reached changes.
	if m.Url != old.Url {
		s.keepSignIn(m.Id, nil)
	}
	if s.signIns[m.Id] == nil && (m.Url != old.Url || !maps.Equal(m.Headers, old.Headers)) {
		m.SignIn = inabav1.McpSignIn_MCP_SIGN_IN_UNSPECIFIED
	}
	s.servers[m.Id] = m
	s.save(m)
	if m.SignIn == inabav1.McpSignIn_MCP_SIGN_IN_UNSPECIFIED {
		go s.probe(m.Id)
	}
	return shown(m), nil
}

func (s *service) DeleteMcpServer(ctx context.Context, req *inabav1.DeleteMcpServerRequest) (*inabav1.DeleteMcpServerResponse, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.servers[req.Id] == nil {
		return nil, connect.NewError(connect.CodeNotFound, "no MCP server "+req.Id)
	}
	delete(s.servers, req.Id)
	s.keepSignIn(req.Id, nil)
	if s.db != nil {
		_ = s.db.Delete(&row{ID: req.Id}).Error
	}
	return &inabav1.DeleteMcpServerResponse{}, nil
}
