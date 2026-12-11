package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/turns"
)

// /mcp lets other AI agents (Claude Code, Cursor, connectors) use inaba as the person whose token
// they hold: list and read threads, and with threads.act start them, send to them and stop them. It
// takes only KindMCP tokens and OAuth access tokens (oauth.go), as a Bearer token: no cookie, so another site or a rebound name has no
// sign-in to use, and a scoped token works nowhere else (authenticate does not know its kind).

// The scopes a KindMCP token may have, as CreateTokenRequest names them.
const (
	scopeRead = "threads.read"
	scopeAct  = "threads.act"
)

var mcpScopes = []string{scopeRead, scopeAct}

// mcpSettingKey is where the administrator's switch for /mcp is kept in the store.
const mcpSettingKey = "mcp"

type mcpSettings struct {
	Enabled bool `json:"enabled"`
}

const (
	// How long wait_for_thread waits by default, and at most: under what reverse proxies and
	// connectors give a call (Cloudflare's is about 100 s); the client calls again for longer.
	mcpDefaultWait, mcpMaxWait = 50 * time.Second, 110 * time.Second
	// mcpMaxWaits is how many waits one token may have open at once, each polling a host.
	mcpMaxWaits = 4
	// mcpMaxThreads is the most list_threads answers with.
	mcpMaxThreads = 200
)

// mcpOn is whether an administrator allowed MCP connections; off until one does.
func (s *Server) mcpOn() (bool, error) {
	var set mcpSettings
	err := s.store.Setting(mcpSettingKey, &set)
	return set.Enabled, err
}

// mcpOAuth is the public URL OAuth and its discovery documents are built on, "" when there is none
// fit for them: RFC 8414's and RFC 9728's well-known addresses sit at the origin's root, so it has to
// be an https origin with no path.
func (s *Server) mcpOAuth() string {
	base := s.link("")
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return base
}

func (a admin) mcpEndpoint() (*inabav1.McpEndpoint, error) {
	on, err := a.s.mcpOn()
	if err != nil {
		return nil, internal("could not read the settings", err)
	}
	m := &inabav1.McpEndpoint{Settings: &inabav1.McpEndpointSettings{Enabled: on}, Oauth: a.s.mcpOAuth() != ""}
	if base := a.s.link(""); base != "" {
		m.Url = base + "/mcp"
	}
	return m, nil
}

func (a admin) GetMcpEndpoint(ctx context.Context, _ *inabav1.GetMcpEndpointRequest) (*inabav1.McpEndpoint, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	return a.mcpEndpoint()
}

func (a admin) SetMcpEndpoint(ctx context.Context, req *inabav1.McpEndpointSettings) (*inabav1.McpEndpoint, error) {
	if err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	if err := a.s.store.SetSetting(mcpSettingKey, mcpSettings{Enabled: req.Enabled}); err != nil {
		return nil, internal("could not save the settings", err)
	}
	slog.Info("mcp connections switched", "enabled", req.Enabled, "by", userID(ctx))
	if !req.Enabled {
		// Calls under way end too, as an open wait_for_thread would go on for minutes.
		a.s.callsMu.Lock()
		for c := range a.s.calls {
			if c.token.Kind == store.KindMCP || c.token.Kind == store.KindMCPAccess {
				c.cancel()
			}
		}
		a.s.callsMu.Unlock()
	}
	return a.mcpEndpoint()
}

// tokenScopes checks the scopes a token is asked for with, and gives them with threads.read added
// to threads.act, which implies it; nil for none, a token for the whole API.
func (s *Server) tokenScopes(asked []string) ([]string, error) {
	if len(asked) == 0 {
		return nil, nil
	}
	for _, sc := range asked {
		if !slices.Contains(mcpScopes, sc) {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("unknown scope %q; a token is for %s", sc, strings.Join(mcpScopes, " or ")))
		}
	}
	on, err := s.mcpOn()
	if err != nil {
		return nil, internal("could not read the settings", err)
	}
	if !on {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "MCP connections are off on this server; an administrator turns them on")
	}
	if slices.Contains(asked, scopeAct) {
		return []string{scopeRead, scopeAct}, nil
	}
	return []string{scopeRead}, nil
}

