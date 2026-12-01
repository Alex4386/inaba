package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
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
	// The app's page signs the browser in as the web UI does, single sign-on here.
	c := browser()
	_, callback := startLoginAt(t, c, srv, "/auth/oidc/login?next="+url.QueryEscape("/ui/?app="+challengeOf(verifier)))
	if res := get(t, c, callback); res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/ui/?app="+challengeOf(verifier) {
		t.Fatalf("back to the app's page: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	newCode := func() string {
		t.Helper()
		req, _ := http.NewRequest("POST", srv.URL+"/inaba.v1.AuthService/CreateAppCode", strings.NewReader(`{"challenge":"`+challengeOf(verifier)+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", srv.URL)
		res, err := c.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("CreateAppCode: %v %v", res, err)
		}
		var body struct{ CallbackUrl string }
		_ = json.NewDecoder(res.Body).Decode(&body)
		loc, _ := url.Parse(body.CallbackUrl)
		if loc == nil || loc.Scheme+"://"+loc.Host+loc.Path != appCallback || loc.Query().Get("code") == "" {
			t.Fatalf("callback %q", body.CallbackUrl)
		}
		return loc.Query().Get("code")
	}
	code := newCode()
	ctx := context.Background()

	// The code without its verifier gets nothing, and is spent by trying.
	if _, err := s.ExchangeAppCode(ctx, &inabav1.ExchangeAppCodeRequest{Code: code, Verifier: "someone-else"}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("wrong verifier: %v", err)
	}
	if _, err := s.ExchangeAppCode(ctx, &inabav1.ExchangeAppCodeRequest{Code: code, Verifier: verifier}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("a spent code: %v", err)
	}

	// A fresh one, with its verifier, is a token that signs the user in.
	got, err := s.ExchangeAppCode(ctx, &inabav1.ExchangeAppCodeRequest{Code: newCode(), Verifier: verifier, Name: "yoke on a phone"})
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

func TestOnlyASignedInBrowserGetsAnAppCode(t *testing.T) {
	idp := newMockIdP(t, "s3cret")
	s, srv := newOIDCServer(t, idp, OIDCConfig{})
	// Signed out, there is no code to hand.
	req, _ := http.NewRequest("POST", srv.URL+"/inaba.v1.AuthService/CreateAppCode", strings.NewReader(`{"challenge":"`+challengeOf("v")+`"}`))
	req.Header.Set("Content-Type", "application/json")
	if res, err := browser().Do(req); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("signed out: %v %v", res, err)
	}
	// A challenge that is not one is refused.
	u, err := s.store.OIDCUser("issuer sub", "someone")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAppCode(as(u), &inabav1.CreateAppCodeRequest{Challenge: "not-a-challenge"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("bad challenge: %v", err)
	}
}
