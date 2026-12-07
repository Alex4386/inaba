package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/pkg/module"
)

// pages is a browser module on the host that opens each page by having the person sign in at once, and
// following the redirect.
type pages struct {
	thread string
	opened []string
}

func (p *pages) OpenPage(_ context.Context, threadID, page string) error {
	p.thread = threadID
	p.opened = append(p.opened, page)
	q, _ := url.Parse(page)
	go func() {
		if res, err := http.Get(q.Query().Get("redirect_uri") + "?state=" + q.Query().Get("state") + "&code=c"); err == nil {
			_ = res.Body.Close()
		}
	}()
	return nil
}

func TestAgentsSetUpMCPServersForWhoeverMayChangeTheHost(t *testing.T) {
	trusted := rpc.Trusted(context.Background())
	f := newOAuthFakes(t)
	f.accept("a1")
	rec := &recorder{}
	h := host.New(rec)
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	s, err := newService(module.Store{DB: h.DB()}, h)
	if err != nil {
		t.Fatal(err)
	}
	browser := &pages{}
	// No inaba-server known at first, as on a static token.
	s.browser = browser
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	contribution := s.contribution()
	contribution.Module = "mcp"
	if err := h.Contribute([]module.Contribution{contribution}); err != nil {
		t.Fatal(err)
	}
	handler, _ := h.Handler()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	threads := inabav1connect.NewThreadServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL)))
	th, err := h.CreateThread(trusted, &inabav1.CreateThreadRequest{Provider: "rec", Cwd: testdir.New(t)})
	if err != nil {
		t.Fatal(err)
	}
	// send has someone holding the permissions send the thread a message, and waits for its turn to end.
	send := func(ctx context.Context) {
		t.Helper()
		if _, err := threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if got, _ := h.GetThread(trusted, &inabav1.GetThreadRequest{ThreadId: th.Id}); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the turn never ended")
			}
		}
	}
	as := func(permissions string) context.Context {
		ctx, info := connect.NewClientContext(context.Background())
		info.RequestHeader().Set(rpc.UserHeader, "bob")
		info.RequestHeader().Set(rpc.PermissionsHeader, permissions)
		return ctx
	}

	client := sdk.NewClient(&sdk.Implementation{Name: "test-agent", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: s.tools.URL(th.Id)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	call := func(name string, args map[string]any, out any) string {
		t.Helper()
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.IsError {
			return res.Content[0].(*sdk.TextContent).Text
		}
		if out != nil {
			data, _ := json.Marshal(res.StructuredContent)
			if err := json.Unmarshal(data, out); err != nil {
				t.Fatalf("%s answered %s: %v", name, data, err)
			}
		}
		return ""
	}

	// Off by default: not offered, and refused to a session that still has the tools.
	send(as(rpc.PermHostSettings))
	if slices.Contains(names(rec.last()), agentToolsName) {
		t.Fatalf("offered while off: %v", names(rec.last()))
	}
	if msg := call("list_mcp_servers", nil, nil); !strings.Contains(msg, "is off") {
		t.Fatalf("while off: %q", msg)
	}
	if _, err := s.SaveMcpSettings(context.Background(), &inabav1.McpSettings{AgentsSetUp: true}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("turned on without the host settings permission: %v", err)
	}
	if _, err := s.SaveMcpSettings(trusted, &inabav1.McpSettings{AgentsSetUp: true}); err != nil {
		t.Fatal(err)
	}
	if set, err := s.GetMcpSettings(trusted, &inabav1.GetMcpSettingsRequest{}); err != nil || !set.AgentsSetUp {
		t.Fatalf("settings %v %v", set, err)
	}
	if again, _ := newService(module.Store{DB: h.DB()}, h); !again.settings.GetAgentsSetUp() {
		t.Fatal("the setting was not kept")
	}

	// Only for a thread whose latest message came from someone who may change the host's settings.
	for name, ask := range map[string]func(){
		"without the permission": func() { send(as(rpc.PermProjects)) },
		"from a module": func() {
			if _, err := h.StartTurn(trusted, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)
		},
	} {
		ask()
		if msg := call("add_mcp_server", map[string]any{"name": "x", "url": "https://x.example/mcp"}, nil); !strings.Contains(msg, "only someone who may change") {
			t.Fatalf("asked %s: %q", name, msg)
		}
	}
	send(as(rpc.PermHostSettings))
	if !slices.Contains(names(rec.last()), agentToolsName) {
		t.Fatalf("not offered once on: %v", names(rec.last()))
	}

	if msg := call("add_mcp_server", map[string]any{"name": "docs", "url": "ftp://x"}, nil); !strings.Contains(msg, "http or https") {
		t.Fatalf("a bad address: %q", msg)
	}
	var added, local addOut
	if msg := call("add_mcp_server", map[string]any{"name": "docs", "url": f.mcp.URL + "/mcp"}, &added); msg != "" {
		t.Fatal(msg)
	}
	if m := s.servers[added.ID]; m == nil || !m.Enabled || len(m.ProjectIds) != 0 || m.LocalSignIn {
		t.Fatalf("added %v", m)
	}
	if msg := call("add_mcp_server", map[string]any{"name": "local", "url": f.mcp.URL + "/mcp", "local_sign_in": true}, &local); msg != "" {
		t.Fatal(msg)
	}
	if m := s.servers[local.ID]; m == nil || !m.LocalSignIn {
		t.Fatalf("added %v", m)
	}

	// A local sign-in comes back to the host's loopback, with no inaba-server known.
	var signedIn signInOut
	if msg := call("sign_in_mcp_server", map[string]any{"server": "local", "seconds": 10}, &signedIn); msg != "" {
		t.Fatal(msg)
	}
	if signedIn.State != "signed_in" || !signedIn.Opened || browser.thread != th.Id {
		t.Fatalf("signed in %+v in %s", signedIn, browser.thread)
	}
	if u, _ := url.Parse(browser.opened[0]); u.Query().Get("redirect_uri") != s.loopbackRedirect() || !strings.HasPrefix(s.loopbackRedirect(), "http://127.0.0.1:") {
		t.Fatalf("opened %s", browser.opened[0])
	}
	// The rest come back through inaba-server, which has to be known.
	if msg := call("sign_in_mcp_server", map[string]any{"server": "docs"}, nil); !strings.Contains(msg, "nowhere to come back") {
		t.Fatalf("with no inaba-server: %q", msg)
	}
	// inaba-server passes /oauth/mcp/{host_id}/callback to the host's callback.
	inabaServer := httptest.NewServer(http.HandlerFunc(s.serveCallback))
	t.Cleanup(inabaServer.Close)
	s.server = module.Server{URL: inabaServer.URL, HostID: "h1"}
	if msg := call("sign_in_mcp_server", map[string]any{"server": "docs", "seconds": 10}, &signedIn); msg != "" || signedIn.State != "signed_in" {
		t.Fatalf("through inaba-server: %+v %s", signedIn, msg)
	}
	if u, _ := url.Parse(browser.opened[1]); u.Query().Get("redirect_uri") != inabaServer.URL+"/oauth/mcp/h1/callback" {
		t.Fatalf("opened %s", browser.opened[1])
	}
	var listed listOut
	if msg := call("list_mcp_servers", nil, &listed); msg != "" || len(listed.Servers) != 2 || listed.Servers[0].SignIn != "signed_in" || listed.Servers[1].SignIn != "signed_in" {
		t.Fatalf("listed %+v %s", listed, msg)
	}
	// The agent is started again, on the same conversation, with the server it signed in to.
	send(as(rpc.PermHostSettings))
	if got := names(rec.last()); !slices.Contains(got, "docs") {
		t.Fatalf("the next turn's agent got %v", got)
	}

	// With the browser module off, the person is given the page; one on another computer cannot load the
	// loopback a local sign-in ends at, so they paste its address in the settings.
	s.browser = nil
	var linked signInOut
	if msg := call("sign_in_mcp_server", map[string]any{"server": added.ID}, &linked); msg != "" || linked.Opened || linked.State != "waiting" || !strings.HasPrefix(linked.URL, f.as.URL+"/authorize?") || strings.Contains(linked.Note, "pastes") {
		t.Fatalf("without a browser: %+v %s", linked, msg)
	}
	if msg := call("sign_in_mcp_server", map[string]any{"server": local.ID}, &linked); msg != "" || linked.Opened || !strings.Contains(linked.Note, "pastes") {
		t.Fatalf("a local sign-in without a browser: %+v %s", linked, msg)
	}

	// A client id was registered with a redirect through inaba-server, which this host does not know.
	s.server = module.Server{}
	if _, err := s.CreateMcpServer(trusted, &inabav1.McpServer{Name: "preregistered", Url: f.mcp.URL + "/mcp", OauthClientId: "id"}); err != nil {
		t.Fatal(err)
	}
	if msg := call("sign_in_mcp_server", map[string]any{"server": "preregistered"}, nil); !strings.Contains(msg, "nowhere to come back") {
		t.Fatalf("a client id with no inaba-server: %q", msg)
	}

	// Turned off later, the tools the session has are refused.
	if _, err := s.SaveMcpSettings(trusted, &inabav1.McpSettings{}); err != nil {
		t.Fatal(err)
	}
	if msg := call("sign_in_mcp_server", map[string]any{"server": "docs"}, nil); !strings.Contains(msg, "is off") {
		t.Fatalf("turned off: %q", msg)
	}
}