// newToken makes owner's token: for the whole API, or with scopes, for /mcp alone.
func (s *Server) newToken(owner, name string, asked []string) (*inabav1.CreateTokenResponse, error) {
	scopes, err := s.tokenScopes(asked)
	if err != nil {
		return nil, err
	}
	var t *store.Token
	var secret string
	if scopes == nil {
		t, secret, err = s.store.NewToken(store.KindAPI, owner, name, 0)
	} else {
		t, secret, err = s.store.NewMCPToken(owner, name, scopes)
	}
	if err != nil {
		return nil, internal("could not save the token", err)
	}
	return &inabav1.CreateTokenResponse{Token: tokenMessage(t), Secret: secret}, nil
}

// mcpHandlers are /mcp and its discovery document, for Handler to mount.
func (s *Server) mcpHandlers() (serveMCP, serveMeta http.HandlerFunc) {
	handler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		p := currentUser(r.Context())
		return s.mcpServer(r.Context(), p.user, p.token)
	}, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, PropagateRequestCancellation: true,
		// inaba-server often runs on loopback behind a reverse proxy, which this check would refuse; with
		// Bearer tokens only, there is no sign-in for a rebound name to use.
		DisableLocalhostProtection: true,
	})
	var serveAuthed http.HandlerFunc
	serveMCP = func(w http.ResponseWriter, r *http.Request) {
		// CORS after the switch, so a preflight too finds nothing while MCP is off.
		if s.mcpServing(w, r) {
			openCORS(serveAuthed)(w, r)
		}
	}
	serveAuthed = func(w http.ResponseWriter, r *http.Request) {
		challenge := "Bearer"
		if base := s.mcpOAuth(); base != "" {
			// Written here rather than by go-sdk's RequireBearerToken, whose Scopes would refuse a read-only token.
			challenge = fmt.Sprintf("Bearer resource_metadata=%q, scope=%q", base+"/.well-known/oauth-protected-resource/mcp", scopeRead)
		}
		secret, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		var t *store.Token
		var u *store.User
		err := store.ErrNotFound
		if bearer {
			t, err = s.store.LookupToken(secret)
		}
		// Only a token made for MCP, or an MCP client's access token (never its grant's refresh token): one
		// for the whole API is refused here, as these are everywhere else.
		if err == nil && t.Kind != store.KindMCP && t.Kind != store.KindMCPAccess {
			err = store.ErrNotFound
		}
		if err == nil {
			u, err = s.store.User(t.Owner)
		}
		// The store's own error stays here: the client is told only to try again.
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			slog.Warn("could not check an MCP token", "error", err)
			http.Error(w, "could not check the token; try again", http.StatusServiceUnavailable)
			return
		}
		if err != nil {
			w.Header().Set("WWW-Authenticate", challenge)
			http.Error(w, "send a token made for MCP clients as a Bearer token", http.StatusUnauthorized)
			return
		}
		s.touch(r, t)
		// Tracked, so revoking the token ends a call under way, a wait included.
		ctx, cancel := context.WithCancel(r.Context())
		defer s.track(ctx, t, cancel)()
		handler.ServeHTTP(w, r.WithContext(context.WithValue(ctx, ctxKey{}, &principal{user: u, token: t})))
	}
	serveMeta = func(w http.ResponseWriter, r *http.Request) {
		base := s.mcpOAuth()
		if base == "" {
			http.NotFound(w, r)
			return
		}
		if !s.mcpServing(w, r) {
			return
		}
		auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
			Resource: base + "/mcp", AuthorizationServers: []string{base}, ScopesSupported: mcpScopes,
			BearerMethodsSupported: []string{"header"}, ResourceName: "inaba",
		}).ServeHTTP(w, r)
	}
	return serveMCP, serveMeta
}

// mcpServing answers 404 while MCP connections are off, and reports whether they are on.
func (s *Server) mcpServing(w http.ResponseWriter, r *http.Request) bool {
	on, err := s.mcpOn()
	if err != nil {
		slog.Warn("could not read whether MCP connections are on", "error", err)
		http.Error(w, "try again", http.StatusServiceUnavailable)
		return false
	}
	if !on {
		http.NotFound(w, r)
	}
	return on
}

