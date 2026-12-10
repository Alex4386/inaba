package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

// An app's sign-in is listed and ended apart from the API tokens, signs requests in as one does,
// and says where and when it was made and last used, the client's address read through a trusted proxy.
func TestAppSignInsAreListedApartFromAPITokens(t *testing.T) {
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db"), TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	u, _ := s.store.AddLocalUser("erin", "pw", false, nil)
	_, script, _ := s.store.NewToken(store.KindAPI, u.ID, "ci", 0)
	call := func(method, path, token, from string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Forwarded-For", from)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = jsonDecode(res, &out)
		return res.StatusCode, out
	}

	verifier := "a-verifier-the-app-keeps-to-itself-0123456789"
	code, _ := s.newAppCode(u.ID, challengeOf(verifier))
	ctx := context.WithValue(context.Background(), clientIPKey{}, netip.MustParseAddr("203.0.113.7"))
	made, err := s.ExchangeAppCode(ctx, &inabav1.ExchangeAppCodeRequest{Code: code, Verifier: verifier, Name: "Inaba Yoke on Pixel 9"})
	if err != nil {
		t.Fatal(err)
	}
	app := made.Token.Id
	if tok, err := s.store.Token(app); err != nil || tok.Kind != store.KindApp || tok.CreatedIP != "203.0.113.7" {
		t.Fatalf("the app's sign-in: %+v %v", tok, err)
	}
	if code, me := call("GET", "/v1/auth/me", made.Secret, "198.51.100.2"); code != 200 || me["name"] != "erin" {
		t.Fatalf("the app's token does not sign in: %d %v", code, me)
	}

	if code, res := call("GET", "/v1/tokens", script, ""); code != 200 || len(res["tokens"].([]any)) != 1 || res["tokens"].([]any)[0].(map[string]any)["name"] != "ci" {
		t.Fatalf("API tokens: %d %v", code, res)
	}
	listed := func(token string) map[string]any {
		t.Helper()
		code, res := call("GET", "/v1/me/apps", token, "198.51.100.2")
		apps, _ := res["apps"].([]any)
		if code != 200 || len(apps) != 1 {
			t.Fatalf("apps: %d %v", code, res)
		}
		return apps[0].(map[string]any)
	}
	if got := listed(made.Secret); got["id"] != app || got["name"] != "Inaba Yoke on Pixel 9" || got["current"] != true ||
		got["createdIp"] != "203.0.113.7" || got["lastIp"] != "198.51.100.2" || got["lastUsedAt"] == nil || got["expiresAt"] == nil {
		t.Fatalf("the app, from itself: %v", got)
	}
	if got := listed(script); got["current"] == true {
		t.Fatalf("the app, from a script: %v", got)
	}

	// The same address's use is written at most every usedEvery; a new address at once, for the history.
	_ = s.store.UsedToken(app, "198.51.100.2", "", time.Now().Add(-time.Minute))
	call("GET", "/v1/auth/me", made.Secret, "198.51.100.2")
	if tok, _ := s.store.Token(app); time.Since(*tok.LastUsedAt) < 30*time.Second {
		t.Fatalf("the same address written again at once: %+v", tok)
	}
	call("GET", "/v1/auth/me", made.Secret, "192.0.2.9")
	if tok, _ := s.store.Token(app); tok.LastIP != "192.0.2.9" || time.Since(*tok.LastUsedAt) > time.Minute {
		t.Fatalf("a new address not written at once: %+v", tok)
	}
	_ = s.store.UsedToken(app, "192.0.2.9", "", time.Now().Add(-usedEvery))
	call("GET", "/v1/auth/me", made.Secret, "192.0.2.9")
	if tok, _ := s.store.Token(app); time.Since(*tok.LastUsedAt) > time.Minute {
		t.Fatalf("not written after usedEvery: %+v", tok)
	}

	// Its history: every address it was used from, the latest first, its own only.
	if code, res := call("GET", "/v1/me/apps/"+app+"/addresses", made.Secret, "192.0.2.9"); code != 200 ||
		len(res["addresses"].([]any)) != 3 || res["addresses"].([]any)[0].(map[string]any)["ip"] != "192.0.2.9" {
		t.Fatalf("history: %d %v", code, res)
	}
	other, _ := s.store.AddLocalUser("mallory", "pw", false, nil)
	_, theirs, _ := s.store.NewToken(store.KindSession, other.ID, "", time.Hour)
	if code, res := call("GET", "/v1/me/apps/"+app+"/addresses", theirs, ""); code != http.StatusNotFound {
		t.Fatalf("another account's history: %d %v", code, res)
	}
	if _, err := s.ListSignInAddresses(withUser(s, u, made.Secret), &inabav1.ListSignInAddressesRequest{Id: s.mustToken(t, script)}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("an API token's history: %v", err)
	}

	// A location database, when the server has one, names where the last address is.
	s.locate = func(ip string, _ []string) (string, bool) { return "near " + ip, false }
	if got := listed(script); got["location"] != "near 192.0.2.9" {
		t.Fatalf("location: %v", got)
	}

	// An administrator still finds it among the accounts' tokens, to end a lost phone's.
	all, err := (admin{s}).ListUserTokens(trusted, &inabav1.ListUserTokensRequest{})
	if err != nil || len(all.Tokens) != 2 || all.Tokens[1].Token.Id != app || all.Tokens[1].UserName != "erin" {
		t.Fatalf("an administrator's list: %v %v", all, err)
	}

	// Each list ends only its own kind.
	if _, err := s.RevokeSession(withUser(s, u, script), &inabav1.RevokeSessionRequest{Id: app}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("an app ended as a browser: %v", err)
	}
	if _, err := s.RevokeApp(withUser(s, u, script), &inabav1.RevokeAppRequest{Id: app}); err != nil {
		t.Fatal(err)
	}
	if code, _ := call("GET", "/v1/auth/me", made.Secret, ""); code != http.StatusUnauthorized {
		t.Fatalf("a signed-out app still signs in: %d", code)
	}
}

// mustToken is the id of the token with secret.
func (s *Server) mustToken(t *testing.T, secret string) string {
	t.Helper()
	tok, err := s.store.LookupToken(secret)
	if err != nil {
		t.Fatal(err)
	}
	return tok.ID
}

// withUser is a call's context as authenticate makes it, for the token with secret.
func withUser(s *Server, u *store.User, secret string) context.Context {
	tok, _ := s.store.LookupToken(secret)
	return context.WithValue(context.Background(), ctxKey{}, &principal{user: u, token: tok})
}
