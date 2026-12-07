package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/pkg/module"
)

// An MCP server that wants a sign-in, as the MCP authorization spec has it, and the authorization
// server it names, which registers clients itself.
type oauthFakes struct {
	mcp, as *httptest.Server

	mu sync.Mutex
	// valid is the access token the MCP server takes; seen are the ones it was sent.
	valid string
	seen  []string
	// issued counts the access tokens the authorization server gave out, a1, a2…
	issued  int
	refresh []url.Values
	tokens  []url.Values
}

func newOAuthFakes(t *testing.T) *oauthFakes {
	f := &oauthFakes{}
	f.as = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": f.as.URL, "authorization_endpoint": f.as.URL + "/authorize", "token_endpoint": f.as.URL + "/token",
				"registration_endpoint": f.as.URL + "/register", "code_challenge_methods_supported": []string{"S256"},
				"response_types_supported": []string{"code"},
			})
		case "/register":
			var meta map[string]any
			_ = json.NewDecoder(r.Body).Decode(&meta)
			meta["client_id"] = "registered"
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(meta)
		case "/token":
			_ = r.ParseForm()
			f.mu.Lock()
			defer f.mu.Unlock()
			if r.Form.Get("grant_type") == "refresh_token" {
				f.refresh = append(f.refresh, r.Form)
			} else {
				f.tokens = append(f.tokens, r.Form)
			}
			f.issued++
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "a" + string(rune('0'+f.issued)), "refresh_token": "r", "token_type": "Bearer", "expires_in": 3600})
		default:
			http.NotFound(w, r)
		}
	}))
	f.mcp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/oauth-protected-resource/mcp" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"resource": f.mcp.URL + "/mcp", "authorization_servers": []string{f.as.URL}})
			return
		}
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		f.mu.Lock()
		f.seen = append(f.seen, token)
		ok := token != "" && token == f.valid
		f.mu.Unlock()
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+f.mcp.URL+`/.well-known/oauth-protected-resource/mcp"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"jsonrpc\":\"2.0\",\"id\":0,\"result\":{}}\n\n")
	}))
	t.Cleanup(f.mcp.Close)
	t.Cleanup(f.as.Close)
	return f
}

func (f *oauthFakes) accept(token string) {
	f.mu.Lock()
	f.valid = token
	f.mu.Unlock()
}

func (f *oauthFakes) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seen[len(f.seen)-1]
}

func TestHostSignsInToAnMCPServerForItsAgents(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	f := newOAuthFakes(t)
	h := host.New(&recorder{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	s, err := newService(module.Store{DB: h.DB()}, h)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.startProxy(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stopProxy)
	address := f.mcp.URL + "/mcp"
	m, err := s.CreateMcpServer(ctx, &inabav1.McpServer{Name: "docs", Enabled: true, Url: address, LocalSignIn: true})
	if err != nil {
		t.Fatal(err)
	}
	state := func() inabav1.McpSignIn {
		res, err := s.ListMcpServers(ctx, &inabav1.ListMcpServersRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return res.Servers[0].SignIn
	}
	// It is asked, as it is added, whether it wants a sign-in.
	for deadline := time.Now().Add(5 * time.Second); state() != inabav1.McpSignIn_MCP_SIGN_IN_SIGNED_OUT; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never found it asks for a sign-in: %v", state())
		}
	}

	// With local sign-in, the client's redirect is passed over for the host's loopback.
	if _, err := s.BeginMcpServerSignIn(context.Background(), &inabav1.BeginMcpServerSignInRequest{Id: m.Id, RedirectUri: "https://inaba.example/oauth/mcp/h1/callback"}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("without the host settings permission: %v", err)
	}
	begun, err := s.BeginMcpServerSignIn(ctx, &inabav1.BeginMcpServerSignInRequest{Id: m.Id, RedirectUri: "https://inaba.example/oauth/mcp/h1/callback"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(begun.AuthorizationUrl)
	q := u.Query()
	redirect := q.Get("redirect_uri")
	if !strings.HasPrefix(begun.AuthorizationUrl, f.as.URL+"/authorize?") || q.Get("client_id") != "registered" || !strings.HasPrefix(redirect, "http://127.0.0.1:") ||
		!strings.HasSuffix(redirect, callbackPath) || begun.RedirectUri != redirect || q.Get("resource") != address || q.Get("code_challenge_method") != "S256" || q.Get("state") == "" {
		t.Fatalf("authorization URL %s, redirect %s", begun.AuthorizationUrl, begun.RedirectUri)
	}

	// A browser on the host comes back on loopback.
	callback := func(query string) (int, string) {
		res, err := http.Get(redirect + "?" + query)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	if code, _ := callback("state=forged&code=c"); code != http.StatusBadRequest {
		t.Fatalf("an unknown state: %d", code)
	}
	if code, body := callback("state=" + q.Get("state") + "&code=c"); code != http.StatusOK || !strings.Contains(body, "Signed in to docs") {
		t.Fatalf("callback: %d %s", code, body)
	}
	if f.tokens[0].Get("code") != "c" || f.tokens[0].Get("code_verifier") == "" || f.tokens[0].Get("resource") != address || f.tokens[0].Get("redirect_uri") != redirect {
		t.Fatalf("code exchanged with %v", f.tokens[0])
	}
	if code, _ := callback("state=" + q.Get("state") + "&code=c"); code != http.StatusBadRequest {
		t.Fatalf("a state used twice: %d", code)
	}
	res, _ := s.ListMcpServers(ctx, &inabav1.ListMcpServersRequest{})
	if listed, _ := protojson.Marshal(res); res.Servers[0].SignIn != inabav1.McpSignIn_MCP_SIGN_IN_SIGNED_IN || strings.Contains(string(listed), `"a1"`) {
		t.Fatalf("listed %s", listed)
	}

	// The agent is given the host's proxy, which signs its calls.
	given := s.forThread(&inabav1.Thread{}, nil)[0].URL
	if !strings.HasPrefix(given, "http://127.0.0.1:") || strings.Contains(given, f.mcp.URL) {
		t.Fatalf("the agent was given %s", given)
	}
	call := func() int {
		req, _ := http.NewRequest("POST", given, strings.NewReader(`{"jsonrpc":"2.0","id":0,"method":"initialize"}`))
		req.Header.Set("Authorization", "Bearer the-agent's")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode == http.StatusOK && !strings.Contains(string(body), `"result"`) {
			t.Fatalf("streamed %q", body)
		}
		return res.StatusCode
	}
	f.accept("a1")
	if code := call(); code != http.StatusOK || f.last() != "a1" {
		t.Fatalf("a call through the proxy: %d with %q", code, f.last())
	}
	if res, _ := http.Get(strings.Replace(given, s.secret, "guess", 1)); res.StatusCode != http.StatusNotFound {
		t.Fatalf("without the secret: %d", res.StatusCode)
	}

	// A token that ran out is refreshed before the call, and kept.
	s.mu.Lock()
	s.signIns[m.Id].Token.Expiry = time.Now().Add(-time.Minute)
	s.mu.Unlock()
	f.accept("a2")
	if code := call(); code != http.StatusOK || f.last() != "a2" || len(f.refresh) != 1 || f.refresh[0].Get("client_id") != "registered" {
		t.Fatalf("after expiry: %d with %q, refreshes %v", code, f.last(), f.refresh)
	}
	again, err := newService(module.Store{DB: h.DB()}, h)
	if err != nil || again.signIns[m.Id].Token.AccessToken != "a2" {
		t.Fatalf("after a reload: %v %v", again.signIns[m.Id], err)
	}

	// A refused call is sent again with a refreshed token; refused again, the sign-in has expired.
	f.accept("a3")
	if code := call(); code != http.StatusOK || f.last() != "a3" {
		t.Fatalf("after a refusal: %d with %q", code, f.last())
	}
	f.accept("none")
	if code := call(); code != http.StatusUnauthorized || state() != inabav1.McpSignIn_MCP_SIGN_IN_EXPIRED {
		t.Fatalf("refused twice: %d, %v", code, state())
	}

	if _, err := s.SignOutMcpServer(ctx, &inabav1.SignOutMcpServerRequest{Id: m.Id}); err != nil {
		t.Fatal(err)
	}
	// Signed out, agents go without it rather than meet its 401 and sign in on their own.
	if state() != inabav1.McpSignIn_MCP_SIGN_IN_SIGNED_OUT || len(s.forThread(&inabav1.Thread{}, nil)) != 0 {
		t.Fatalf("after signing out: %v %v", state(), s.forThread(&inabav1.Thread{}, nil))
	}
}

// A client id and secret given for a server are used, and the secret is never sent back.
func TestClientSecretIsNotShown(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	s, err := newService(module.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.CreateMcpServer(ctx, &inabav1.McpServer{Name: "x", Url: "http://127.0.0.1:1/mcp", OauthClientId: "id", OauthClientSecret: "secret"})
	if err != nil || m.OauthClientSecret != "" || !m.OauthClientSecretSet {
		t.Fatalf("created %v %v", m, err)
	}
	m.Name = "y"
	if m, err = s.UpdateMcpServer(ctx, m); err != nil || s.servers[m.Id].OauthClientSecret != "secret" || !m.OauthClientSecretSet {
		t.Fatalf("an update without the secret: %v %v", s.servers[m.Id], err)
	}
	m.OauthClientId = "other"
	if m, err = s.UpdateMcpServer(ctx, m); err != nil || m.OauthClientSecretSet {
		t.Fatalf("a new client id still has the old secret: %v %v", m, err)
	}
}

func TestSignInForAnOldAddressIsNotKept(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	f := newOAuthFakes(t)
	h := host.New(&recorder{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	s, err := newService(module.Store{DB: h.DB()}, h)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.startProxy(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stopProxy)
	m, err := s.CreateMcpServer(ctx, &inabav1.McpServer{Name: "docs", Enabled: true, Url: f.mcp.URL + "/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	begun, err := s.BeginMcpServerSignIn(ctx, &inabav1.BeginMcpServerSignInRequest{Id: m.Id, RedirectUri: "https://inaba.example/oauth/mcp/h1/callback"})
	if err != nil {
		t.Fatal(err)
	}
	// Moved while the browser is out.
	m.Url = f.mcp.URL + "/other"
	if _, err := s.UpdateMcpServer(ctx, m); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(begun.AuthorizationUrl)
	w := httptest.NewRecorder()
	s.serveCallback(w, httptest.NewRequest("GET", callbackPath+"?state="+u.Query().Get("state")+"&code=c", nil))
	if strings.Contains(w.Body.String(), "Signed in to") {
		t.Fatalf("callback for the old address: %d %s", w.Code, w.Body)
	}
	s.mu.Lock()
	kept := s.signIns[m.Id]
	s.mu.Unlock()
	if kept != nil {
		t.Fatal("a token for the old address was kept for the new one")
	}
}

// A browser that is not on the host cannot load its loopback: the person pastes the address it ended at.
func TestSignInCompletesWithThePastedAddress(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	f := newOAuthFakes(t)
	s, err := newService(module.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.startProxy(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stopProxy)
	m, err := s.CreateMcpServer(ctx, &inabav1.McpServer{Name: "docs", Enabled: true, Url: f.mcp.URL + "/mcp", LocalSignIn: true})
	if err != nil {
		t.Fatal(err)
	}
	begun, err := s.BeginMcpServerSignIn(ctx, &inabav1.BeginMcpServerSignInRequest{Id: m.Id})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(begun.AuthorizationUrl)
	ended := begun.RedirectUri + "?code=c&state=" + u.Query().Get("state")
	complete := func(ctx context.Context, id, address string) error {
		_, err := s.CompleteMcpServerSignIn(ctx, &inabav1.CompleteMcpServerSignInRequest{Id: id, CallbackUrl: address})
		return err
	}
	for _, c := range []struct {
		ctx         context.Context
		id, address string
		code        connect.Code
	}{
		{context.Background(), m.Id, ended, connect.CodePermissionDenied},
		{ctx, m.Id, "not an address", connect.CodeInvalidArgument},
		{ctx, m.Id, begun.RedirectUri + "?code=c&state=forged", connect.CodeNotFound},
		{ctx, "other", ended, connect.CodeNotFound},
		{ctx, "", ended, connect.CodeInvalidArgument},
	} {
		if err := complete(c.ctx, c.id, c.address); connect.CodeOf(err) != c.code {
			t.Fatalf("%s for %s: %v", c.address, c.id, err)
		}
	}
	if err := complete(ctx, m.Id, "  "+ended+"\n"); err != nil {
		t.Fatal(err)
	}
	if s.servers[m.Id].SignIn != inabav1.McpSignIn_MCP_SIGN_IN_SIGNED_IN || f.tokens[0].Get("code") != "c" {
		t.Fatalf("after pasting: %v, %v", s.servers[m.Id].SignIn, f.tokens)
	}
	if err := complete(ctx, m.Id, ended); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("pasted twice: %v", err)
	}
}

// Without local sign-in, and always with a client id (registered with it), a sign-in comes back to
// the client's redirect, through inaba-server.
func TestSignInComesBackToTheClientsRedirectUnlessLocal(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	f := newOAuthFakes(t)
	s, err := newService(module.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.startProxy(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stopProxy)
	redirect := "https://inaba.example/oauth/mcp/h1/callback"
	for _, c := range []struct {
		name, clientID, wantClient string
		local                      bool
	}{
		{"registers", "", "registered", false},
		{"preregistered", "mine", "mine", true},
	} {
		m, err := s.CreateMcpServer(ctx, &inabav1.McpServer{Name: c.name, Url: f.mcp.URL + "/mcp", OauthClientId: c.clientID, LocalSignIn: c.local})
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"", "javascript:x"} {
			if _, err := s.BeginMcpServerSignIn(ctx, &inabav1.BeginMcpServerSignInRequest{Id: m.Id, RedirectUri: bad}); connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("%s: a redirect %q: %v", c.name, bad, err)
			}
		}
		begun, err := s.BeginMcpServerSignIn(ctx, &inabav1.BeginMcpServerSignInRequest{Id: m.Id, RedirectUri: redirect})
		if err != nil {
			t.Fatal(err)
		}
		if u, _ := url.Parse(begun.AuthorizationUrl); u.Query().Get("redirect_uri") != redirect || u.Query().Get("client_id") != c.wantClient || begun.RedirectUri != redirect {
			t.Fatalf("%s: authorization URL %s, redirect %s", c.name, begun.AuthorizationUrl, begun.RedirectUri)
		}
	}
}

// An address pasted from a phone's address bar comes without its scheme, or wrapped, and with state before code.
func TestCallbackQueryReadsAPastedAddress(t *testing.T) {
	for _, pasted := range []string{
		"http://127.0.0.1:55484/oauth/mcp/callback?code=eyJ.abc&state=S1",
		"127.0.0.1:55484/oauth/mcp/callback?state=S1&code=eyJ.abc",
		"  127.0.0.1:55484/oauth/mcp/callback?state=S1\n&code=eyJ.\nabc  ",
		"http://127.0.0.1:55484/oauth/mcp/callback?state=S1&code=eyJ.abc#frag",
	} {
		q, err := callbackQuery(pasted)
		if err != nil || q.Get("state") != "S1" || q.Get("code") != "eyJ.abc" {
			t.Fatalf("%q: %v %v", pasted, q, err)
		}
	}
	if q, _ := callbackQuery("eyJhbGciOi"); q.Get("state") != "" {
		t.Fatalf("a bare code read a state: %v", q)
	}
}
