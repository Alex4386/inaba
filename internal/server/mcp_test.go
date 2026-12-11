package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

func trustedCtx() context.Context { return context.WithValue(context.Background(), trustedKey{}, true) }

func setMCP(t *testing.T, s *Server, on bool) {
	t.Helper()
	if _, err := (admin{s}).SetMcpEndpoint(trustedCtx(), &inabav1.McpEndpointSettings{Enabled: on}); err != nil {
		t.Fatal(err)
	}
}

func mcpSession(t *testing.T, url, token string) (*mcp.ClientSession, error) {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	cs, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url + "/mcp", HTTPClient: &http.Client{Transport: bearer(token)}}, nil)
	if err == nil {
		t.Cleanup(func() { cs.Close() })
	}
	return cs, err
}

func mcpStatus(t *testing.T, url, token string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if strings.Contains(url, "/.well-known/") {
		req, _ = http.NewRequest("GET", url, nil)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestMCPTokensAreScopedAndSwitched(t *testing.T) {
	ctx := context.Background()
	s, err := New(ctx, Config{DataPath: filepath.Join(testdir.New(t), "state.db"), PublicURL: "https://inaba.example/"})
	if err != nil {
		t.Fatal(err)
	}
	handler, _ := s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	u, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	_, api, _ := s.store.NewToken(store.KindAPI, u.ID, "ci", 0)
	me := withUser(s, u, api)

	// Off by default: no scoped token, and /mcp and its discovery are not there.
	if _, err := s.CreateToken(me, &inabav1.CreateTokenRequest{Name: "claude", Scopes: []string{scopeRead}}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("a scoped token while MCP is off: %v", err)
	}
	if cfg, _ := s.GetConfig(ctx, &inabav1.GetConfigRequest{}); cfg.McpEnabled {
		t.Fatal("MCP is on by default")
	}
	for _, path := range []string{"/mcp", "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		if code := mcpStatus(t, srv.URL+path, api); code != http.StatusNotFound {
			t.Fatalf("%s while off: %d", path, code)
		}
	}
	if _, err := (admin{s}).SetMcpEndpoint(me, &inabav1.McpEndpointSettings{Enabled: true}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("someone not an administrator switched MCP: %v", err)
	}
	setMCP(t, s, true)
	if got, _ := (admin{s}).GetMcpEndpoint(trustedCtx(), &inabav1.GetMcpEndpointRequest{}); !got.Settings.Enabled || got.Url != "https://inaba.example/mcp" || !got.Oauth {
		t.Fatalf("endpoint: %v", got)
	}
	if _, err := s.CreateToken(me, &inabav1.CreateTokenRequest{Name: "x", Scopes: []string{"threads.admin"}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("an unknown scope: %v", err)
	}
	act, err := s.CreateToken(me, &inabav1.CreateTokenRequest{Name: "claude", Scopes: []string{scopeAct}})
	if err != nil || !slices.Equal(act.Token.Scopes, []string{scopeRead, scopeAct}) || !strings.HasPrefix(act.Secret, "inaba_mcp_") {
		t.Fatalf("act brings read: %v %v", act, err)
	}
	read, _ := s.CreateToken(me, &inabav1.CreateTokenRequest{Name: "reader", Scopes: []string{scopeRead}})
	if list, _ := s.ListTokens(me, &inabav1.ListTokensRequest{}); len(list.Tokens) != 3 || len(list.Tokens[0].Scopes) != 0 || len(list.Tokens[2].Scopes) != 1 {
		t.Fatalf("listed: %v", list)
	}

	// A scoped token works on /mcp alone; a token for the whole API not there.
	if code := postJSON200(t, srv.URL, read.Secret); code != http.StatusUnauthorized {
		t.Fatalf("a scoped token on the API: %d", code)
	}
	if code := postJSON200(t, srv.URL, api); code != http.StatusOK {
		t.Fatalf("the API token on the API: %d", code)
	}
	if _, err := mcpSession(t, srv.URL, api); err == nil {
		t.Fatal("a token for the whole API was taken on /mcp")
	}
	req, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(`{}`))
	res, _ := http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized || !strings.Contains(res.Header.Get("WWW-Authenticate"), `resource_metadata="https://inaba.example/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("no token: %d %q", res.StatusCode, res.Header.Get("WWW-Authenticate"))
	}
	if code := mcpStatus(t, srv.URL+"/.well-known/oauth-protected-resource/mcp", ""); code != http.StatusOK {
		t.Fatalf("discovery while on: %d", code)
	}

	// The tools are those of the token's scopes.
	tools := func(secret string) []string {
		cs, err := mcpSession(t, srv.URL, secret)
		if err != nil {
			t.Fatal(err)
		}
		res, err := cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range res.Tools {
			names = append(names, tool.Name)
		}
		slices.Sort(names)
		return names
	}
	if got := tools(read.Secret); slices.Contains(got, "start_thread") || slices.Contains(got, "send_message") || slices.Contains(got, "stop_thread") || len(got) != 5 {
		t.Fatalf("read's tools: %v", got)
	}
	if got := tools(act.Secret); len(got) != 8 {
		t.Fatalf("act's tools: %v", got)
	}

	// A browser-based client's preflight is answered.
	req, _ = http.NewRequest("OPTIONS", srv.URL+"/mcp", nil)
	req.Header.Set("Origin", "https://inspector.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	res, _ = http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(res.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("preflight: %d %v", res.StatusCode, res.Header)
	}

	// Switched off, even a good token finds nothing, and a call under way ends.
	tok, _ := s.store.LookupToken(act.Secret)
	callCtx, cancel := context.WithCancel(ctx)
	defer s.track(callCtx, tok, cancel)()
	setMCP(t, s, false)
	if callCtx.Err() == nil {
		t.Fatal("a call went on after MCP was switched off")
	}
	if code := mcpStatus(t, srv.URL+"/mcp", act.Secret); code != http.StatusNotFound {
		t.Fatalf("/mcp switched off: %d", code)
	}
}

// postJSON200 calls WhoAmI with token and answers the status.
func postJSON200(t *testing.T, url, token string) int {
	t.Helper()
	code, _ := postJSON(t, http.DefaultClient, url+"/inaba.v1.AuthService/WhoAmI", token, map[string]any{})
	return code
}

// A tool runs on the host as the token's person, with no more than its scope allows.
func TestMCPToolsRunAsThePerson(t *testing.T) {
	w := newReachWorld(t)
	setMCP(t, w.s, true)
	handler, _ := w.s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	_, api, _ := w.s.store.NewToken(store.KindAPI, w.m.ID, "ci", 0)
	act, err := w.s.CreateToken(withUser(w.s, w.m, api), &inabav1.CreateTokenRequest{Name: "claude", Scopes: []string{scopeAct}})
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcpSession(t, srv.URL, act.Secret)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	call := func(name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	text := func(res *mcp.CallToolResult) string { return res.Content[0].(*mcp.TextContent).Text }

	if res := call("list_hosts", nil); res.IsError || !strings.Contains(text(res), `"name":"b"`) || strings.Contains(text(res), `"name":"c"`) {
		t.Fatalf("hosts: %s", text(res))
	}
	// N's host is not M's to reach, by id or by name.
	for _, ref := range []string{w.c.ID, "c"} {
		if res := call("list_threads", map[string]any{"host": ref}); !res.IsError {
			t.Fatalf("someone else's host %s: %s", ref, text(res))
		}
	}
	res := call("start_thread", map[string]any{"host": "b", "project": w.project.Id, "message": "hello", "provider": "echo"})
	if res.IsError {
		t.Fatalf("start: %s", text(res))
	}
	var msg *inabav1.UserMessage
	var threadID string
	for msg == nil {
		ths, _ := w.hb.ListThreads(rpc.Trusted(ctx), &inabav1.ListThreadsRequest{})
		for _, th := range ths.Threads {
			if th.Id != w.tb.Id && th.Id != w.driven.Id {
				threadID = th.Id
			}
		}
		if threadID != "" {
			evs, _ := w.hb.ListEvents(rpc.Trusted(ctx), &inabav1.ListEventsRequest{ThreadId: threadID})
			for _, e := range evs.Events {
				if m := e.GetUserMessage(); m != nil {
					msg = m
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	// M owns B and holds every permission there; the message is M's own, carrying only threads-anywhere.
	if msg.From != nil {
		t.Fatalf("marked as from an agent: %v", msg.From)
	}
	if !w.hb.AskerMay(threadID, rpc.PermThreadsAnywhere) || w.hb.AskerMay(threadID, rpc.PermHostSettings) || w.hb.AskerMay(threadID, rpc.PermDriveAny) {
		t.Fatal("the message carried more than threads.act allows")
	}
	if res := call("wait_for_thread", map[string]any{"host": w.b.ID, "thread": threadID, "seconds": 5}); res.IsError || !strings.Contains(text(res), "echo hello") {
		t.Fatalf("wait: %s", text(res))
	}
	// N drives that thread: the host holds the message to the seat, which a call with no account would pass.
	if res := call("send_message", map[string]any{"host": "b", "thread": w.driven.Id, "message": "hi"}); !res.IsError || !strings.Contains(text(res), "driving") {
		t.Fatalf("sent to a thread someone else drives: %s", text(res))
	}
	// Revoked, the token is gone at once.
	if _, err := w.s.RevokeToken(withUser(w.s, w.m, api), &inabav1.RevokeTokenRequest{Id: act.Token.Id}); err != nil {
		t.Fatal(err)
	}
	if code := mcpStatus(t, srv.URL+"/mcp", act.Secret); code != http.StatusUnauthorized {
		t.Fatalf("a revoked token: %d", code)
	}
}
