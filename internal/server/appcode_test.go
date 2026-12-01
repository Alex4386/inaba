package server

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return b64(sum[:])
}

func TestOIDCComesBackToThePageItLeft(t *testing.T) {
	idp := newMockIdP(t, "s3cret")
	_, srv := newOIDCServer(t, idp, OIDCConfig{})
	for next, want := range map[string]string{
		"/ui/device?code=ABCD-EFGH": "/ui/device?code=ABCD-EFGH",
		// Never another site, nor a page outside the web UI.
		"//evil.example/ui/":   "/ui/",
		"https://evil.example": "/ui/",
		"/ui/../v1/tokens":     "/ui/",
		"/ui\\evil":            "/ui/",
	} {
		c := browser()
		_, callback := startLoginAt(t, c, srv, "/auth/oidc/login?next="+url.QueryEscape(next))
		res := get(t, c, callback)
		if res.StatusCode != http.StatusFound || res.Header.Get("Location") != want {
			t.Errorf("next %q: %d %q, want %q", next, res.StatusCode, res.Header.Get("Location"), want)
		}
	}
}

func TestAnAppSignsInByCodeAndVerifier(t *testing.T) {
	idp := newMockIdP(t, "s3cret")
	s, srv := newOIDCServer(t, idp, OIDCConfig{})
	verifier := "a-verifier-the-app-keeps-to-itself-0123456789"
	c := browser()
	_, callback := startLoginAt(t, c, srv, "/auth/oidc/login?app="+challengeOf(verifier))
	res := get(t, c, callback)
	loc, _ := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != http.StatusFound || loc == nil || loc.Scheme+"://"+loc.Host+loc.Path != appCallback || loc.Query().Get("code") == "" {
		t.Fatalf("callback: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	// The browser is not signed in by it: the app is.
	for _, k := range res.Cookies() {
		if k.Name == sessionCookie && k.Value != "" {
			t.Fatal("an app's sign-in left a session in the browser")
		}
	}
	code := loc.Query().Get("code")
	ctx := context.Background()

	// The code without its verifier gets nothing, and is spent by trying.
	if _, err := s.ExchangeAppCode(ctx, &inabav1.ExchangeAppCodeRequest{Code: code, Verifier: "someone-else"}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("wrong verifier: %v", err)
	}
	if _, err := s.ExchangeAppCode(ctx, &inabav1.ExchangeAppCodeRequest{Code: code, Verifier: verifier}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("a spent code: %v", err)
	}

	// A fresh one, with its verifier, is a token that signs the user in.
	c = browser()
	_, callback = startLoginAt(t, c, srv, "/auth/oidc/login?app="+challengeOf(verifier))
	loc, _ = url.Parse(get(t, c, callback).Header.Get("Location"))
	got, err := s.ExchangeAppCode(ctx, &inabav1.ExchangeAppCodeRequest{Code: loc.Query().Get("code"), Verifier: verifier, Name: "yoke on a phone"})
	if err != nil || got.Secret == "" || got.Token.GetName() != "yoke on a phone" {
		t.Fatalf("exchange: %v %v", got, err)
	}
	// It lasts as a web sign-in does, not for ever.
	if tok, err := s.store.LookupToken(got.Secret); err != nil || tok.ExpiresAt == nil || tok.ExpiresAt.After(time.Now().Add(sessionTTL+time.Minute)) {
		t.Fatalf("expires %v, %v", tok, err)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/inaba.v1.AuthService/WhoAmI", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+got.Secret)
	if who, err := http.DefaultClient.Do(req); err != nil || who.StatusCode != http.StatusOK {
		t.Fatalf("the token does not sign in: %v %v", who, err)
	}
	// The exchange is reached without signing in.
	req, _ = http.NewRequest("POST", srv.URL+"/inaba.v1.AuthService/ExchangeAppCode", strings.NewReader(`{"code":"x","verifier":"y"}`))
	req.Header.Set("Content-Type", "application/json")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("unsigned exchange: %v %v", res, err)
	}
}

func TestAnAppsFailedSignInGoesBackToTheApp(t *testing.T) {
	idp := newMockIdP(t, "s3cret")
	_, srv := newOIDCServer(t, idp, OIDCConfig{AllowedUsers: []string{"nobody@example.com"}})
	c := browser()
	_, callback := startLoginAt(t, c, srv, "/auth/oidc/login?app="+challengeOf("v"))
	res := get(t, c, callback)
	if loc := res.Header.Get("Location"); res.StatusCode != http.StatusFound || loc != appCallback+"?error=refused" {
		t.Fatalf("refused: %d %q", res.StatusCode, loc)
	}
	// One whose cookie is gone (an old tab, a browser that dropped it) goes back to the app too.
	c = browser()
	_, callback = startLoginAt(t, c, srv, "/auth/oidc/login?app="+challengeOf("v"))
	c.Jar, _ = cookiejar.New(nil)
	if loc := get(t, c, callback).Header.Get("Location"); loc != appCallback+"?error=expired" {
		t.Fatalf("no cookie: %q", loc)
	}
	// A challenge that is not one is refused before the provider is asked.
	if res := get(t, browser(), srv.URL+"/auth/oidc/login?app=not-a-challenge"); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad challenge: %d", res.StatusCode)
	}
}
