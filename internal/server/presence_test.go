package server

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

// People on the same host see each other, and where; a personal host shows no one else.
func TestPresence(t *testing.T) {
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	handler, _ := s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	c := &http.Client{}
	token := func(name string) string {
		u, _ := s.store.AddLocalUser(name, "pw", false, nil)
		_, secret, _ := s.store.NewToken(store.KindAPI, u.ID, "t", 0)
		return secret
	}
	alice, bob := token("alice"), token("bob")
	shared, _, _ := s.store.AddHost("shared", "")
	bobs, _, _ := s.store.AddHost("bobs", "")
	bobUser, _ := s.store.FindUser("bob")
	s.store.UpdateHost(bobs.ID, map[string]any{"owner": bobUser.ID})

	beat := func(tok, client, host, thread string) (int, []any) {
		code, res := postJSON(t, c, srv.URL+"/v1/presence", tok, map[string]string{"clientId": client, "hostId": host, "threadId": thread})
		list, _ := res["present"].([]any)
		return code, list
	}
	if code, list := beat(bob, "b1", shared.ID, "t1"); code != 200 || len(list) != 0 {
		t.Fatalf("bob alone: %d %v", code, list)
	}
	beat(bob, "b2", shared.ID, "t2")
	code, list := beat(alice, "a1", shared.ID, "t1")
	if code != 200 || len(list) != 2 {
		t.Fatalf("alice sees: %d %v", code, list)
	}
	if first := list[0].(map[string]any); first["name"] != "bob" || first["threadId"] != "t1" {
		t.Fatalf("first: %v", first)
	}
	if code, list := beat(bob, "b1", shared.ID, "t1"); code != 200 || len(list) != 1 || list[0].(map[string]any)["name"] != "alice" {
		t.Fatalf("bob sees: %d %v (not himself)", code, list)
	}
	// Everyone else on the session, oneself in another browser tab too, is a client.
	postJSON(t, c, srv.URL+"/v1/presence", bob, map[string]any{"clientId": "b1", "hostId": shared.ID, "threadId": "t1"})
	postJSON(t, c, srv.URL+"/v1/presence", alice, map[string]any{"clientId": "a2", "hostId": shared.ID, "threadId": "t1"})
	_, res := postJSON(t, c, srv.URL+"/v1/presence", alice, map[string]any{"clientId": "a1", "hostId": shared.ID, "threadId": "t1"})
	if clients, _ := res["clients"].([]any); len(clients) != 2 {
		t.Fatalf("clients on t1 besides a1: %v", res["clients"])
	}
	if code, _ := beat(alice, "a1", bobs.ID, ""); code != http.StatusNotFound {
		t.Fatalf("alice on bob's personal host: %d", code)
	}
	if code, _ := beat("", "x", shared.ID, ""); code != http.StatusUnauthorized {
		t.Fatalf("without an account: %d", code)
	}
}