// mcpCall is one /mcp request: the person, the token they gave the client, and what it may do.
type mcpCall struct {
	s *Server
	// ctx is the request's, which ends when the token is revoked.
	ctx    context.Context
	user   *store.User
	token  *store.Token
	scopes []string
}

// mcpServer is the tools a token's scopes allow, acting as its owner.
func (s *Server) mcpServer(ctx context.Context, u *store.User, t *store.Token) *mcp.Server {
	c := &mcpCall{s: s, ctx: ctx, user: u, token: t, scopes: t.ScopeList()}
	server := mcp.NewServer(&mcp.Implementation{Name: "inaba", Version: "1"}, nil)
	// Every scoped token has threads.read; threads.act brings it.
	mcp.AddTool(server, &mcp.Tool{Name: "list_hosts", Description: "List the inaba hosts (machines) you can use, and whether each is online."}, c.listHosts)
	mcp.AddTool(server, &mcp.Tool{Name: "list_projects", Description: "List a host's projects: the folders its threads work in."}, c.listProjects)
	mcp.AddTool(server, &mcp.Tool{Name: "list_threads", Description: "List a host's threads, the latest first, with what each is doing; given a project, only its."}, c.listThreads)
	mcp.AddTool(server, &mcp.Tool{Name: "read_thread", Description: "Read a thread's latest turns: what it was asked and what it answered."}, c.readThread)
	mcp.AddTool(server, &mcp.Tool{Name: "wait_for_thread", Description: "Wait until a thread finishes its turn or asks a question, then get its answer. If it is still working when the wait ends, call again."}, c.waitThread)
	if slices.Contains(c.scopes, scopeAct) {
		mcp.AddTool(server, &mcp.Tool{Name: "start_thread", Description: "Start a new thread in a project on a host and give it a task. Its agent works on its own, running commands on that host; follow it with wait_for_thread."}, c.startThread)
		mcp.AddTool(server, &mcp.Tool{Name: "send_message", Description: "Send a message to a thread. If it is busy, the message waits its turn. Refused while someone else drives the thread."}, c.sendMessage)
		mcp.AddTool(server, &mcp.Tool{Name: "stop_thread", Description: "Stop the turn a thread is running. Refused while someone else drives the thread."}, c.stopThread)
	}
	return server
}

// refuse logs a refusal and gives it back as the error the client sees.
func (c *mcpCall) refuse(tool, host, thread, why string) error {
	slog.Info("mcp refused", "tool", tool, "user", c.user.ID, "token", cmp.Or(c.token.GrantID, c.token.ID), "host", host, "thread", thread, "why", why)
	return errors.New(why)
}

// acted is the audit line of an act.
func (c *mcpCall) acted(tool, host, thread string) {
	slog.Info("mcp", "tool", tool, "user", c.user.ID, "token", cmp.Or(c.token.GrantID, c.token.ID), "host", host, "thread", thread)
}

// as is the call's context as its person, for placeOf and grantsOn.
func (c *mcpCall) as() context.Context { return asUser(c.ctx, c.user) }

// host finds a host the person can use, by id or by name. A name is looked for only among the hosts
// listed to them (HostsFor) and must name one; an id is held to placeOf, as everywhere, which also
// admits an administrator to hosts not listed to them.
func (c *mcpCall) host(ref string) (*store.Host, error) {
	if ref == "" {
		return nil, errors.New("name a host, by its id or name, as list_hosts gives them")
	}
	h, err := c.s.store.Host(ref)
	if err == nil && c.s.placeOf(c.as(), h) != "" {
		return h, nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, errors.New("could not read the hosts; try again")
	}
	hosts, err := c.s.store.HostsFor(c.user.ID)
	if err != nil {
		return nil, errors.New("could not read the hosts; try again")
	}
	var found []*store.Host
	for i := range hosts {
		if hosts[i].Name == ref && c.s.placeOf(c.as(), &hosts[i]) != "" {
			found = append(found, &hosts[i])
		}
	}
	switch len(found) {
	case 0:
		return nil, errors.New("no host " + ref)
	case 1:
		return found[0], nil
	}
	return nil, fmt.Errorf("%d hosts are named %s; give its id", len(found), ref)
}

