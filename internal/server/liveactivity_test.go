package server

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/pushseal"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

// A Live Activity is started only on the caller's own app device for a thread they can see, and is
// pushed each change of the thread's phase, sealed to the device, until the turn ends.
func TestLiveActivities(t *testing.T) {
	key, _ := ecdh.X25519().GenerateKey(rand.Reader)
	var mu sync.Mutex
	var got []push.RelayRequest
	gone, fail := false, false
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in push.RelayRequest
		json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		defer mu.Unlock()
		got = append(got, in)
		if gone {
			w.WriteHeader(http.StatusGone)
		} else if fail {
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer relay.Close()
	// take is what the relay was sent since last time, as "handle event phase at", opened as the widget would.
	take := func() []string {
		mu.Lock()
		defer mu.Unlock()
		var out []string
		for _, in := range got {
			sealed, _ := base64.RawURLEncoding.DecodeString(in.Sealed)
			plain, err := pushseal.Open(key, sealed)
			var st struct {
				Phase                      string
				At                         int64
				AgentsRunning, AgentsTotal *uint32
				Host, Thread, Activity     string
			}
			if err != nil || json.Unmarshal(plain, &st) != nil {
				t.Fatalf("not opened: %q, %v", plain, err)
			}
			line := fmt.Sprintf("%s %s %s %d %v", in.Handle, in.Activity, st.Phase, st.At, in.High)
			if st.AgentsRunning != nil || st.AgentsTotal != nil {
				line += fmt.Sprintf(" %d/%d", *st.AgentsRunning, *st.AgentsTotal)
			}
			if st.Thread != "" {
				line += " " + st.Host + "/" + st.Thread
			}
			if st.Activity != "" {
				line += " · " + st.Activity
			}
			out = append(out, line)
		}
		got = nil
		return out
	}
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db"), PushRelay: true, PushRelays: []string{relay.URL}})
	if err != nil {
		t.Fatal(err)
	}
	n := notifications{s: s}
	ann, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	bob, _ := s.store.AddLocalUser("bob", "pw", false, nil)
	h, _, _ := s.store.AddHost("box", "")
	admin, _ := s.store.AddLocalUser("root", "pw", true, nil)
	owned, _, _ := s.store.AddHost("bob's", bob.ID)
	adminKey, _ := ecdh.X25519().GenerateKey(rand.Reader)
	adminPhone := &store.PushDevice{UserID: admin.ID, Platform: "apns", Endpoint: "admin", Relay: relay.URL, P256dh: base64.RawURLEncoding.EncodeToString(adminKey.PublicKey().Bytes())}
	phone := &store.PushDevice{UserID: ann.ID, Platform: "apns", Endpoint: "device", Relay: relay.URL, P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())}
	browser := &store.PushDevice{UserID: ann.ID, Platform: "web", Endpoint: "https://fcm.googleapis.com/ann", P256dh: "x"}
	for _, d := range []*store.PushDevice{phone, browser, adminPhone} {
		if err := s.store.RegisterDevice(d); err != nil {
			t.Fatal(err)
		}
	}
	start := func(ctx context.Context, device, host, thread, handle string) error {
		_, err := n.StartLiveActivity(ctx, &inabav1.StartLiveActivityRequest{DeviceId: device, HostId: host, ThreadId: thread, Handle: handle})
		return err
	}
	for _, c := range []struct {
		ctx                          context.Context
		device, host, thread, handle string
		want                         connect.Code
	}{
		{context.Background(), phone.ID, h.ID, "t1", "act", connect.CodeUnauthenticated},
		{as(ann), phone.ID, "nohost", "t1", "act", connect.CodeNotFound},
		{as(ann), phone.ID, h.ID, "", "act", connect.CodeInvalidArgument},
		{as(ann), phone.ID, h.ID, "t1", "not a handle!", connect.CodeInvalidArgument},
		{as(ann), browser.ID, h.ID, "t1", "act", connect.CodeInvalidArgument},
		{as(bob), phone.ID, h.ID, "t1", "act", connect.CodeNotFound},
		// An administrator outside someone's host gets none of its alerts, so follows none of its threads.
		{as(admin), adminPhone.ID, owned.ID, "t1", "act", connect.CodeNotFound},
	} {
		if err := start(c.ctx, c.device, c.host, c.thread, c.handle); connect.CodeOf(err) != c.want {
			t.Fatalf("%+v: %v", c, err)
		}
	}
	if err := start(as(ann), phone.ID, h.ID, "t1", "old"); err != nil {
		t.Fatal(err)
	}
	// Started again on the same device, it takes the place of the first.
	if err := start(as(ann), phone.ID, h.ID, "t1", "act"); err != nil {
		t.Fatal(err)
	}
	at := timestamppb.New(time.Unix(1700000000, 0))
	state := func(phase string) *inabav1.Alert {
		return &inabav1.Alert{Event: "thread.state", ThreadId: "t1", Message: phase, At: at}
	}
	// A push that fails is tried again at the thread's next phase, even the same one.
	fail = true
	s.liveAlert(h.ID, state("working"), true)
	fail = false
	take()
	s.liveAlert(h.ID, state("working"), true)
	s.liveAlert(h.ID, state("working"), true)
	s.liveAlert(h.ID, state("bogus"), true)
	s.liveAlert(h.ID, state("waiting"), true)
	// A host that tells phases is not read from its alerts: its turn ended while a task runs.
	s.liveAlert(h.ID, &inabav1.Alert{Event: "turn.ended", ThreadId: "t1"}, true)
	s.liveAlert(h.ID, state("needsYou"), true)
	s.liveAlert(h.ID, state("done"), true)
	s.liveAlert(h.ID, state("working"), true)
	want := []string{"act update working 1700000000 false", "act update waiting 1700000000 false", "act update needsYou 1700000000 true", "act end done 1700000000 true"}
	if got := take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("pushed %v", got)
	}

	// Its background agents' counts are pushed as they change, timed from when the phase began (the
	// working above); counts a host gets wrong are not.
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	agents := func(phase string, running, total uint32, sec int64) *inabav1.Alert {
		return &inabav1.Alert{Event: "thread.state", ThreadId: "t1", Message: phase, AgentsRunning: running, AgentsTotal: total, At: timestamppb.New(time.Unix(sec, 0))}
	}
	s.liveAlert(h.ID, agents("working", 0, 0, 1700000100), true)
	s.liveAlert(h.ID, agents("working", 3, 4, 1700000200), true)
	s.liveAlert(h.ID, agents("working", 3, 4, 1700000300), true)
	s.liveAlert(h.ID, agents("waiting", 1, 4, 1700000400), true)
	s.liveAlert(h.ID, agents("waiting", 5, 4, 1700000500), true)
	s.liveAlert(h.ID, agents("done", 0, 0, 1700000000), true)
	want = []string{"act update working 1700000000 false", "act update working 1700000000 false 3/4", "act update waiting 1700000400 false 1/4",
		"act update waiting 1700000400 false", "act end done 1700000000 true"}
	if got := take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("with agents: %v", got)
	}

	// A phase seen past phaseMemory is not a new turn's start, as when the host's stream dropped before done.
	s.liveAlert(h.ID, agents("working", 0, 0, 1700000600), true)
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	s.activitiesMu.Lock()
	old := s.seenPhases[activityKey{h.ID, "t1"}]
	old.seen = old.seen.Add(-phaseMemory)
	s.seenPhases[activityKey{h.ID, "t1"}] = old
	s.activitiesMu.Unlock()
	s.liveAlert(h.ID, agents("working", 1, 1, 1700000700), true)
	s.liveAlert(h.ID, agents("done", 0, 0, 1700000000), true)
	if got := take(); fmt.Sprint(got) != fmt.Sprint([]string{"act update working 1700000700 false 1/1", "act end done 1700000000 true"}) {
		t.Fatalf("an old phase: %v", got)
	}

	// What the agent is doing is pushed as it changes, on one line and cut short, the phase's timer left where it is.
	every := activityEvery
	activityEvery = 0
	defer func() { activityEvery = every }()
	doing := func(phase, activity string, sec int64) *inabav1.Alert {
		return &inabav1.Alert{Event: "thread.state", ThreadId: "t1", Message: phase, Activity: activity, At: timestamppb.New(time.Unix(sec, 0))}
	}
	long := strings.Repeat("가", 100)
	s.liveAlert(h.ID, doing("working", "Bash: go test", 1700000800), true)
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	s.liveAlert(h.ID, doing("working", "Bash: go test", 1700000900), true)
	s.liveAlert(h.ID, doing("working", "Read:\n  a.go", 1700000900), true)
	s.liveAlert(h.ID, doing("working", long, 1700000900), true)
	s.liveAlert(h.ID, doing("done", "", 1700000000), true)
	want = []string{"act update working 1700000800 false · Bash: go test", "act update working 1700000800 false · Read: a.go",
		"act update working 1700000800 false · " + push.Cut(long, maxActivityText), "act end done 1700000000 true"}
	if got := take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("what the agent is doing: %v", got)
	}
	if len(push.Cut(long, maxActivityText)) > maxActivityText {
		t.Fatal("not cut short")
	}
	// Changes that come quicker than activityEvery go as one, the latest, once it has passed; a phase goes at once.
	activityEvery = 100 * time.Millisecond
	s.liveAlert(h.ID, doing("working", "A", 1700001000), true)
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	s.liveAlert(h.ID, doing("working", "B", 1700001000), true)
	s.liveAlert(h.ID, doing("working", "C", 1700001000), true)
	s.liveAlert(h.ID, doing("working", "D", 1700001000), true)
	held := take()
	for deadline := time.Now().Add(5 * time.Second); len(held) < 2 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		held = append(held, take()...)
	}
	if want := []string{"act update working 1700001000 false · B", "act update working 1700001000 false · D"}; fmt.Sprint(held) != fmt.Sprint(want) {
		t.Fatalf("held back: %v", held)
	}
	s.liveAlert(h.ID, doing("needsYou", "", 1700001100), true)
	s.liveAlert(h.ID, doing("done", "", 1700000000), true)
	if want := []string{"act update needsYou 1700001100 true", "act end done 1700000000 true"}; fmt.Sprint(take()) != fmt.Sprint(want) {
		t.Fatal("a phase held back")
	}

	// An activity given after its turn ended is ended at once; one given as a new turn works is not.
	s.liveAlert(h.ID, state("done"), true)
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	if got := take(); fmt.Sprint(got) != "[act end done 1700000000 true]" || len(s.activities) != 0 {
		t.Fatalf("given late: %v, kept %v", got, s.activities)
	}
	s.liveAlert(h.ID, state("working"), true)

	// An older host's alerts tell what they can.
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	s.liveAlert(h.ID, &inabav1.Alert{Event: "input.needed", ThreadId: "t1", At: at}, false)
	s.liveAlert(h.ID, &inabav1.Alert{Event: "turn.failed", ThreadId: "t1", At: at}, false)
	want = []string{"act update needsYou 1700000000 true", "act end failed 1700000000 true"}
	if got := take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("an older host's: %v", got)
	}

	// An Android device in FCM mode follows by its own registration, which the relay is given at each push,
	// told which thread inside the sealed state, as all its pushes come to that one registration.
	fcm := &store.PushDevice{UserID: ann.ID, Platform: "fcm", Endpoint: "registration", Relay: relay.URL, P256dh: phone.P256dh}
	if err := s.store.RegisterDevice(fcm); err != nil {
		t.Fatal(err)
	}
	s.liveAlert(h.ID, state("working"), true)
	if err := start(as(ann), fcm.ID, h.ID, "t1", ""); err != nil {
		t.Fatal(err)
	}
	s.liveAlert(h.ID, state("waiting"), true)
	s.liveAlert(h.ID, state("done"), true)
	want = []string{"registration update waiting 1700000000 false " + h.ID + "/t1", "registration end done 1700000000 true " + h.ID + "/t1"}
	if got := take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("fcm: %v", got)
	}

	// A handle the relay no longer takes, a deleted thread (ended), and a removed device are forgotten.
	s.liveAlert(h.ID, state("working"), true)
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	gone = true
	s.liveAlert(h.ID, state("working"), true)
	gone = false
	s.liveAlert(h.ID, state("waiting"), true)
	_ = start(as(ann), phone.ID, h.ID, "t2", "act")
	s.liveAlert(h.ID, &inabav1.Alert{Event: "thread.deleted", ThreadId: "t2"}, true)
	s.liveAlert(h.ID, &inabav1.Alert{Event: "thread.state", ThreadId: "t2", Message: "working"}, true)
	_ = start(as(ann), phone.ID, h.ID, "t3", "act")
	if err := s.store.DeleteDevice(ann.ID, phone.ID); err != nil {
		t.Fatal(err)
	}
	s.liveAlert(h.ID, &inabav1.Alert{Event: "thread.state", ThreadId: "t3", Message: "working"}, true)
	if got := take(); len(got) != 2 || !strings.HasPrefix(got[1], "act end done ") || len(s.activities) != 0 {
		t.Fatalf("pushed %v, kept %v", got, s.activities)
	}

	// An account follows at most maxActivities; the oldest goes.
	if err := s.store.RegisterDevice(phone); err != nil {
		t.Fatal(err)
	}
	for i := range maxActivities + 1 {
		if err := start(as(ann), phone.ID, h.ID, fmt.Sprint("t", i), "act"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	if _, first := s.activities[activityKey{h.ID, "t0"}]; len(s.activities) != maxActivities || first {
		t.Fatalf("kept %d, the first among them: %v", len(s.activities), first)
	}
}

// With no device, a turn is followed on the account's WatchNotifications calls, relay or none: each
// state as Notification.live alone, which an app that knows it not skips for having no title.
func TestLiveActivityOnWatchers(t *testing.T) {
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	n := notifications{s: s}
	ann, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	bob, _ := s.store.AddLocalUser("bob", "pw", false, nil)
	h, _, _ := s.store.AddHost("ann's", ann.ID)
	ch := make(chan *inabav1.Notification, 16)
	s.watchers = map[string]map[chan *inabav1.Notification]struct{}{ann.ID: {ch: {}}}
	start := func(ctx context.Context, thread string) error {
		_, err := n.StartLiveActivity(ctx, &inabav1.StartLiveActivityRequest{HostId: h.ID, ThreadId: thread})
		return err
	}
	if err := start(as(bob), "t1"); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("bob: %v", err)
	}
	// Twice is followed once.
	for range 2 {
		if err := start(as(ann), "t1"); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Unix(1700000000, 0)
	for _, c := range []struct {
		phase          string
		running, total uint32
	}{{"working", 0, 0}, {"working", 2, 3}, {"done", 0, 0}, {"working", 0, 0}} {
		s.liveAlert(h.ID, &inabav1.Alert{Event: "thread.state", ThreadId: "t1", Message: c.phase, AgentsRunning: c.running, AgentsTotal: c.total, At: timestamppb.New(at)}, true)
	}
	var got []string
	for len(ch) > 0 {
		m := <-ch
		if m.Title != "" || m.Body != "" || m.HostId != h.ID || m.ThreadId != "t1" || m.Live == nil {
			t.Fatalf("told %+v", m)
		}
		got = append(got, fmt.Sprintf("%s %d %d/%d", m.Live.Phase, m.Live.At.AsTime().Unix(), m.Live.AgentsRunning, m.Live.AgentsTotal))
	}
	// Ended, it is forgotten: the next turn's working is not told.
	if want := []string{"working 1700000000 0/0", "working 1700000000 2/3", "done 1700000000 0/0"}; fmt.Sprint(got) != fmt.Sprint(want) || len(s.activities) != 0 {
		t.Fatalf("told %v, kept %v", got, s.activities)
	}
}
