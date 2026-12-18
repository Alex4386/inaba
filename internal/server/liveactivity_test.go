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
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

// A Live Activity is started only on the caller's own app device for a thread they can see, and is
// pushed each change of the thread's phase, sealed to the device, until the turn ends.
func TestLiveActivities(t *testing.T) {
	key, _ := ecdh.X25519().GenerateKey(rand.Reader)
	var mu sync.Mutex
	var got []push.RelayRequest
	gone, fail := false, 0
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in push.RelayRequest
		json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		defer mu.Unlock()
		got = append(got, in)
		if gone {
			w.WriteHeader(http.StatusGone)
		} else if fail > 0 {
			fail--
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer relay.Close()
	// take is what the relay was sent since last time, as "handle event phase at high", opened as the widget would;
	// no state's stamp is before the one before (a failed push is sent again as it was), and APNs's timestamp is
	// its second or, to keep one activity's seconds apart, a little after; ats is those timestamps.
	var lastSent int64
	var ats []int64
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
				Title, HostName            string
				Sent                       int64
				Planned                    string
				Until                      int64
			}
			if err != nil || json.Unmarshal(plain, &st) != nil {
				t.Fatalf("not opened: %q, %v", plain, err)
			}
			if st.Sent < lastSent || in.At < st.Sent/1000 || in.At > st.Sent/1000+60 || st.HostName != "box" {
				t.Fatalf("stamped %d after %d, at %d, of %q", st.Sent, lastSent, in.At, st.HostName)
			}
			lastSent = st.Sent
			ats = append(ats, in.At)
			line := fmt.Sprintf("%s %s %s %d %v", in.Handle, in.Activity, st.Phase, st.At, in.High)
			if st.AgentsRunning != nil || st.AgentsTotal != nil {
				line += fmt.Sprintf(" %d/%d", *st.AgentsRunning, *st.AgentsTotal)
			}
			if st.Planned != "" {
				line += fmt.Sprintf(" %s@%d", st.Planned, st.Until)
			}
			if st.Thread != "" {
				line += " " + st.Host + "/" + st.Thread
			}
			if st.Activity != "" {
				line += " · " + st.Activity
			}
			if st.Title != "" {
				line += " «" + st.Title + "»"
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
	// Counts, words and titles are held back past activityEvery but where it says.
	every, first := activityEvery, retryFirst
	activityEvery, retryFirst = 0, 20*time.Millisecond
	defer func() { activityEvery, retryFirst = every, first }()
	// wait is what the relay is sent within a while, n pushes.
	wait := func(n int) []string {
		out := take()
		for deadline := time.Now().Add(5 * time.Second); len(out) < n && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			out = append(out, take()...)
		}
		return out
	}
	// A push that fails is tried again by itself, after a while.
	fail = 1
	s.liveAlert(h.ID, state("working"), true)
	if got := wait(2); fmt.Sprint(got) != "[act update working 1700000000 false act update working 1700000000 false]" {
		t.Fatalf("tried again: %v", got)
	}
	s.liveAlert(h.ID, state("working"), true)
	s.liveAlert(h.ID, state("bogus"), true)
	s.liveAlert(h.ID, state("waiting"), true)
	// A host that tells phases is not read from its alerts: its turn ended while a task runs.
	s.liveAlert(h.ID, &inabav1.Alert{Event: "turn.ended", ThreadId: "t1"}, true)
	s.liveAlert(h.ID, state("needsYou"), true)
	s.liveAlert(h.ID, state("done"), true)
	s.liveAlert(h.ID, state("working"), true)
	want := []string{"act update waiting 1700000000 true", "act update needsYou 1700000000 true", "act end done 1700000000 true"}
	ats = nil
	if got := take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("pushed %v", got)
	}
	// Made in the same second, each goes as a second of its own, so APNs keeps their order.
	if len(ats) != 3 || ats[0] >= ats[1] || ats[1] >= ats[2] {
		t.Fatalf("timestamps %v", ats)
	}

	// An activity given while the thread works is told when its phase began, which the app does not know. Its
	// background agents' counts are pushed as they change, and when the phase began as the host says it, the
	// server keeping none of its own; counts a host gets wrong are not.
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	agents := func(phase string, running, total uint32, sec int64) *inabav1.Alert {
		return &inabav1.Alert{Event: "thread.state", ThreadId: "t1", Message: phase, AgentsRunning: running, AgentsTotal: total, At: timestamppb.New(time.Unix(sec, 0))}
	}
	s.liveAlert(h.ID, agents("working", 0, 0, 1700000000), true)
	s.liveAlert(h.ID, agents("working", 3, 4, 1700000000), true)
	s.liveAlert(h.ID, agents("working", 3, 4, 1700000000), true)
	s.liveAlert(h.ID, agents("waiting", 1, 4, 1700000400), true)
	s.liveAlert(h.ID, agents("waiting", 1, 4, 1700000500), true)
	s.liveAlert(h.ID, agents("waiting", 5, 4, 1700000500), true)
	s.liveAlert(h.ID, &inabav1.Alert{Event: "thread.state", ThreadId: "t1", Message: "waiting"}, true)
	s.liveAlert(h.ID, agents("done", 0, 0, 1700000000), true)
	want = []string{"act update working 1700000000 false", "act update working 1700000000 false 3/4", "act update waiting 1700000400 true 1/4",
		"act update waiting 1700000500 false 1/4", "act update waiting 1700000500 false", "act update waiting 0 false", "act end done 1700000000 true"}
	if got := take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("with agents: %v", got)
	}

	// A turn over that the host will go on with by itself counts down in place of ending: a resume once the usage
	// limit resets, a suggestion sent; called off, it ends.
	planned := func(phase, what, activity string, until int64) *inabav1.Alert {
		return &inabav1.Alert{Event: "thread.state", ThreadId: "t1", Message: phase, At: at, Planned: what, Until: timestamppb.New(time.Unix(until, 0)), Activity: activity}
	}
	s.liveAlert(h.ID, state("working"), true)
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	s.liveAlert(h.ID, planned("failed", "resume", "", 1700003600), true)
	s.liveAlert(h.ID, state("working"), true)
	s.liveAlert(h.ID, planned("done", "continue", "Run the tests", 1700000600), true)
	s.liveAlert(h.ID, planned("done", "bogus", "", 1700000600), true)
	want = []string{"act update working 1700000000 false", "act update failed 1700000000 true resume@1700003600", "act update working 1700000000 true",
		"act update done 1700000000 true continue@1700000600 · Run the tests", "act end done 1700000000 true"}
	if got := take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("planned: %v", got)
	}

	// What the agent is doing is pushed as it changes, on one line and cut short, the phase's timer left where it is.
	doing := func(phase, activity string, sec int64) *inabav1.Alert {
		return &inabav1.Alert{Event: "thread.state", ThreadId: "t1", Message: phase, Activity: activity, At: timestamppb.New(time.Unix(sec, 0))}
	}
	long := strings.Repeat("가", 100)
	s.liveAlert(h.ID, doing("working", "Bash: go test", 1700000800), true)
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	s.liveAlert(h.ID, doing("working", "Bash: go test", 1700000800), true)
	s.liveAlert(h.ID, doing("working", "Read:\n  a.go", 1700000800), true)
	s.liveAlert(h.ID, doing("working", long, 1700000800), true)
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
	if want := []string{"act update working 1700001000 false · A", "act update working 1700001000 false · D"}; fmt.Sprint(held) != fmt.Sprint(want) {
		t.Fatalf("held back: %v", held)
	}
	s.liveAlert(h.ID, doing("needsYou", "", 1700001100), true)
	s.liveAlert(h.ID, doing("done", "", 1700000000), true)
	if want := []string{"act update needsYou 1700001100 true", "act end done 1700000000 true"}; fmt.Sprint(take()) != fmt.Sprint(want) {
		t.Fatal("a phase held back")
	}
	// So are the counts of many agents finishing, and a title, the latest of each at once.
	s.liveAlert(h.ID, agents("working", 0, 0, 1700001200), true)
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	for i := range 30 {
		s.liveAlert(h.ID, agents("working", uint32(30-i), 30, 1700001200), true)
	}
	renamed := agents("working", 1, 30, 1700001200)
	renamed.ThreadTitle = "  a\nnew   name "
	s.liveAlert(h.ID, renamed, true)
	if want := []string{"act update working 1700001200 false", "act update working 1700001200 false 1/30 «a new name»"}; fmt.Sprint(wait(2)) != fmt.Sprint(want) {
		t.Fatal("agents held back")
	}
	activityEvery = 0
	// The host's new name goes to its activities with the state they have.
	if err := s.store.UpdateHost(h.ID, map[string]any{"name": "box"}); err != nil {
		t.Fatal(err)
	}
	s.liveHostRenamed(h.ID)
	if want := []string{"act update working 1700001200 false 1/30 «a new name»"}; fmt.Sprint(take()) != fmt.Sprint(want) {
		t.Fatal("not told the host's name")
	}
	// A state older than one that went is not sent after it, as from a timer that ran alongside.
	key1 := activityKey{h.ID, "t1"}
	s.activitiesMu.Lock()
	a1, older := s.activities[key1][0], s.seenPhases[key1]
	s.activitiesMu.Unlock()
	older.stamp--
	s.pushActivities(h.ID, key1, older, []duePush{{a1, false}})
	if got := take(); len(got) != 0 {
		t.Fatalf("an older state: %v", got)
	}
	// An end whose push fails is tried again, as no other state comes after it.
	fail = 2
	s.liveAlert(h.ID, state("done"), true)
	if got := wait(3); fmt.Sprint(got) != fmt.Sprint([]string{"act end done 1700000000 true", "act end done 1700000000 true", "act end done 1700000000 true"}) {
		t.Fatalf("an end tried again: %v", got)
	}

	// An activity given after its turn ended is ended at once; one given as a new turn works is not.
	s.liveAlert(h.ID, state("done"), true)
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	if got := take(); fmt.Sprint(got) != "[act end done 1700000000 true]" || len(s.activities) != 0 {
		t.Fatalf("given late: %v, kept %v", got, s.activities)
	}
	// Unless the app says it started the activity after that end: a new turn's, before the host tells it.
	s.liveAlert(h.ID, state("done"), true)
	since := func(d time.Duration) error {
		_, err := n.StartLiveActivity(as(ann), &inabav1.StartLiveActivityRequest{DeviceId: phone.ID, HostId: h.ID, ThreadId: "t1", Handle: "act", Since: timestamppb.New(at.AsTime().Add(d))})
		return err
	}
	if err := since(time.Minute); err != nil || len(take()) != 0 || len(s.activities) != 1 {
		t.Fatalf("started after the end: %v, kept %v", err, s.activities)
	}
	// Within a few seconds of it, clocks apart, it is its own.
	if err := since(startSkew / 2); err != nil || fmt.Sprint(take()) != "[act end done 1700000000 true]" || len(s.activities) != 0 {
		t.Fatalf("started at the end: %v, kept %v", err, s.activities)
	}
	s.liveAlert(h.ID, state("working"), true)

	// An older host's alerts tell what they can.
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
	s.liveAlert(h.ID, &inabav1.Alert{Event: "input.needed", ThreadId: "t1", At: at}, false)
	s.liveAlert(h.ID, &inabav1.Alert{Event: "turn.failed", ThreadId: "t1", At: at}, false)
	want = []string{"act update working 1700000000 false", "act update needsYou 1700000000 true", "act end failed 1700000000 true"}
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
	want = []string{"registration update working 1700000000 false " + h.ID + "/t1", "registration update waiting 1700000000 true " + h.ID + "/t1", "registration end done 1700000000 true " + h.ID + "/t1"}
	if got := take(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("fcm: %v", got)
	}

	// A handle the relay no longer takes, a deleted thread (ended), and a removed device are forgotten.
	s.liveAlert(h.ID, state("working"), true)
	gone = true
	_ = start(as(ann), phone.ID, h.ID, "t1", "act")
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
	every := activityEvery
	activityEvery = 0
	defer func() { activityEvery = every }()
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
	// A call that fell behind is not let lose the end: it is held, in place of the states before it, for when it catches up.
	for len(ch) < cap(ch) {
		ch <- &inabav1.Notification{}
	}
	_ = start(as(ann), "t1")
	for _, phase := range []string{"working", "needsYou", "done"} {
		s.liveAlert(h.ID, &inabav1.Alert{Event: "thread.state", ThreadId: "t1", Message: phase, At: timestamppb.New(at)}, true)
	}
	if held := s.watchLive[ch]; len(held) != 1 || held[activityKey{h.ID, "t1"}].GetLive().GetPhase() != "done" {
		t.Fatalf("held %v", held)
	}
}

