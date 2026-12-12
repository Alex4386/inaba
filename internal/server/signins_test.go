package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/internal/tunnel"
)

func newSignInServer(t *testing.T) (*Server, *httptest.Server, *store.User) {
	t.Helper()
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	// Before its folder goes: the hosts' links and what they started stop first.
	t.Cleanup(func() { s.Close() })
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

// fakeHost is a connected shared host whose every call streams until the caller goes. It hands
// over the EndPeers and SetSeats calls it gets, and the headers of the others.
type fakeHost struct {
	id       string
	endPeers chan *inabav1.EndPeersRequest
	seats    chan *inabav1.SetSeatsRequest
	calls    chan http.Header
}

func connectFakeHost(t *testing.T, s *Server, srv *httptest.Server) *fakeHost {
	t.Helper()
	h, secret, err := s.store.AddHost("h", "")
	if err != nil {
		t.Fatal(err)
	}
	l, err := tunnel.Dial(context.Background(), srv.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	fh := &fakeHost{id: h.ID, endPeers: make(chan *inabav1.EndPeersRequest, 16), seats: make(chan *inabav1.SetSeatsRequest, 16), calls: make(chan http.Header, 16)}
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == inabav1connect.AlertServiceSetSeatsProcedure {
			body, _ := io.ReadAll(r.Body)
			req := &inabav1.SetSeatsRequest{}
			if err := proto.Unmarshal(body, req); err != nil {
				t.Errorf("SetSeats: %v", err)
			}
			fh.seats <- req
			w.Header().Set("Content-Type", "application/proto")
			return
		}
		if r.URL.Path == inabav1connect.AlertServiceEndPeersProcedure {
			body, _ := io.ReadAll(r.Body)
			req := &inabav1.EndPeersRequest{}
			if err := proto.Unmarshal(body, req); err != nil {
				t.Errorf("EndPeers: %v", err)
			}
			fh.endPeers <- req
			w.Header().Set("Content-Type", "application/proto")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/inaba.v1.ThreadService/") {
			fh.calls <- r.Header.Clone()
		}
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	for !s.answers(h.ID) {
		time.Sleep(10 * time.Millisecond)
	}
	return fh
}

// told waits for the host to be told to end a sign-in's direct connections.
func (fh *fakeHost) told(t *testing.T, user string, tokens ...string) {
	t.Helper()
	select {
	case req := <-fh.endPeers:
		if req.UserId != user || !slices.Equal(req.TokenIds, tokens) {
			t.Fatalf("EndPeers: %v, want user %q tokens %v", req, user, tokens)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the host was not told to end the direct connections of %q %v", user, tokens)
	}
}

// openStream starts a call through the relay and answers a channel closed once it ends.
func openStream(t *testing.T, srv *httptest.Server, hostID, secret string) <-chan struct{} {
	t.Helper()
	req, _ := http.NewRequest("POST", srv.URL+"/hosts/"+hostID+"/inaba.v1.ThreadService/Subscribe", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("open a stream: %v %v", res, err)
	}
	ended := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		close(ended)
	}()
	return ended
}

func ends(t *testing.T, ended <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: the open stream went on", what)
	}
}

func goesOn(t *testing.T, ended <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ended:
		t.Fatalf("%s: a stream of another sign-in ended", what)
	case <-time.After(100 * time.Millisecond):
	}
}

var trusted = context.WithValue(context.Background(), trustedKey{}, true)