// on calls the host's services as the person, with what of their permissions there the token's scopes
// allow: threads.read none, threads.act only threads-anywhere. Never drive-any, so another's seat holds.
func (c *mcpCall) on(h *store.Host) (context.Context, hostCalls, func(), error) {
	var granted []string
	if slices.Contains(c.scopes, scopeAct) && slices.Contains(c.s.grantsOn(c.as(), h, c.user), rpc.PermThreadsAnywhere) {
		granted = []string{rpc.PermThreadsAnywhere}
	}
	return c.s.callHost(c.ctx, h, c.user.ID, granted, c.token.ID, nil)
}

// hostErr is a host's error as the client reads it.
func hostErr(err error) error { return errors.New(rpc.ErrorMessage(err)) }

type mcpHost struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Place  string `json:"place" jsonschema:"what you are there: owner, manager, member, everyone (a shared host open to all), or admin"`
}
type listHostsIn struct{}
type listHostsOut struct {
	Hosts []mcpHost `json:"hosts"`
}

func (c *mcpCall) listHosts(context.Context, *mcp.CallToolRequest, listHostsIn) (*mcp.CallToolResult, listHostsOut, error) {
	hosts, err := c.s.store.HostsFor(c.user.ID)
	if err != nil {
		return nil, listHostsOut{}, errors.New("could not read the hosts; try again")
	}
	out := listHostsOut{Hosts: []mcpHost{}}
	for i := range hosts {
		place := c.s.placeOf(c.as(), &hosts[i])
		if place == "" {
			continue
		}
		m := c.s.hostFor(c.as(), &hosts[i])
		out.Hosts = append(out.Hosts, mcpHost{ID: m.Id, Name: m.Name, Online: m.Online, Place: place})
	}
	return nil, out, nil
}

type hostIn struct {
	Host string `json:"host" jsonschema:"the host's id or name"`
}
type mcpProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path" jsonschema:"its folder on the host"`
}
type listProjectsOut struct {
	Projects []mcpProject `json:"projects"`
}

func (c *mcpCall) listProjects(_ context.Context, _ *mcp.CallToolRequest, in hostIn) (*mcp.CallToolResult, listProjectsOut, error) {
	h, err := c.host(in.Host)
	if err != nil {
		return nil, listProjectsOut{}, err
	}
	ctx, on, done, err := c.on(h)
	if err != nil {
		return nil, listProjectsOut{}, hostErr(err)
	}
	defer done()
	ps, err := on.projects.ListProjects(ctx, &inabav1.ListProjectsRequest{})
	if err != nil {
		return nil, listProjectsOut{}, hostErr(err)
	}
	out := listProjectsOut{Projects: []mcpProject{}}
	for _, p := range ps.Projects {
		out.Projects = append(out.Projects, mcpProject{ID: p.Id, Name: p.Name, Path: p.Cwd})
	}
	return nil, out, nil
}

type mcpThread struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Project string `json:"project,omitempty" jsonschema:"its project's id"`
	Status  string `json:"status" jsonschema:"idle, running or waiting (for an answer from a person)"`
	Updated string `json:"updated,omitempty" jsonschema:"when it last changed, RFC 3339"`
}

func threadOf(th *inabav1.Thread) mcpThread {
	m := mcpThread{ID: th.Id, Title: th.Title, Project: th.ProjectId, Status: turns.Status(th.Status)}
	if th.UpdatedAt != nil {
		m.Updated = th.UpdatedAt.AsTime().UTC().Format(time.RFC3339)
	}
	return m
}

type listThreadsIn struct {
	Host    string `json:"host" jsonschema:"the host's id or name"`
	Project string `json:"project,omitempty" jsonschema:"a project's id: only its threads"`
	Limit   int    `json:"limit,omitempty" jsonschema:"how many, the latest first; 50 when left out, 200 at most"`
}
type listThreadsOut struct {
	Threads []mcpThread `json:"threads"`
}