// An activity given with no phase of the last minute to go by, as after a server restart or long after its
// turn ended, is told where the thread is by asking the host: here its end.
func TestLiveActivityAsksTheHost(t *testing.T) {
	w := newReachWorld(t)
	s, key := w.s, activityKey{w.b.ID, w.tb.Id}
	if _, err := w.hb.StartTurn(rpc.Trusted(context.Background()), &inabav1.StartTurnRequest{ThreadId: w.tb.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	// The host's alert stream tells the turn's end; the restart forgets it.
	for {
		s.activitiesMu.Lock()
		seen := s.seenPhases[key].phase == "done"
		if seen {
			s.seenPhases = nil
		}
		s.activitiesMu.Unlock()
		if seen {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	ch := make(chan *inabav1.Notification, 4)
	s.watchersMu.Lock()
	s.watchers = map[string]map[chan *inabav1.Notification]struct{}{w.m.ID: {ch: {}}}
	s.watchersMu.Unlock()
	// The asks wait for a slot, as after a restart when every app gives its activities at once.
	for range askSlots {
		s.askSlots <- struct{}{}
	}
	if _, err := (notifications{s: s}).StartLiveActivity(asUser(context.Background(), w.m), &inabav1.StartLiveActivityRequest{HostId: w.b.ID, ThreadId: w.tb.Id}); err != nil {
		t.Fatal(err)
	}
	// Another activity on the thread meanwhile is not asked for again, and takes the answer too.
	s.activitiesMu.Lock()
	asking := s.asking[key]
	s.activities[key] = append(s.activities[key], &liveActivity{user: w.m.ID, device: "other", watch: true})
	s.activitiesMu.Unlock()
	s.askPhase(w.b.ID, w.m.ID, key)
	if !asking {
		t.Fatal("not asking")
	}
	for range askSlots {
		<-s.askSlots
	}
	// What the watchers are told of the thread's state; the turn's own notification may come too.
	live := func(wait time.Duration) *inabav1.Notification {
		for timeout := time.After(wait); ; {
			select {
			case m := <-ch:
				if m.GetLive() != nil {
					return m
				}
			case <-timeout:
				return nil
			}
		}
	}
	for range 2 {
		if m := live(5 * time.Second); m.GetLive().GetPhase() != "done" || m.GetThreadId() != w.tb.Id {
			t.Fatalf("told %v", m)
		}
	}
	if m := live(200 * time.Millisecond); m != nil {
		t.Fatalf("asked twice: told %v", m)
	}
	s.activitiesMu.Lock()
	defer s.activitiesMu.Unlock()
	if len(s.activities) != 0 {
		t.Fatalf("kept %v", s.activities)
	}
}
