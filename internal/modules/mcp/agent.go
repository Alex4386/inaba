package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

// Agents set up the host's MCP servers through tools of the module's own, once its settings allow it: the
// person asks their agent to add one and sign in, and signs in in the thread's browser, in inaba.

// settingsTable keeps the module's settings.
const settingsTable = "mcp_settings"

// agentToolsName is what agents know the module's own tools by.
const agentToolsName = "inaba-mcp"

// How long sign_in_mcp_server waits for the person, at most: MCP clients give up on a call after a while (Codex's
// after about one, Claude Code's on a five-minute wait asked of it), and the sign-in goes on without the call;
// the agent looks again with list_mcp_servers.
const signInWaitMost = time.Minute

func (s *service) GetMcpSettings(ctx context.Context, _ *inabav1.GetMcpSettingsRequest) (*inabav1.McpSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return proto.Clone(s.settings).(*inabav1.McpSettings), nil
}

func (s *service) SaveMcpSettings(ctx context.Context, req *inabav1.McpSettings) (*inabav1.McpSettings, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	set := proto.Clone(req).(*inabav1.McpSettings)
	if err := module.SaveSettings(s.db, settingsTable, set); err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not save the settings").WithCause(err)
	}
	s.mu.Lock()
	turnedOn := set.AgentsSetUp && !s.settings.GetAgentsSetUp()
	s.settings = set
	s.mu.Unlock()
	// So the person can ask in the thread they are in: its agent is started again with the tools on its next turn.
	if turnedOn && s.threads != nil {
		if all, err := s.threads.ListThreads(rpc.Trusted(context.Background()), &inabav1.ListThreadsRequest{}); err == nil {
			for _, th := range all.Threads {
				s.threads.ReloadTools(th.Id)
			}
		}
	}
	return proto.Clone(set).(*inabav1.McpSettings), nil
}

// agentTools is the module's own tools for the thread's agent, while the settings give them; the caller holds s.mu.
func (s *service) agentTools(thread *inabav1.Thread) []provider.MCPServer {
	if !s.settings.GetAgentsSetUp() || s.tools == nil {
		return nil
	}
	return []provider.MCPServer{{Name: agentToolsName, URL: s.tools.URL(thread.GetId())}}
}

// agentServer is the MCP server for one call, acting for the thread in its path.
func (s *service) agentServer(r *http.Request) *sdk.Server {
	a := &agent{s: s, me: r.PathValue("thread")}
	server := sdk.NewServer(&sdk.Implementation{Name: agentToolsName, Version: "1"}, nil)
	sdk.AddTool(server, &sdk.Tool{Name: "list_mcp_servers", Description: "List the MCP servers this inaba host gives its threads' agents, with whether each is signed in and which projects get it."}, a.list)
	sdk.AddTool(server, &sdk.Tool{Name: "add_mcp_server", Description: "Add a remote MCP server (Streamable HTTP) to this inaba host, for every thread's agent. If it asks for a sign-in, follow with sign_in_mcp_server. This thread's agent gets it from its next turn on."}, a.add)
	sdk.AddTool(server, &sdk.Tool{Name: "sign_in_mcp_server", Description: "Start the host's sign-in to one of its MCP servers: the sign-in page opens in this thread's browser, where the person signs in, in inaba. Waits for them, then says whether it worked. Tell the person to sign in there before you call it."}, a.signIn)
	return server
}

// agent is the tools for one call, acting for the thread me.
type agent struct {
	s  *service
	me string
}

// allowed says why the thread's agent may not set up MCP servers now. The settings are read at each call, as a
// session keeps the tools it was given; and the host's settings are for whoever may change them, so it acts only
// for a thread such a person sent the latest message to.
func (a *agent) allowed() error {
	a.s.mu.Lock()
	on := a.s.settings.GetAgentsSetUp()
	a.s.mu.Unlock()
	if !on {
		return errors.New(`"Allow Agents to Set Up MCP Servers" is off in this host's MCP servers settings; someone who may change them has to turn it on`)
	}
	if a.s.threads == nil || !a.s.threads.AskerMay(a.me, rpc.PermHostSettings) {
		return errors.New("only someone who may change this host's settings can have you set up its MCP servers, and the latest message to this thread did not come from such a person: ask them to send you the request themselves")
	}
	return nil
}