func (c *mcpCall) listThreads(_ context.Context, _ *mcp.CallToolRequest, in listThreadsIn) (*mcp.CallToolResult, listThreadsOut, error) {
	h, err := c.host(in.Host)
	if err != nil {
		return nil, listThreadsOut{}, err
	}
	ctx, on, done, err := c.on(h)
	if err != nil {
		return nil, listThreadsOut{}, hostErr(err)
	}
	defer done()
	all, err := on.threads.ListThreads(ctx, &inabav1.ListThreadsRequest{})
	if err != nil {
		return nil, listThreadsOut{}, hostErr(err)
	}
	ths := slices.DeleteFunc(all.Threads, func(th *inabav1.Thread) bool { return in.Project != "" && th.ProjectId != in.Project })
	slices.SortFunc(ths, func(a, b *inabav1.Thread) int { return b.UpdatedAt.AsTime().Compare(a.UpdatedAt.AsTime()) })
	out := listThreadsOut{Threads: []mcpThread{}}
	for _, th := range ths[:min(len(ths), min(cmp.Or(max(in.Limit, 0), 50), mcpMaxThreads))] {
		out.Threads = append(out.Threads, threadOf(th))
	}
	return nil, out, nil
}

type readThreadIn struct {
	Host   string `json:"host" jsonschema:"the host's id or name"`
	Thread string `json:"thread" jsonschema:"the thread's id"`
	Turns  int    `json:"turns,omitempty" jsonschema:"how many of the latest turns; 1 when left out, 20 at most"`
}
type readThreadOut struct {
	mcpThread
	Turns []turns.Turn `json:"turns"`
}

func (c *mcpCall) readThread(_ context.Context, _ *mcp.CallToolRequest, in readThreadIn) (*mcp.CallToolResult, readThreadOut, error) {
	h, err := c.host(in.Host)
	if err != nil {
		return nil, readThreadOut{}, err
	}
	ctx, on, done, err := c.on(h)
	if err != nil {
		return nil, readThreadOut{}, hostErr(err)
	}
	defer done()
	th, err := on.threads.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: in.Thread})
	if err != nil {
		return nil, readThreadOut{}, hostErr(err)
	}
	evs, err := on.threads.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	if err != nil {
		return nil, readThreadOut{}, hostErr(err)
	}
	return nil, readThreadOut{mcpThread: threadOf(th), Turns: turns.Of(evs.Events, max(1, min(in.Turns, 20)))}, nil
}

type waitThreadIn struct {
	Host    string `json:"host" jsonschema:"the host's id or name"`
	Thread  string `json:"thread" jsonschema:"the thread's id"`
	Seconds int    `json:"seconds,omitempty" jsonschema:"how long to wait at most; 50 when left out, 110 at most"`
}
type waitThreadOut struct {
	mcpThread
	// What it answered in its last turn, once that turn is over.
	Answer   string `json:"answer,omitempty"`
	Question string `json:"question,omitempty" jsonschema:"what it is asking; a person answers it in inaba"`
	Error    string `json:"error,omitempty" jsonschema:"why its last turn failed"`
	Note     string `json:"note,omitempty"`
}

// mcpWaits counts the waits open by grant, or token for one not a grant's, at most mcpMaxWaits each.
var mcpWaits = struct {
	sync.Mutex
	open map[string]int
}{open: map[string]int{}}

