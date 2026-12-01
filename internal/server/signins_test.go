package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

func newSignInServer(t *testing.T) (*Server, *httptest.Server, *store.User) {
	t.Helper()
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	u, err := s.store.AddLocalUser("erin", "pw", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, srv, u
}

// whoAmI calls the server as a browser (cookie) or a script (bearer) does, and answers the status
// and the session cookie it was given back, if any.
func whoAmI(t *testing.T, srv *httptest.Server, secret string, cookie bool) (int, *http.Cookie) {
	t.Helper()
	req, _ := http.NewRequest("POST", srv.URL+"/inaba.v1.AuthService/WhoAmI", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	if cookie {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
	} else {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	for _, c := range res.Cookies() {
		if c.Name == sessionCookie {
			return res.StatusCode, c
		}
	}
	return res.StatusCode, nil
}

func expiry(t *testing.T, s *Server, secret string) *time.Time {
	t.Helper()
	tok, err := s.store.LookupToken(secret)
	if err != nil {
		t.Fatal(err)
	}
	return tok.ExpiresAt
}

// A sign-in in use is given a whole life again instead of running out mid-use, written at most
// once a day; a token made in settings, which never expires, is left so.
func TestSignInsSlideWhileInUse(t *testing.T) {
	s, srv, u := newSignInServer(t)

	// A browser's sign-in with an hour left: used, it lasts sessionTTL again, and the browser's
	// cookie is renewed with it.
	_, session, _ := s.store.NewToken(store.KindSession, u.ID, "", time.Hour)
	code, c := whoAmI(t, srv, session, true)
	if code != 200 || c == nil || c.Value != session || c.MaxAge != int(sessionTTL.Seconds()) {
		t.Fatalf("sliding a browser sign-in: %d %v", code, c)
	}
	if left := time.Until(*expiry(t, s, session)); left < sessionTTL-time.Minute {
		t.Fatalf("a used sign-in has %v left", left)
	}

	// Used again at once, it is not written again, and no cookie is sent.
	before := *expiry(t, s, session)
	if code, c := whoAmI(t, srv, session, true); code != 200 || c != nil {
		t.Fatalf("a fresh sign-in was renewed: %d %v", code, c)
	}
	if after := *expiry(t, s, session); !after.Equal(before) {
		t.Fatalf("a fresh sign-in was written again: %v then %v", before, after)
	}

	// An app's sign-in slides as well; sent as a bearer token, it gets no cookie.
	_, app, _ := s.store.NewToken(store.KindAPI, u.ID, "app", time.Hour)
	if code, c := whoAmI(t, srv, app, false); code != 200 || c != nil {
		t.Fatalf("an app's sign-in: %d %v", code, c)
	}
	if left := time.Until(*expiry(t, s, app)); left < sessionTTL-time.Minute {
		t.Fatalf("a used app sign-in has %v left", left)
	}

	// A token made in settings does not expire, and using it does not make it.
	_, api, _ := s.store.NewToken(store.KindAPI, u.ID, "ci", 0)
	if code, _ := whoAmI(t, srv, api, false); code != 200 || expiry(t, s, api) != nil {
		t.Fatalf("a token without expiry: %d %v", code, expiry(t, s, api))
	}

	// One that ran out is not brought back.
	_, gone, _ := s.store.NewToken(store.KindSession, u.ID, "", time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	if code, _ := whoAmI(t, srv, gone, true); code != http.StatusUnauthorized {
		t.Fatalf("an expired sign-in: %d", code)
	}
}