// A picture is saved as one's own, served to anyone signed in, and shown with presence.
func TestAvatar(t *testing.T) {
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	handler, _ := s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	c := &http.Client{}
	u, _ := s.store.AddLocalUser("dana", "pw", false, nil)
	_, tok, _ := s.store.NewToken(store.KindAPI, u.ID, "t", 0)
	patch := func(body map[string]any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("PATCH", srv.URL+"/v1/me", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	code, me := patch(map[string]any{"avatar": "data:image/png;base64," + png})
	url, _ := me["avatarUrl"].(string)
	if code != 200 || url == "" {
		t.Fatalf("set: %d %v", code, me)
	}
	get := func(token string) (int, string) {
		req, _ := http.NewRequest("GET", srv.URL+url, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode, res.Header.Get("Content-Type")
	}
	if code, ct := get(tok); code != 200 || ct != "image/png" {
		t.Fatalf("serve: %d %s", code, ct)
	}
	if code, _ := get(""); code != http.StatusUnauthorized {
		t.Fatalf("serve without an account: %d", code)
	}
	if code, _ := patch(map[string]any{"avatar": "data:text/html;base64,PHNjcmlwdD4="}); code != http.StatusBadRequest {
		t.Fatalf("a page as a picture: %d", code)
	}
	if code, me := patch(map[string]any{"avatar": ""}); code != 200 || (me["avatarUrl"] != nil && me["avatarUrl"] != "") {
		t.Fatalf("remove: %d %v", code, me)
	}
	if code, _ := get(tok); code != http.StatusNotFound {
		t.Fatalf("serve after removing: %d", code)
	}
}

// One browser drives a session: a free seat goes to the first who asks, a held one only to
// someone who saw who held it, and it frees itself when its holder leaves.
func TestDriverSeat(t *testing.T) {
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	handler, _ := s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	c := &http.Client{}
	u, _ := s.store.AddLocalUser("alice", "pw", false, nil)
	_, tok, _ := s.store.NewToken(store.KindAPI, u.ID, "t", 0)
	host, _, _ := s.store.AddHost("shared", "")
	beat := func(client, thread string, take bool, from string) string {
		t.Helper()
		code, res := postJSON(t, c, srv.URL+"/v1/presence", tok, map[string]any{"clientId": client, "hostId": host.ID, "threadId": thread, "take": take, "from": from})
		if code != 200 {
			t.Fatalf("heartbeat: %d %v", code, res)
		}
		d, _ := res["driver"].(string)
		return d
	}
	beatRelease := func(client, thread string) string {
		t.Helper()
		_, res := postJSON(t, c, srv.URL+"/v1/presence", tok, map[string]any{"clientId": client, "hostId": host.ID, "threadId": thread, "release": true})
		d, _ := res["driver"].(string)
		return d
	}
	if d := beat("a", "t1", false, ""); d != "" {
		t.Fatalf("no one asked, yet %q drives", d)
	}
	if d := beat("a", "t1", true, ""); d != "a" {
		t.Fatalf("first to ask: %q", d)
	}
	if d := beat("b", "t1", true, ""); d != "a" {
		t.Fatalf("a second asking for a free seat that was just taken: %q", d)
	}
	if d := beat("b", "t1", true, "a"); d != "b" {
		t.Fatalf("taking over from the holder one saw: %q", d)
	}
	// Only its holder can give it up.
	if d := beatRelease("a", "t1"); d != "b" {
		t.Fatalf("released by someone not holding it: %q", d)
	}
	if d := beatRelease("b", "t1"); d != "" {
		t.Fatalf("released by its holder: %q", d)
	}
	// Having handed it back, b is not waiting for it: a is the one left to take it.
	if _, res := postJSON(t, c, srv.URL+"/v1/presence", tok, map[string]any{"clientId": "a", "hostId": host.ID, "threadId": "t1"}); len(res["clients"].([]any)) != 0 {
		t.Fatalf("a sees others waiting for the seat: %v", res["clients"])
	}
	beat("b", "t1", true, "")
	// Its holder going elsewhere frees the seat.
	beat("b", "t2", false, "")
	if d := beat("a", "t1", false, ""); d != "" {
		t.Fatalf("after the holder left: %q", d)
	}

	// Someone else's seat is not one's to take; an administrator may take it, or hand it on.
	bobUser, _ := s.store.AddLocalUser("bob", "pw", false, nil)
	_, bobTok, _ := s.store.NewToken(store.KindAPI, bobUser.ID, "t", 0)
	root, _ := s.store.AddLocalUser("root", "pw", true, nil)
	_, rootTok, _ := s.store.NewToken(store.KindAPI, root.ID, "t", 0)
	as := func(tok, client string, body map[string]any) string {
		t.Helper()
		body["clientId"], body["hostId"], body["threadId"] = client, host.ID, "t3"
		code, res := postJSON(t, c, srv.URL+"/v1/presence", tok, body)
		if code != 200 {
			t.Fatalf("heartbeat: %d %v", code, res)
		}
		d, _ := res["driver"].(string)
		return d
	}
	if d := as(tok, "a", map[string]any{"take": true}); d != "a" {
		t.Fatalf("alice on a free seat: %q", d)
	}
	if d := as(bobTok, "bob1", map[string]any{"take": true, "from": "a"}); d != "a" {
		t.Fatalf("bob took alice's seat: %q", d)
	}
	as(rootTok, "root1", map[string]any{})
	if d := as(rootTok, "root1", map[string]any{"giveTo": "bob1", "from": "a"}); d != "bob1" {
		t.Fatalf("an administrator handing the seat to bob: %q", d)
	}
	if d := as(rootTok, "root1", map[string]any{"take": true, "from": "bob1"}); d != "root1" {
		t.Fatalf("an administrator taking the seat: %q", d)
	}
	// A client id is the caller's to say: naming alice's does not make bob her, to take or let go of her seat.
	if d := as(tok, "a", map[string]any{"take": true, "from": "root1"}); d != "root1" {
		t.Fatalf("alice took an administrator's seat: %q", d)
	}
	as(rootTok, "root1", map[string]any{"release": true})
	if d := as(tok, "a", map[string]any{"take": true}); d != "a" {
		t.Fatalf("alice on the freed seat: %q", d)
	}
	as(bobTok, "a", map[string]any{"release": true})
	as(bobTok, "a", map[string]any{"take": true, "from": "a"})
	if d := as(tok, "a", map[string]any{}); d != "a" {
		t.Fatalf("bob, naming alice's client id, moved her seat: %q", d)
	}
	s.mu.Lock()
	held := s.seats[host.ID+"/t3"]
	s.mu.Unlock()
	if held != u.ID+"/a" {
		t.Fatalf("the seat is held by %q, want alice's", held)
	}
}

// The host hears who drives each of its threads as it connects and whenever that changes, newer word after
// older, so it can hold changes to a thread to its driver; a host terminal's seat is not a thread's.
func TestHostToldWhoDrives(t *testing.T) {
	s, srv, u := newSignInServer(t)
	fh := connectFakeHost(t, s, srv)
	var seq uint64
	told := func(want map[string]string) {
		t.Helper()
		select {
		case req := <-fh.seats:
			if !maps.Equal(req.Drivers, want) || req.Seq <= seq {
				t.Fatalf("told %v (seq %d after %d), want %v", req.Drivers, req.Seq, seq, want)
			}
			seq = req.Seq
		case <-time.After(5 * time.Second):
			t.Fatalf("the host was not told %v", want)
		}
	}
	told(map[string]string{})
	_, tok, _ := s.store.NewToken(store.KindAPI, u.ID, "t", 0)
	beat := func(body map[string]any) {
		t.Helper()
		body["hostId"] = fh.id
		if code, res := postJSON(t, &http.Client{}, srv.URL+"/v1/presence", tok, body); code != 200 {
			t.Fatalf("heartbeat: %d %v", code, res)
		}
	}
	beat(map[string]any{"clientId": "a", "threadId": "t1", "take": true})
	told(map[string]string{"t1": u.ID})
	// Nothing changed: nothing to say.
	beat(map[string]any{"clientId": "a", "threadId": "t1"})
	beat(map[string]any{"clientId": "b", "threadId": "t1", "release": true})
	beat(map[string]any{"clientId": "b", "terminalId": "term", "take": true})
	select {
	case req := <-fh.seats:
		t.Fatalf("told %v with no thread's seat changed", req.Drivers)
	case <-time.After(200 * time.Millisecond):
	}
	// The holder went to a terminal, so the next heartbeat on t1 frees it.
	beat(map[string]any{"clientId": "a", "terminalId": "term"})
	beat(map[string]any{"clientId": "b", "threadId": "t1"})
	told(map[string]string{})
}

// A host terminal has a driver seat as a thread does, kept apart from every thread's.
func TestTerminalSeat(t *testing.T) {
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	handler, _ := s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	c := &http.Client{}
	u, _ := s.store.AddLocalUser("alice", "pw", false, nil)
	_, tok, _ := s.store.NewToken(store.KindAPI, u.ID, "t", 0)
	host, _, _ := s.store.AddHost("shared", "")
	beat := func(body map[string]any) (string, []any) {
		t.Helper()
		body["hostId"] = host.ID
		code, res := postJSON(t, c, srv.URL+"/v1/presence", tok, body)
		if code != 200 {
			t.Fatalf("heartbeat %v: %d %v", body, code, res)
		}
		d, _ := res["driver"].(string)
		clients, _ := res["clients"].([]any)
		return d, clients
	}
	if d, _ := beat(map[string]any{"clientId": "a", "terminalId": "x1", "take": true}); d != "a" {
		t.Fatalf("first to ask for the terminal: %q", d)
	}
	// The same id as a thread is another place: its seat is free, and its own.
	if d, _ := beat(map[string]any{"clientId": "b", "threadId": "x1"}); d != "" {
		t.Fatalf("thread x1 has the terminal's driver: %q", d)
	}
	if d, _ := beat(map[string]any{"clientId": "b", "threadId": "x1", "take": true}); d != "b" {
		t.Fatalf("thread x1 taken: %q", d)
	}
	if d, clients := beat(map[string]any{"clientId": "c", "terminalId": "x1"}); d != "a" || len(clients) != 1 {
		t.Fatalf("watcher on the terminal: %q %v", d, clients)
	}
	// One's other tab takes it over from the holder it saw.
	if d, _ := beat(map[string]any{"clientId": "c", "terminalId": "x1", "take": true}); d != "a" {
		t.Fatalf("took a held seat without saying from whom: %q", d)
	}
	if d, _ := beat(map[string]any{"clientId": "c", "terminalId": "x1", "take": true, "from": "a"}); d != "c" {
		t.Fatalf("other tab taking over: %q", d)
	}
	if d, _ := beat(map[string]any{"clientId": "c", "terminalId": "x1", "release": true}); d != "" {
		t.Fatalf("released: %q", d)
	}
	if d, _ := beat(map[string]any{"clientId": "a", "terminalId": "x1", "take": true}); d != "a" {
		t.Fatalf("a free seat again: %q", d)
	}
	// Its holder going quiet frees it.
	s.mu.Lock()
	s.present[u.ID+"/a"].seen = s.present[u.ID+"/a"].seen.Add(-2 * presenceTTL)
	s.mu.Unlock()
	if d, _ := beat(map[string]any{"clientId": "c", "terminalId": "x1"}); d != "" {
		t.Fatalf("after the holder went quiet: %q", d)
	}
	// None of it moved the thread's seat.
	if d, _ := beat(map[string]any{"clientId": "b", "threadId": "x1"}); d != "b" {
		t.Fatalf("thread x1 after the terminal's seat moved: %q", d)
	}
	// Another account on the host neither sees alice on her terminal nor reaches its seat.
	_, btok, _ := func() (any, string, error) {
		b, _ := s.store.AddLocalUser("bob", "pw", false, nil)
		return s.store.NewToken(store.KindAPI, b.ID, "t", 0)
	}()
	_, res := postJSON(t, c, srv.URL+"/v1/presence", btok, map[string]any{"clientId": "z", "hostId": host.ID, "terminalId": "x1", "take": true})
	// Only alice's tab on thread x1 shows; he sits alone, in a seat of his own.
	if p, _ := res["present"].([]any); len(p) != 1 || p[0].(map[string]any)["threadId"] != "x1" || len(res["clients"].([]any)) != 0 {
		t.Fatalf("bob on alice's terminal sees: %v", res)
	}
	if d, clients := beat(map[string]any{"clientId": "c", "terminalId": "x1", "take": true}); d != "c" || len(clients) != 0 {
		t.Fatalf("alice after bob asked for her terminal: %q %v", d, clients)
	}
	_, res = postJSON(t, c, srv.URL+"/v1/presence", btok, map[string]any{"clientId": "z", "hostId": host.ID})
	if p, _ := res["present"].([]any); len(p) != 1 || p[0].(map[string]any)["terminalId"] != "" {
		t.Fatalf("bob sees alice's terminal: %v", p)
	}
	code, _ := postJSON(t, c, srv.URL+"/v1/presence", tok, map[string]any{"clientId": "a", "hostId": host.ID, "terminalId": "x1", "threadId": "t1"})
	if code != http.StatusBadRequest {
		t.Fatalf("a terminal and a thread at once: %d", code)
	}
}

// A personal host's owner takes someone else's seat, hands it on, and is told to the host as changing that thread,
// only once the host's settings let them; its other members never do.
func TestOwnerTakesSeats(t *testing.T) {
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	handler, _ := s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	account := func(name string) (*store.User, string) {
		u, _ := s.store.AddLocalUser(name, "pw", false, nil)
		_, tok, _ := s.store.NewToken(store.KindAPI, u.ID, "t", 0)
		return u, tok
	}
	alice, aliceTok := account("alice")
	bob, bobTok := account("bob")
	carol, carolTok := account("carol")
	h, _, _ := s.store.AddHost("alice-mac", alice.ID)
	_ = s.store.AddMember(h.ID, bob.ID)
	_ = s.store.AddMember(h.ID, carol.ID)
	as := func(tok, client string, body map[string]any) string {
		t.Helper()
		body["clientId"], body["hostId"], body["threadId"] = client, h.ID, "t1"
		code, res := postJSON(t, &http.Client{}, srv.URL+"/v1/presence", tok, body)
		if code != 200 {
			t.Fatalf("heartbeat: %d %v", code, res)
		}
		d, _ := res["driver"].(string)
		return d
	}
	ctxOf := func(u *store.User) context.Context {
		return context.WithValue(context.Background(), ctxKey{}, &principal{user: u})
	}
	set := func(u *store.User, on bool) error {
		_, err := s.UpdateHost(ctxOf(u), &inabav1.UpdateHostRequest{Id: h.ID, OwnerTakesSeats: &on})
		return err
	}
	// Both: drive-any is what makes the host hold to it, takes_seats what the clients offer.
	drivesAny := func(u *store.User) bool {
		h, _ := s.store.Host(h.ID)
		grant, told := slices.Contains(s.grantsOn(ctxOf(u), h, u), rpc.PermDriveAny), s.hostFor(ctxOf(u), h).TakesSeats
		if grant != told {
			t.Fatalf("%s: drive-any sent %v, takes_seats %v", u.Name, grant, told)
		}
		return grant
	}

	as(aliceTok, "a", map[string]any{})
	if d := as(bobTok, "b", map[string]any{"take": true}); d != "b" {
		t.Fatalf("bob on a free seat: %q", d)
	}
	// Off, as it starts: the owner is like anyone else.
	if d := as(aliceTok, "a", map[string]any{"take": true, "from": "b"}); d != "b" {
		t.Fatalf("the owner took bob's seat with the setting off: %q", d)
	}
	if drivesAny(alice) {
		t.Error("the owner is told to the host as changing others' threads with the setting off")
	}
	if err := set(bob, true); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("a member turned the setting on: %v", err)
	}
	if err := set(alice, true); err != nil {
		t.Fatal(err)
	}
	if !drivesAny(alice) {
		t.Error("the owner is not told to the host as changing others' threads with the setting on")
	}
	if drivesAny(bob) || drivesAny(carol) {
		t.Error("a member is told to the host as changing others' threads")
	}
	as(carolTok, "c", map[string]any{})
	if d := as(aliceTok, "a", map[string]any{"giveTo": "c", "from": "b"}); d != "c" {
		t.Fatalf("the owner handing bob's seat to carol: %q", d)
	}
	if d := as(aliceTok, "a", map[string]any{"take": true, "from": "c"}); d != "a" {
		t.Fatalf("the owner taking carol's seat: %q", d)
	}
	if d := as(bobTok, "b", map[string]any{"take": true, "from": "a"}); d != "a" {
		t.Fatalf("a member took the owner's seat: %q", d)
	}
	if err := set(alice, false); err != nil {
		t.Fatal(err)
	}
	as(aliceTok, "a", map[string]any{"release": true})
	as(bobTok, "b", map[string]any{"take": true})
	if d := as(aliceTok, "a", map[string]any{"take": true, "from": "b"}); d != "b" || drivesAny(alice) {
		t.Fatalf("the owner took bob's seat once the setting was off again: %q", d)
	}
	// A shared host has no owner to let in.
	shared, _, _ := s.store.AddHost("shared", "")
	root, _ := s.store.AddLocalUser("root", "pw", true, nil)
	on := true
	if _, err := s.UpdateHost(ctxOf(root), &inabav1.UpdateHostRequest{Id: shared.ID, OwnerTakesSeats: &on}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("set on a shared host: %v", err)
	}
}