func (c *mcpCall) waitThread(tctx context.Context, _ *mcp.CallToolRequest, in waitThreadIn) (*mcp.CallToolResult, waitThreadOut, error) {
	h, err := c.host(in.Host)
	if err != nil {
		return nil, waitThreadOut{}, err
	}
	// By grant, so the access tokens a grant is refreshed to share its waits.
	key := cmp.Or(c.token.GrantID, c.token.ID)
	mcpWaits.Lock()
	if mcpWaits.open[key] >= mcpMaxWaits {
		mcpWaits.Unlock()
		return nil, waitThreadOut{}, fmt.Errorf("at most %d waits at once; wait for one to end", mcpMaxWaits)
	}
	mcpWaits.open[key]++
	mcpWaits.Unlock()
	defer func() {
		mcpWaits.Lock()
		if mcpWaits.open[key]--; mcpWaits.open[key] == 0 {
			delete(mcpWaits.open, key)
		}
		mcpWaits.Unlock()
	}()
	ctx, on, done, err := c.on(h)
	if err != nil {
		return nil, waitThreadOut{}, hostErr(err)
	}
	defer done()
	limit := mcpDefaultWait
	if in.Seconds > 0 {
		limit = min(time.Duration(in.Seconds)*time.Second, mcpMaxWait)
	}
	deadline := time.Now().Add(limit)
	for {
		th, err := on.threads.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: in.Thread})
		if err != nil {
			return nil, waitThreadOut{}, hostErr(err)
		}
		if th.Status != inabav1.ThreadStatus_THREAD_STATUS_RUNNING || time.Now().After(deadline) {
			evs, err := on.threads.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
			if err != nil {
				return nil, waitThreadOut{}, hostErr(err)
			}
			out := waitThreadOut{mcpThread: threadOf(th)}
			if last := turns.Of(evs.Events, 1); len(last) > 0 {
				out.Question, out.Error = last[0].Question, last[0].Error
				if th.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
					out.Answer = last[0].Answer
				}
			}
			switch th.Status {
			case inabav1.ThreadStatus_THREAD_STATUS_RUNNING:
				out.Note = "still running; call again to wait longer"
			case inabav1.ThreadStatus_THREAD_STATUS_WAITING:
				// No tool answers a prompt: that is the person's own check.
				out.Note = "it waits for an answer, which a person must give in inaba"
			}
			return nil, out, nil
		}
		select {
		case <-tctx.Done():
			return nil, waitThreadOut{}, tctx.Err()
		case <-ctx.Done():
			return nil, waitThreadOut{}, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// seated refuses an act on a thread someone else drives, saying who; the host holds to the same rule.
func (c *mcpCall) seated(tool string, h *store.Host, thread string) error {
	d := c.s.driver(h.ID, thread)
	if d == "" || d == c.user.ID {
		return nil
	}
	who := "someone else"
	if u, err := c.s.store.User(d); err == nil {
		who = displayName(u)
	}
	return c.refuse(tool, h.ID, thread, who+" is driving this thread; you can read it until they let go")
}

type startThreadIn struct {
	Host     string `json:"host" jsonschema:"the host's id or name"`
	Project  string `json:"project" jsonschema:"the project's id, as list_projects gives it"`
	Message  string `json:"message" jsonschema:"the task: what the new thread should do, with everything it needs to know"`
	Title    string `json:"title,omitempty" jsonschema:"a short name for the thread"`
	Provider string `json:"provider,omitempty" jsonschema:"the agent to run it, such as claude or codex; the project's own, else the host's first, when left out"`
	Worktree bool   `json:"worktree,omitempty" jsonschema:"give it a git worktree and branch of its own"`
}
type startThreadOut struct {
	Thread string `json:"thread" jsonschema:"the new thread's id"`
	Status string `json:"status"`
}

func (c *mcpCall) startThread(_ context.Context, _ *mcp.CallToolRequest, in startThreadIn) (*mcp.CallToolResult, startThreadOut, error) {
	const tool = "start_thread"
	h, err := c.host(in.Host)
	if err != nil {
		return nil, startThreadOut{}, err
	}
	if strings.TrimSpace(in.Message) == "" {
		return nil, startThreadOut{}, errors.New("give the thread a message: its task")
	}
	if in.Project == "" {
		return nil, startThreadOut{}, errors.New("name a project to start the thread in, as list_projects gives them")
	}
	ctx, on, done, err := c.on(h)
	if err != nil {
		return nil, startThreadOut{}, hostErr(err)
	}
	defer done()
	create := &inabav1.CreateThreadRequest{ProjectId: in.Project, Provider: in.Provider, Title: in.Title}
	if in.Worktree {
		create.Worktree = &inabav1.Worktree{}
	}
	if create.Provider == "" {
		if create.Provider, err = c.provider(ctx, on, in.Project); err != nil {
			return nil, startThreadOut{}, err
		}
	}
	th, err := on.threads.CreateThread(ctx, create)
	if err != nil {
		return nil, startThreadOut{}, c.refuse(tool, h.ID, "", rpc.ErrorMessage(err))
	}
	if _, err := on.threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: in.Message}); err != nil {
		return nil, startThreadOut{}, c.refuse(tool, h.ID, th.Id, rpc.ErrorMessage(err))
	}
	c.acted(tool, h.ID, th.Id)
	return nil, startThreadOut{Thread: th.Id, Status: turns.Status(inabav1.ThreadStatus_THREAD_STATUS_RUNNING)}, nil
}