// Streams through the relay are signed in once, as they open; revoking their token, signing out,
// a new password or deleting the account ends them then, not when they next reconnect.
func TestEndingASignInEndsItsOpenStreams(t *testing.T) {
	s, srv, u := newSignInServer(t)
	fh := connectFakeHost(t, s, srv)
	hostID := fh.id
	newToken := func(kind, owner string) (*store.Token, string) {
		tok, secret, err := s.store.NewToken(kind, owner, "t", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return tok, secret
	}

	// Revoking a token ends its streams and only its, and its direct connections to hosts, which
	// the host knows by the sign-in each relayed call names.
	revoked, revokedSecret := newToken(store.KindAPI, u.ID)
	_, otherSecret := newToken(store.KindAPI, u.ID)
	gone := openStream(t, srv, hostID, revokedSecret)
	if h := <-fh.calls; h.Get(rpc.TokenHeader) != revoked.ID || h.Get(rpc.TokenExpiresHeader) == "" {
		t.Fatalf("a relayed call names its sign-in as %q, running out %q", h.Get(rpc.TokenHeader), h.Get(rpc.TokenExpiresHeader))
	}
	other := openStream(t, srv, hostID, otherSecret)
	<-fh.calls
	if _, err := s.RevokeToken(as(u), &inabav1.RevokeTokenRequest{Id: revoked.ID}); err != nil {
		t.Fatal(err)
	}
	ends(t, gone, "a revoked token")
	fh.told(t, "", revoked.ID)
	goesOn(t, other, "a revoked token")

	// Signing out ends the browser's.
	signedOut, session := newToken(store.KindSession, u.ID)
	signedIn := openStream(t, srv, hostID, session)
	<-fh.calls
	if code, _ := postJSON(t, http.DefaultClient, srv.URL+"/v1/auth/logout", session, nil); code != 200 {
		t.Fatalf("logout: %d", code)
	}
	ends(t, signedIn, "signing out")
	fh.told(t, "", signedOut.ID)

	// A new password, set by the account or an administrator, ends its browser sign-ins; its app
	// sign-ins too when an administrator set it, or the account asked for that.
	appsToo := true
	for _, c := range []struct {
		what   string
		apps   bool
		change func() error
	}{
		{"a new password", false, func() error {
			_, err := s.ChangePassword(as(u), &inabav1.ChangePasswordRequest{CurrentPassword: "pw", NewPassword: "new-password"})
			return err
		}},
		// as(u) carries the account as it was, the first password with it.
		{"a new password that signs apps out", true, func() error {
			_, err := s.ChangePassword(as(u), &inabav1.ChangePasswordRequest{CurrentPassword: "pw", NewPassword: "newest-password", SignOutApps: &appsToo})
			return err
		}},
		{"a password an administrator set", true, func() error {
			_, err := (admin{s}).SetPassword(trusted, &inabav1.SetPasswordRequest{User: "erin", Password: "newer-password"})
			return err
		}},
	} {
		what, change := c.what, c.change
		tok, session := newToken(store.KindSession, u.ID)
		elsewhere := openStream(t, srv, hostID, session)
		<-fh.calls
		app, appSecret := newToken(store.KindApp, u.ID)
		inApp := openStream(t, srv, hostID, appSecret)
		<-fh.calls
		if err := change(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		ends(t, elsewhere, what)
		if c.apps {
			ends(t, inApp, what)
			fh.told(t, "", tok.ID, app.ID)
		} else {
			fh.told(t, "", tok.ID)
			goesOn(t, inApp, what)
			if _, err := s.store.DeleteToken(app.ID, u.ID); err != nil {
				t.Fatal(err)
			}
			s.endSignIns("", app.ID)
			ends(t, inApp, "a revoked app")
			fh.told(t, "", app.ID)
		}
	}
	goesOn(t, other, "a new password")

	// Deleting the account ends every one of its streams and direct connections, and no one else's.
	ann, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	_, annSecret := newToken(store.KindAPI, ann.ID)
	annStream := openStream(t, srv, hostID, annSecret)
	<-fh.calls
	if _, err := (admin{s}).DeleteUser(trusted, &inabav1.DeleteUserRequest{User: "erin"}); err != nil {
		t.Fatal(err)
	}
	ends(t, other, "a deleted account")
	fh.told(t, u.ID)
	goesOn(t, annStream, "a deleted account")
}

// Deleting an account takes its personal hosts with it, and their live tunnels too; a shared
// host stays connected.
func TestDeletingAnAccountClosesItsHostsTunnels(t *testing.T) {
	s, srv, u := newSignInServer(t)
	shared := connectFakeHost(t, s, srv)
	h, secret, err := s.store.AddHost("mine", u.ID)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tunnel.Dial(context.Background(), srv.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	served := make(chan error, 1)
	go func() { served <- http.Serve(l, http.NotFoundHandler()) }()
	for !s.answers(h.ID) {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := (admin{s}).DeleteUser(trusted, &inabav1.DeleteUserRequest{User: "erin"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-served:
	case <-time.After(5 * time.Second):
		t.Fatal("a deleted account's host is still connected")
	}
	if s.answers(h.ID) || !s.answers(shared.id) {
		t.Fatalf("after deleting the account: its host connected %v, the shared one %v", s.answers(h.ID), s.answers(shared.id))
	}
	if _, err := tunnel.Dial(context.Background(), srv.URL, secret); err == nil {
		t.Fatal("a deleted account's host connected again")
	}
}

// A call is cut as its sign-in runs out, unless the sign-in slid on in the meantime.
func TestAnExpiringSignInEndsItsCalls(t *testing.T) {
	s, _, u := newSignInServer(t)
	tok, _, err := s.store.NewToken(store.KindSession, u.ID, "", 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer s.track(ctx, tok, cancel)()
	// Used elsewhere meanwhile: the call goes on past the expiry it started with.
	if _, err := s.store.ExtendToken(tok.ID, 600*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	if ctx.Err() != nil {
		t.Fatal("a call was cut although its sign-in slid on")
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("a call went on past its sign-in's expiry")
	}
}