type listedServer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url,omitempty"`
	Command string `json:"command,omitempty"`
	Enabled bool   `json:"enabled"`
	SignIn  string `json:"sign_in" jsonschema:"not_needed, signed_out, signed_in, expired, or unspecified (a command, or not asked yet)"`
	// Names of the projects whose threads get it; none for every thread.
	Projects []string `json:"projects,omitempty" jsonschema:"the projects whose threads get it; empty for every thread"`
}

type listIn struct{}
type listOut struct {
	Servers []listedServer `json:"servers"`
}

func (a *agent) list(_ context.Context, _ *sdk.CallToolRequest, _ listIn) (*sdk.CallToolResult, listOut, error) {
	if err := a.allowed(); err != nil {
		return nil, listOut{}, err
	}
	names := map[string]string{}
	if r, err := a.s.threads.ListProjects(rpc.Trusted(context.Background()), &inabav1.ListProjectsRequest{}); err == nil {
		for _, p := range r.Projects {
			names[p.Id] = p.Name
		}
	}
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	out := listOut{Servers: []listedServer{}}
	for _, m := range a.s.sorted() {
		l := listedServer{ID: m.Id, Name: m.Name, URL: m.Url, Command: m.Command, Enabled: m.Enabled, SignIn: signInName(m.SignIn)}
		for _, id := range m.ProjectIds {
			l.Projects = append(l.Projects, cmp.Or(names[id], id))
		}
		out.Servers = append(out.Servers, l)
	}
	return nil, out, nil
}

func signInName(state inabav1.McpSignIn) string {
	return strings.ToLower(strings.TrimPrefix(state.String(), "MCP_SIGN_IN_"))
}

type addIn struct {
	Name        string            `json:"name" jsonschema:"what agents know it by, such as atlassian"`
	URL         string            `json:"url" jsonschema:"its Streamable HTTP address, such as https://mcp.example.com/mcp"`
	Headers     map[string]string `json:"headers,omitempty" jsonschema:"HTTP headers to send it, such as an API key the person gave you; leave out for a server that signs in"`
	LocalSignIn bool              `json:"local_sign_in,omitempty" jsonschema:"true for servers that only allow localhost redirects, such as Atlassian's mcp.atlassian.com"`
}
type addOut struct {
	ID   string `json:"id"`
	Note string `json:"note"`
}

func (a *agent) add(ctx context.Context, _ *sdk.CallToolRequest, in addIn) (*sdk.CallToolResult, addOut, error) {
	if err := a.allowed(); err != nil {
		return nil, addOut{}, err
	}
	// For every thread, as the settings add one by default: the host's sign-in to it is every thread's anyway.
	m, err := a.s.CreateMcpServer(rpc.Trusted(ctx), &inabav1.McpServer{Name: strings.TrimSpace(in.Name), Url: strings.TrimSpace(in.URL), Headers: in.Headers, LocalSignIn: in.LocalSignIn, Enabled: true})
	if err != nil {
		return nil, addOut{}, errors.New(errorText(err))
	}
	a.s.threads.ReloadTools(a.me)
	return nil, addOut{ID: m.Id, Note: "Added for every thread on this host: other threads get it when their agent next starts, and only once signed in if it asks for a sign-in. If it asks for a sign-in, call sign_in_mcp_server. Your own session gets it from your next turn: inaba starts you again on this conversation once this turn ends."}, nil
}

type signInIn struct {
	Server  string `json:"server" jsonschema:"the server's name or id"`
	Seconds int    `json:"seconds,omitempty" jsonschema:"how long to wait for the person to sign in; 60 when left out, 60 at most: check list_mcp_servers after"`
}
type signInOut struct {
	// signed_in, failed, or waiting.
	State string `json:"state" jsonschema:"signed_in, failed, or waiting (the person has not finished yet)"`
	// Opened is whether the page is in the thread's browser; when not, URL is the page for the person to open.
	Opened bool   `json:"opened_in_browser"`
	URL    string `json:"url,omitempty" jsonschema:"the sign-in page, when it could not be opened in the thread's browser: give it to the person"`
	Note   string `json:"note"`
}

