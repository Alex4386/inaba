package server

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

// withdrawSender records the withdrawals pushed, by device, alongside the notifications.
type withdrawSender struct {
	fakeSender
	wmu  sync.Mutex
	took [][]string
	ats  []int64
}

func (f *withdrawSender) Send(ctx context.Context, d store.PushDevice, m push.Message) error {
	f.wmu.Lock()
	f.ats = append(f.ats, m.At)
	f.wmu.Unlock()
	return f.fakeSender.Send(ctx, d, m)
}

func (f *withdrawSender) Withdraw(_ context.Context, d store.PushDevice, m push.Message) error {
	f.wmu.Lock()
	defer f.wmu.Unlock()
	var tags []string
	for _, w := range m.Withdraw {
		tags = append(tags, d.UserID+":"+w.Tag)
	}
	f.took = append(f.took, tags)
	return nil
}

func (f *withdrawSender) withdrawn() [][]string {
	f.wmu.Lock()
	defer f.wmu.Unlock()
	out := f.took
	f.took = nil
	return out
}

func withdrawServer(t *testing.T) (*Server, *withdrawSender, *store.User, *store.User, string) {
	t.Helper()
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	f := &withdrawSender{}
	s.senders = map[string]push.Sender{"web": f}
	ann, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	bob, _ := s.store.AddLocalUser("bob", "pw", false, nil)
	h, _, _ := s.store.AddHost("box", "")
	for _, u := range []*store.User{ann, bob} {
		if err := s.store.RegisterDevice(&store.PushDevice{UserID: u.ID, Platform: "web", Endpoint: "https://fcm.googleapis.com/" + u.ID}); err != nil {
			t.Fatal(err)
		}
	}
	d, e := withdrawDelay, withdrawEvery
	t.Cleanup(func() { withdrawDelay, withdrawEvery = d, e })
	withdrawDelay, withdrawEvery = 0, 0
	return s, f, ann, bob, h.ID
}

// waitWithdrawn waits for n withdrawal pushes, which go after a timer.
func waitWithdrawn(t *testing.T, f *withdrawSender, n int) [][]string {
	t.Helper()
	var got [][]string
	for deadline := time.Now().Add(5 * time.Second); len(got) < n && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		got = append(got, f.withdrawn()...)
	}
	time.Sleep(50 * time.Millisecond)
	got = append(got, f.withdrawn()...)
	for _, g := range got {
		slices.Sort(g)
	}
	return got
}

// Reading a thread takes back, from the reader's devices only, its notifications up to what was read.
func TestWithdrawRead(t *testing.T) {
	s, f, ann, bob, host := withdrawServer(t)
	s.fanOut(host, &inabav1.Alert{Event: "input.needed", ThreadId: "t1", Seq: 3})
	s.fanOut(host, &inabav1.Alert{Event: "agent.notified", ThreadId: "t1", Seq: 5, Message: "half"})
	s.fanOut(host, &inabav1.Alert{Event: "turn.ended", ThreadId: "t1", Seq: 9})
	s.fanOut(host, &inabav1.Alert{Event: "turn.ended", ThreadId: "t2", Seq: 1})
	f.take()

	if _, err := s.MarkThreadSeen(as(ann), &inabav1.MarkThreadSeenRequest{HostId: host, ThreadId: "t1", Seq: 2}); err != nil {
		t.Fatal(err)
	}
	if got := waitWithdrawn(t, f, 0); len(got) != 0 {
		t.Fatalf("read before them: %v", got)
	}
	if _, err := s.MarkThreadSeen(as(ann), &inabav1.MarkThreadSeenRequest{HostId: host, ThreadId: "t1", Seq: 5}); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{ann.ID + ":t1/agent.notified", ann.ID + ":t1/input.needed"}}
	if got := waitWithdrawn(t, f, 1); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("read to 5: %v", got)
	}
	// Read again, nothing more goes.
	if _, err := s.MarkThreadSeen(as(ann), &inabav1.MarkThreadSeenRequest{HostId: host, ThreadId: "t1", Seq: 5}); err != nil {
		t.Fatal(err)
	}
	if got := waitWithdrawn(t, f, 0); len(got) != 0 {
		t.Fatalf("read again: %v", got)
	}
	l, err := (notifications{s: s}).ListWithdrawals(as(ann), &inabav1.ListWithdrawalsRequest{})
	if err != nil || len(l.Withdrawals) != 2 || l.Withdrawals[0].Tag != "t1/agent.notified" {
		t.Fatalf("ann's list: %v %v", l, err)
	}
	if l, _ := (notifications{s: s}).ListWithdrawals(as(bob), &inabav1.ListWithdrawalsRequest{}); len(l.Withdrawals) != 0 {
		t.Fatalf("bob's list: %v", l)
	}
	if _, err := (notifications{s: s}).ListWithdrawals(context.Background(), &inabav1.ListWithdrawalsRequest{}); err == nil {
		t.Fatal("signed out")
	}
}