// provider is the agent a new thread in a project starts with when none is named: the project's
// own default, else the host's first that takes messages.
func (c *mcpCall) provider(ctx context.Context, on hostCalls, projectID string) (string, error) {
	ps, err := on.projects.ListProjects(ctx, &inabav1.ListProjectsRequest{})
	if err != nil {
		return "", hostErr(err)
	}
	if i := slices.IndexFunc(ps.Projects, func(p *inabav1.Project) bool { return p.Id == projectID }); i >= 0 && ps.Projects[i].NewThread.GetProvider() != "" {
		return ps.Projects[i].NewThread.GetProvider(), nil
	}
	all, err := on.threads.ListProviders(ctx, &inabav1.ListProvidersRequest{})
	if err != nil {
		return "", hostErr(err)
	}
	for _, p := range all.Providers {
		if p.Structured {
			return p.Id, nil
		}
	}
	return "", errors.New("this host has no agent to run a thread")
}

type sendMessageIn struct {
	Host    string `json:"host" jsonschema:"the host's id or name"`
	Thread  string `json:"thread" jsonschema:"the thread's id"`
	Message string `json:"message"`
}
type sendMessageOut struct {
	Queued bool `json:"queued" jsonschema:"the thread was busy; the message runs after what it is doing"`
}

func (c *mcpCall) sendMessage(_ context.Context, _ *mcp.CallToolRequest, in sendMessageIn) (*mcp.CallToolResult, sendMessageOut, error) {
	const tool = "send_message"
	h, err := c.host(in.Host)
	if err != nil {
		return nil, sendMessageOut{}, err
	}
	if strings.TrimSpace(in.Message) == "" {
		return nil, sendMessageOut{}, errors.New("say something in the message")
	}
	if err := c.seated(tool, h, in.Thread); err != nil {
		return nil, sendMessageOut{}, err
	}
	ctx, on, done, err := c.on(h)
	if err != nil {
		return nil, sendMessageOut{}, hostErr(err)
	}
	defer done()
	res, err := on.threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: in.Thread, Text: in.Message})
	if err != nil {
		return nil, sendMessageOut{}, c.refuse(tool, h.ID, in.Thread, rpc.ErrorMessage(err))
	}
	c.acted(tool, h.ID, in.Thread)
	return nil, sendMessageOut{Queued: res.QueuedId != ""}, nil
}

type stopThreadIn struct {
	Host   string `json:"host" jsonschema:"the host's id or name"`
	Thread string `json:"thread" jsonschema:"the thread's id"`
}
type stopThreadOut struct{}

// stopThread stops the turn only, as decisions.md has it where no question fits: its background work goes on.
func (c *mcpCall) stopThread(_ context.Context, _ *mcp.CallToolRequest, in stopThreadIn) (*mcp.CallToolResult, stopThreadOut, error) {
	const tool = "stop_thread"
	h, err := c.host(in.Host)
	if err != nil {
		return nil, stopThreadOut{}, err
	}
	if err := c.seated(tool, h, in.Thread); err != nil {
		return nil, stopThreadOut{}, err
	}
	ctx, on, done, err := c.on(h)
	if err != nil {
		return nil, stopThreadOut{}, hostErr(err)
	}
	defer done()
	if _, err := on.threads.Interrupt(ctx, &inabav1.InterruptRequest{ThreadId: in.Thread}); err != nil {
		return nil, stopThreadOut{}, c.refuse(tool, h.ID, in.Thread, rpc.ErrorMessage(err))
	}
	c.acted(tool, h.ID, in.Thread)
	return nil, stopThreadOut{}, nil
}