func (a *agent) signIn(ctx context.Context, _ *sdk.CallToolRequest, in signInIn) (*sdk.CallToolResult, signInOut, error) {
	if err := a.allowed(); err != nil {
		return nil, signInOut{}, err
	}
	a.s.mu.Lock()
	var id, name string
	var local bool
	for _, m := range a.s.servers {
		if m.Id == in.Server || m.Name == in.Server {
			id, name, local = m.Id, m.Name, m.LocalSignIn && m.OauthClientId == ""
		}
	}
	a.s.mu.Unlock()
	if id == "" {
		return nil, signInOut{}, fmt.Errorf("no MCP server %q on this host; list_mcp_servers lists them", in.Server)
	}
	// The thread's browser runs on this host, so it reaches both the host's loopback, where a local sign-in comes
	// back to, and inaba-server, where the rest do, as from the settings.
	var redirect string
	if !local {
		if a.s.server.URL == "" || a.s.server.HostID == "" {
			return nil, signInOut{}, errors.New("this host does not know the inaba-server it is signed in to (it runs on a static token, or with no server), so " + name + "'s sign-in has nowhere to come back to; the person signs in from the host's MCP servers settings instead, or turns on Use Local Sign-In for " + name + " there")
		}
		redirect = a.s.server.URL + "/oauth/mcp/" + url.PathEscape(a.s.server.HostID) + "/callback"
	}
	page, _, ended, err := a.s.beginSignIn(ctx, id, redirect)
	if err != nil {
		return nil, signInOut{}, errors.New(errorText(err))
	}
	// However long the person takes, a sign-in that works reaches this thread's agent after its turn.
	result := make(chan error, 1)
	go func() {
		err := <-ended
		if err == nil {
			a.s.threads.ReloadTools(a.me)
		}
		result <- err
	}()
	out := signInOut{Opened: true}
	// shortcut: falls back to a link in the answer, not a form in the thread: the host has no way to ask one of its own.
	if a.s.browser == nil {
		err = errors.New("the browser module is off")
	} else {
		err = a.s.browser.OpenPage(ctx, a.me, page)
	}
	if err != nil {
		// Waiting helps no one until the person has the page.
		out.Opened, out.URL, out.State = false, page, "waiting"
		out.Note = "Could not open the page in this thread's browser (" + err.Error() + "): give the person the url to open; it works once, for ten minutes. "
		if local {
			out.Note += "It ends on the host's loopback, which a browser that is not on this host cannot load: the person then pastes the address of the page it ended at into " + name + "'s sign-in in this host's MCP servers settings. "
		}
		out.Note += "list_mcp_servers says when " + name + " is signed in; your own session gets it from your next turn after that."
		return nil, out, nil
	}
	wait := signInWaitMost
	if in.Seconds > 0 {
		wait = min(time.Duration(in.Seconds)*time.Second, signInWaitMost)
	}
	select {
	case err := <-result:
		if err != nil {
			out.State, out.Note = "failed", "Could not sign in to "+name+": "+err.Error()
			return nil, out, nil
		}
		out.State, out.Note = "signed_in", "Signed in to "+name+" for every thread on this host: other threads get it when their agent next starts. Your own session gets it from your next turn: inaba starts you again on this conversation once this turn ends."
	case <-time.After(wait):
		out.State, out.Note = "waiting", "The person has not finished signing in yet. The page stays open and works for ten minutes from when it opened: do not start another sign-in; list_mcp_servers says when "+name+" is signed in."
	case <-ctx.Done():
		return nil, signInOut{}, ctx.Err()
	}
	return nil, out, nil
}

// errorText is an error as a person reads it.
func errorText(err error) string {
	if e, ok := errors.AsType[*connect.Error](err); ok {
		return e.Message()
	}
	return err.Error()
}