// An answered question is taken back from everyone it was pushed to, and only the question; one asked
// after it is sent later than it was taken back.
func TestWithdrawAnswered(t *testing.T) {
	s, f, ann, bob, host := withdrawServer(t)
	s.fanOut(host, &inabav1.Alert{Event: "input.needed", ThreadId: "t1", Seq: 3})
	s.fanOut(host, &inabav1.Alert{Event: "turn.failed", ThreadId: "t1", Seq: 4, Error: "x"})
	s.withdrawAnswered("another host", "t1")
	s.withdrawAnswered(host, "t1")
	got := waitWithdrawn(t, f, 2)
	slices.SortFunc(got, slices.Compare)
	want := [][]string{{ann.ID + ":t1/input.needed"}, {bob.ID + ":t1/input.needed"}}
	slices.SortFunc(want, slices.Compare)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("answered: %v", got)
	}
	s.fanOut(host, &inabav1.Alert{Event: "input.needed", ThreadId: "t1", Seq: 6})
	l, _ := (notifications{s: s}).ListWithdrawals(as(ann), &inabav1.ListWithdrawalsRequest{})
	if at := f.ats[len(f.ats)-1]; len(l.Withdrawals) != 1 || l.Withdrawals[0].Before.AsTime().UnixMilli() >= at {
		t.Fatalf("asked again at %d, after %v", at, l)
	}
}

// Many threads read at once go in few pushes, each of at most withdrawTags, no sooner than withdrawEvery
// apart; all of them are listed.
func TestWithdrawFlood(t *testing.T) {
	s, f, ann, _, host := withdrawServer(t)
	withdrawDelay, withdrawEvery = 20*time.Millisecond, 300*time.Millisecond
	for i := range 20 {
		s.fanOut(host, &inabav1.Alert{Event: "turn.ended", ThreadId: fmt.Sprint("t", i), Seq: 1})
	}
	for i := range 20 {
		s.withdrawRead(ann.ID, host, fmt.Sprint("t", i), 1)
	}
	time.Sleep(100 * time.Millisecond)
	if got := f.withdrawn(); len(got) != 1 || len(got[0]) != withdrawTags {
		t.Fatalf("the first push: %v", got)
	}
	time.Sleep(50 * time.Millisecond)
	if got := f.withdrawn(); len(got) != 0 {
		t.Fatalf("sooner than withdrawEvery: %v", got)
	}
	if got := waitWithdrawn(t, f, 1); len(got) != 1 || len(got[0]) != 20-withdrawTags {
		t.Fatalf("the rest: %v", got)
	}
	if l, _ := (notifications{s: s}).ListWithdrawals(as(ann), &inabav1.ListWithdrawalsRequest{}); len(l.Withdrawals) != 20 {
		t.Fatalf("listed: %d", len(l.Withdrawals))
	}
}

// What is kept for an account is bounded, the oldest going first.
func TestWithdrawKept(t *testing.T) {
	m := map[string]map[string]int64{}
	now := time.Now().UnixMilli()
	put(m, "u", "old", now-withdrawTTL.Milliseconds()-1, before, now)
	for i := range withdrawKept + 1 {
		put(m, "u", fmt.Sprint(i), now+int64(i), before, now)
	}
	if _, ok := m["u"]["old"]; ok || len(m["u"]) != withdrawKept || m["u"]["0"] != 0 {
		t.Fatalf("kept %d", len(m["u"]))
	}
}
