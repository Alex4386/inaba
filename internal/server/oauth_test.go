package server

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
	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

// oauthPost posts a form or JSON body and answers the status and the JSON it got back.
func oauthPost(t *testing.T, url, contentType, body string, basic ...string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if len(basic) == 2 {
		req.SetBasicAuth(basic[0], basic[1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestRedirectRules(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://claude.ai/api/mcp/auth_callback": true,
		"http://127.0.0.1:33418/callback":         true,
		"http://[::1]/cb":                         true,
		"http://localhost:6274/oauth/callback":    true,
		"cursor://anysphere.cursor-retrieval/x":   true,
		"http://evil.example/cb":                  false,
		"https://claude.ai/cb#frag":               false,
		"javascript:alert(1)":                     false,
		"DATA:text/html,hi":                       false,
		"file:///etc/passwd":                      false,
		"me.alex4386.inaba://auth-callback":       false,
		"/relative":                               false,
		"https:///nohost":                         false,
	} {
		if got := checkRedirect(raw) == nil; got != ok {
			t.Errorf("%s: allowed %v, want %v", raw, got, ok)
		}
	}
	c := &store.OAuthClient{RedirectURIs: []string{"http://127.0.0.1:1000/cb", "https://claude.ai/cb"}}
	for raw, ok := range map[string]bool{
		"http://127.0.0.1:1000/cb":  true,
		"http://127.0.0.1:2000/cb":  true, // only the port differs, on loopback
		"http://127.0.0.1:2000/x":   false,
		"http://[::1]:1000/cb":      false,
		"https://claude.ai/cb":      true,
		"https://claude.ai/cb/":     false, // https matches exactly
		"https://claude.ai:8443/cb": false,
	} {
		if registered(c, raw) != ok {
			t.Errorf("%s: registered %v, want %v", raw, !ok, ok)
		}
	}
	if got := clientName("  Cla‮ude\n\x00 Desktop  "); got != "Cla ude Desktop" {
		t.Errorf("client name: %q", got)
	}
	if got := clientName(strings.Repeat("가", 150)); len([]rune(got)) != 100 {
		t.Errorf("a long name: %d", len([]rune(got)))
	}
	if clientName("​") != "MCP client" {
		t.Error("an empty name")
	}
	for raw, ok := range map[string]bool{
		"https://inaba.example/mcp": true, "https://INABA.example:443/mcp/": true,
		"https://inaba.example/other": false, "https://inaba.example:8443/mcp": false, "http://inaba.example/mcp": false,
	} {
		if resourceKey(raw) == resourceKey("https://inaba.example/mcp") != ok {
			t.Errorf("resource %s: %v", raw, !ok)
		}
	}
}

// An MCP client signs in the way claude.ai's connectors do, and gets no more than the person allowed.
func TestOAuthSignsMCPClientsIn(t *testing.T) {
	ctx := context.Background()
	// Pages anywhere may frame the app, but never its consent page.
	s, err := New(ctx, Config{DataPath: filepath.Join(testdir.New(t), "state.db"), PublicURL: "https://inaba.example/", FrameAncestors: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	handler, _ := s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	u, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	_, session, _ := s.store.NewToken(store.KindSession, u.ID, "browser", time.Hour)
	me := withUser(s, u, session)
	const form, js = "application/x-www-form-urlencoded", "application/json"
	register := `{"client_name":"Claude","redirect_uris":["http://127.0.0.1:1000/cb"],"token_endpoint_auth_method":"none","grant_types":["authorization_code","refresh_token"]}`

	// Off: none of it is there.
	for _, p := range []string{"/.well-known/oauth-authorization-server", "/ui/oauth/authorize"} {
		if res, _ := http.Get(srv.URL + p); res.StatusCode != http.StatusNotFound {
			t.Fatalf("%s while off: %d", p, res.StatusCode)
		}
	}
	for _, p := range []string{"/oauth/register", "/oauth/token"} {
		if code, _ := oauthPost(t, srv.URL+p, js, register); code != http.StatusNotFound {
			t.Fatalf("%s while off: %d", p, code)
		}
	}
	setMCP(t, s, true)

	res, _ := http.Get(srv.URL + "/.well-known/oauth-authorization-server")
	var meta map[string]any
	_ = json.NewDecoder(res.Body).Decode(&meta)
	res.Body.Close()
	if meta["issuer"] != "https://inaba.example" || meta["authorization_endpoint"] != "https://inaba.example/ui/oauth/authorize" ||
		meta["authorization_response_iss_parameter_supported"] != true || meta["jwks_uri"] != nil || res.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("metadata: %v", meta)
	}
	res, _ = http.Get(srv.URL + "/ui/oauth/authorize?client_id=x")
	res.Body.Close()
	if res.Header.Get("Content-Security-Policy") != "frame-ancestors 'none'" || res.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("the consent page may be framed: %v", res.Header)
	}

	// Registering: a redirect a code must not go to is refused, and so is a grant inaba has not.
	for _, bad := range []string{
		`{"redirect_uris":["http://evil.example/cb"]}`, `{"redirect_uris":["me.alex4386.inaba://auth-callback"]}`,
		`{"redirect_uris":["javascript:alert(1)"]}`, `{"redirect_uris":["https://a.example/cb"],"grant_types":["implicit"]}`, `{"redirect_uris":[]}`,
	} {
		if code, out := oauthPost(t, srv.URL+"/oauth/register", js, bad); code != http.StatusBadRequest {
			t.Fatalf("registered %s: %d %v", bad, code, out)
		}
	}
	code, out := oauthPost(t, srv.URL+"/oauth/register", js, register)
	client, _ := out["client_id"].(string)
	if code != http.StatusCreated || client == "" || out["client_secret"] != nil {
		t.Fatalf("register: %d %v", code, out)
	}

	verifier := "a-verifier-long-enough-for-pkce-0123456789abcdef"
	query := func() *inabav1.AuthorizationQuery {
		return &inabav1.AuthorizationQuery{
			ClientId: client, RedirectUri: "http://127.0.0.1:5555/cb", ResponseType: "code", CodeChallenge: challengeOf(verifier),
			CodeChallengeMethod: "S256", Scope: "threads.act", State: "xyz", Resource: "https://INABA.example/mcp/",
		}
	}
	got, err := s.GetAuthorization(me, query())
	if err != nil || got.ClientName != "Claude" || got.RedirectHost != "" || !got.FirstTime || !slices.Equal(got.Scopes, []string{scopeRead, scopeAct}) {
		t.Fatalf("authorization: %v %v", got, err)
	}
	// Anything wrong is the page's error, never a redirect to the client.
	for name, change := range map[string]func(q *inabav1.AuthorizationQuery){
		"a redirect not registered": func(q *inabav1.AuthorizationQuery) { q.RedirectUri = "https://evil.example/cb" },
		"another resource":          func(q *inabav1.AuthorizationQuery) { q.Resource = "https://inaba.example/other" },
		"no challenge":              func(q *inabav1.AuthorizationQuery) { q.CodeChallenge = "" },
		"plain challenge":           func(q *inabav1.AuthorizationQuery) { q.CodeChallengeMethod = "plain" },
		"an unknown client":         func(q *inabav1.AuthorizationQuery) { q.ClientId = "nobody" },
		"an unknown scope":          func(q *inabav1.AuthorizationQuery) { q.Scope = "threads.admin" },
	} {
		q := query()
		change(q)
		if _, err := s.GetAuthorization(me, q); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("%s: %v", name, err)
		}
		if r, err := s.Authorize(me, &inabav1.AuthorizeRequest{Query: q, Scopes: []string{scopeRead}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("%s was allowed: %v %v", name, r, err)
		}
	}
	denied, err := s.Authorize(me, &inabav1.AuthorizeRequest{Query: query(), Deny: true})
	if err != nil || !strings.HasPrefix(denied.RedirectUrl, "http://127.0.0.1:5555/cb?") || !strings.Contains(denied.RedirectUrl, "error=access_denied") ||
		!strings.Contains(denied.RedirectUrl, "state=xyz") || !strings.Contains(denied.RedirectUrl, "iss=https%3A%2F%2Finaba.example") || strings.Contains(denied.RedirectUrl, "code=") {
		t.Fatalf("deny: %v %v", denied, err)
	}
	// The person allows less than was asked: read alone.
	codeOf := func() string {
		t.Helper()
		r, err := s.Authorize(me, &inabav1.AuthorizeRequest{Query: query(), Scopes: []string{scopeRead}})
		if err != nil {
			t.Fatal(err)
		}
		back, _ := url.Parse(r.RedirectUrl)
		if back.Query().Get("state") != "xyz" || back.Query().Get("iss") != "https://inaba.example" {
			t.Fatalf("allow: %s", r.RedirectUrl)
		}
		return back.Query().Get("code")
	}
	exchange := func(code, verifier, resource string) (int, map[string]any) {
		return oauthPost(t, srv.URL+"/oauth/token", form, url.Values{
			"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "client_id": {client},
			"redirect_uri": {"http://127.0.0.1:5555/cb"}, "resource": {resource},
		}.Encode())
	}

	// A wrong verifier gets nothing, and the code is gone with it.
	c := codeOf()
	if status, out := exchange(c, "wrong", ""); status != http.StatusBadRequest || out["error"] != "invalid_grant" {
		t.Fatalf("a wrong verifier: %d %v", status, out)
	}
	if status, _ := exchange(c, verifier, ""); status != http.StatusBadRequest {
		t.Fatalf("the code after a wrong verifier: %d", status)
	}
	if status, out := exchange(codeOf(), verifier, "https://elsewhere.example/mcp"); status != http.StatusBadRequest || out["error"] != "invalid_target" {
		t.Fatalf("another resource at the token endpoint: %d %v", status, out)
	}
	c = codeOf()
	status, tokens := exchange(c, verifier, "https://inaba.example/mcp")
	access, _ := tokens["access_token"].(string)
	refresh, _ := tokens["refresh_token"].(string)
	if status != http.StatusOK || access == "" || refresh == "" || tokens["token_type"] != "Bearer" || tokens["scope"] != scopeRead {
		t.Fatalf("token: %d %v", status, tokens)
	}
	if status, _ := exchange(c, verifier, ""); status != http.StatusBadRequest {
		t.Fatalf("a code used twice: %d", status)
	}

	// The access token works on /mcp, with the tools of what was allowed, and nowhere else.
	cs, err := mcpSession(t, srv.URL, access)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_hosts", Arguments: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if list, _ := cs.ListTools(ctx, nil); len(list.Tools) != 5 {
		t.Fatalf("a read grant has %d tools", len(list.Tools))
	}
	if code := postJSON200(t, srv.URL, access); code != http.StatusUnauthorized {
		t.Fatalf("an access token on the API: %d", code)
	}
	if code := mcpStatus(t, srv.URL+"/mcp", refresh); code != http.StatusUnauthorized {
		t.Fatalf("a refresh token on /mcp: %d", code)
	}

	// The grant is a signed-in app, with what it may do.
	apps, _ := s.ListApps(me, &inabav1.ListAppsRequest{})
	if len(apps.Apps) != 1 || apps.Apps[0].ClientName != "Claude" || !slices.Equal(apps.Apps[0].Scopes, []string{scopeRead}) {
		t.Fatalf("apps: %v", apps)
	}
	grant := apps.Apps[0].Id
	if got, _ := s.GetAuthorization(me, query()); got.FirstTime {
		t.Fatal("a client with a grant is new")
	}

	refreshWith := func(token string) (int, map[string]any) {
		return oauthPost(t, srv.URL+"/oauth/token", form, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {client}}.Encode())
	}
	status, next := refreshWith(refresh)
	if status != http.StatusOK || next["refresh_token"] == refresh || next["access_token"] == nil {
		t.Fatalf("refresh: %d %v", status, next)
	}
	// The access token before it ends with the refresh.
	if code := mcpStatus(t, srv.URL+"/mcp", access); code != http.StatusUnauthorized {
		t.Fatalf("an access token after a refresh: %d", code)
	}
	// The one replaced, at once, as a client refreshing twice would: refused, and the grant stays.
	if status, _ := refreshWith(refresh); status != http.StatusBadRequest {
		t.Fatalf("a replaced refresh token: %d", status)
	}
	if apps, _ := s.ListApps(me, &inabav1.ListAppsRequest{}); len(apps.Apps) != 1 {
		t.Fatal("a refresh within the grace revoked the grant")
	}
	// Later, it is a copy someone else holds: the grant ends, its access tokens with it.
	if err := s.store.UsedToken(grant, "", "", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	newAccess, _ := next["access_token"].(string)
	if status, _ := refreshWith(refresh); status != http.StatusBadRequest {
		t.Fatalf("a reused refresh token: %d", status)
	}
	if status, _ := refreshWith(next["refresh_token"].(string)); status != http.StatusBadRequest {
		t.Fatalf("the grant's refresh token after a reuse: %d", status)
	}
	for _, a := range []string{access, newAccess} {
		if code := mcpStatus(t, srv.URL+"/mcp", a); code != http.StatusUnauthorized {
			t.Fatalf("an access token of a revoked grant: %d", code)
		}
	}

	// A code asked for with a resource is redeemed only with it.
	if status, out := exchange(codeOf(), verifier, ""); status != http.StatusBadRequest || out["error"] != "invalid_grant" {
		t.Fatalf("a code without its resource: %d %v", status, out)
	}

	// Revoking a grant among the apps ends its access tokens.
	_, tokens = exchange(codeOf(), verifier, "https://inaba.example/mcp")
	access = tokens["access_token"].(string)
	apps, _ = s.ListApps(me, &inabav1.ListAppsRequest{})
	if _, err := s.RevokeApp(me, &inabav1.RevokeAppRequest{Id: apps.Apps[0].Id}); err != nil {
		t.Fatal(err)
	}
	if code := mcpStatus(t, srv.URL+"/mcp", access); code != http.StatusUnauthorized {
		t.Fatalf("an access token of a revoked grant: %d", code)
	}

	// A client with a secret signs in with it; a public one may not send one.
	code, out = oauthPost(t, srv.URL+"/oauth/register", js, `{"redirect_uris":["https://chatgpt.example/cb"]}`)
	secret, _ := out["client_secret"].(string)
	if code != http.StatusCreated || secret == "" || out["token_endpoint_auth_method"] != "client_secret_basic" {
		t.Fatalf("a confidential client: %d %v", code, out)
	}
	body := url.Values{"grant_type": {"authorization_code"}, "code": {"x"}}.Encode()
	if code, out := oauthPost(t, srv.URL+"/oauth/token", form, body, out["client_id"].(string), "wrong"); code != http.StatusUnauthorized || out["error"] != "invalid_client" {
		t.Fatalf("a wrong secret: %d %v", code, out)
	}
	if code, _ := oauthPost(t, srv.URL+"/oauth/token", form, body, client, "made-up"); code != http.StatusUnauthorized {
		t.Fatalf("a public client with a secret: %d", code)
	}

	// Switched off again, all of it is gone.
	setMCP(t, s, false)
	if _, err := s.Authorize(me, &inabav1.AuthorizeRequest{Query: query(), Scopes: []string{scopeRead}}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("authorize while off: %v", err)
	}
	if code, _ := exchange("x", verifier, ""); code != http.StatusNotFound {
		t.Fatalf("the token endpoint while off: %d", code)
	}
	if res, _ := http.Get(srv.URL + "/.well-known/oauth-authorization-server"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("metadata while off: %d", res.StatusCode)
	}
}

// Without an https origin for a public URL there is no OAuth, though tokens still work on /mcp.
func TestOAuthNeedsAnHTTPSOrigin(t *testing.T) {
	for _, public := range []string{"", "http://inaba.example", "https://example.com/inaba"} {
		s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "state.db"), PublicURL: public})
		if err != nil {
			t.Fatal(err)
		}
		setMCP(t, s, true)
		handler, _ := s.Handler()
		srv := httptest.NewServer(handler)
		for _, p := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource/mcp"} {
			if res, _ := http.Get(srv.URL + p); res.StatusCode != http.StatusNotFound {
				t.Errorf("%q %s: %d", public, p, res.StatusCode)
			}
		}
		if code, _ := oauthPost(t, srv.URL+"/oauth/register", "application/json", `{"redirect_uris":["https://a.example/cb"]}`); code != http.StatusNotFound {
			t.Errorf("%q register: %d", public, code)
		}
		srv.Close()
	}
}
