package server

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/rules"
)

// Withdrawing notifications: one shown on a phone or in a browser is taken back when the question it was
// about is answered, anywhere, and a thread's go from a person's devices when they read it, anywhere.
// The server remembers what it pushed to whom, and pushes the devices a list of tags to remove
// (push.Message.Withdraw), which they apply by rules.Withdrawn. A device the push missed asks
// ListWithdrawals when it opens.
// shortcut: kept in memory only, so a restart forgets what was pushed before it, and those notifications stay until tapped or swiped; keep them in a table if that matters.

const (
	// withdrawKept is how many pushed notifications, and withdrawals, are kept for one account, and
	// withdrawTTL how long: a notification older than a day is left to its person.
	withdrawKept = 512
	withdrawTTL  = 24 * time.Hour
	// withdrawTags is the most tags one withdrawal push carries, newest first, so the sealed payload
	// stays well under the 4 KiB a push takes; the rest go in the next.
	withdrawTags = 16
)

// withdrawDelay is how long withdrawals gather before they are pushed, and withdrawEvery the least time
// between two pushes to an account, however many threads are read: at most six a minute to a device, of
// the relay's sixty. Variables, so tests need not wait.
var withdrawDelay, withdrawEvery = 2 * time.Second, 10 * time.Second

// pushedNote is a notification pushed to an account: where it came from, the seq of its event (0 from an
// older host, read by any mark), and when it was sent, in the server's milliseconds.
type pushedNote struct {
	host, thread string
	seq          uint64
	at           int64
}

// withdrawals is what the server pushed and took back, by account and then tag.
type withdrawals struct {
	mu sync.Mutex
	// clock is the last time handed out (now), so a withdrawal and a notification sent after it never share one.
	clock int64
	// pushed are the notifications pushed lately; withdrawn the withdrawals made, kept for
	// ListWithdrawals; pending those not pushed yet.
	pushed    map[string]map[string]pushedNote
	withdrawn map[string]map[string]int64
	pending   map[string]map[string]int64
	timers    map[string]*time.Timer
	last      map[string]time.Time
}

// now is the server's time in milliseconds, past the last it gave; mu is held.
func (w *withdrawals) now() int64 {
	w.clock = max(time.Now().UnixMilli(), w.clock+1)
	return w.clock
}

// put sets m[user][key], made as needed, dropping what is older than withdrawTTL and then the oldest
// past withdrawKept.
func put[T any](m map[string]map[string]T, user, key string, v T, at func(T) int64, now int64) {
	if m[user] == nil {
		m[user] = map[string]T{}
	}
	um := m[user]
	um[key] = v
	maps.DeleteFunc(um, func(_ string, v T) bool { return now-at(v) > withdrawTTL.Milliseconds() })
	for len(um) > withdrawKept {
		oldest := ""
		for k, v := range um {
			if oldest == "" || at(v) < at(um[oldest]) {
				oldest = k
			}
		}
		delete(um, oldest)
	}
}

func noteAt(n pushedNote) int64 { return n.at }
func before(b int64) int64      { return b }

// pushedTo records a notification fanOut pushes to an account, and gives the time it is sent at: stamped
// under the same lock, so a withdrawal either sees it, and spares it as unread, or was made before it.
func (s *Server) pushedTo(user, hostID string, al *inabav1.Alert, tag string) int64 {
	w := &s.withdraws
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pushed == nil {
		w.pushed = map[string]map[string]pushedNote{}
	}
	at := w.now()
	put(w.pushed, user, tag, pushedNote{hostID, al.ThreadId, al.Seq, at}, noteAt, at)
	return at
}

// withdrawAnswered takes back a thread's question from everyone it was pushed to, once the thread is no
// longer waiting on its person: someone answered it, or it was withdrawn. Only the question: a turn's
// end or failure is not answered by answering it.
func (s *Server) withdrawAnswered(hostID, threadID string) {
	tag := threadID + "/" + rules.EventInputNeeded
	w := &s.withdraws
	w.mu.Lock()
	defer w.mu.Unlock()
	for user, notes := range w.pushed {
		if n, ok := notes[tag]; ok && n.host == hostID {
			s.withdrawLocked(user, tag)
		}
	}
}

// withdrawRead takes back from an account's devices the thread's notifications it read past, of every
// kind; one about something after what it read stays.
func (s *Server) withdrawRead(user, hostID, threadID string, seq uint64) {
	w := &s.withdraws
	w.mu.Lock()
	defer w.mu.Unlock()
	for tag, n := range w.pushed[user] {
		if n.host == hostID && n.thread == threadID && n.seq <= seq {
			s.withdrawLocked(user, tag)
		}
	}
}

// withdrawLocked queues a tag's withdrawal for an account, pushed after withdrawDelay, and no sooner than
// withdrawEvery after the last; withdraws.mu is held.
func (s *Server) withdrawLocked(user, tag string) {
	w := &s.withdraws
	now := w.now()
	delete(w.pushed[user], tag)
	if w.withdrawn == nil {
		w.withdrawn, w.pending, w.timers, w.last = map[string]map[string]int64{}, map[string]map[string]int64{}, map[string]*time.Timer{}, map[string]time.Time{}
	}
	put(w.withdrawn, user, tag, now, before, now)
	put(w.pending, user, tag, now, before, now)
	if w.timers[user] == nil {
		w.timers[user] = time.AfterFunc(max(withdrawDelay, time.Until(w.last[user].Add(withdrawEvery))), func() { s.flushWithdrawals(user) })
	}
}

// flushWithdrawals pushes an account's pending withdrawals to its devices and open WatchNotifications
// calls, the newest withdrawTags of them; the rest wait withdrawEvery more.
func (s *Server) flushWithdrawals(user string) {
	w := &s.withdraws
	w.mu.Lock()
	tags := slices.SortedFunc(maps.Keys(w.pending[user]), func(a, b string) int {
		return cmp.Or(cmp.Compare(w.pending[user][b], w.pending[user][a]), cmp.Compare(a, b))
	})
	var list []rules.Withdrawal
	for _, tag := range tags[:min(len(tags), withdrawTags)] {
		list = append(list, rules.Withdrawal{Tag: tag, Before: w.pending[user][tag]})
		delete(w.pending[user], tag)
	}
	w.last[user] = time.Now()
	delete(w.timers, user)
	if len(w.pending[user]) > 0 {
		w.timers[user] = time.AfterFunc(withdrawEvery, func() { s.flushWithdrawals(user) })
	} else {
		delete(w.pending, user)
	}
	w.mu.Unlock()
	if len(list) == 0 {
		return
	}
	s.tellWatchersWithdraw(user, list)
	devices, err := s.store.Devices(user)
	if err != nil {
		return
	}
	msg := push.Message{Withdraw: list}
	var wg sync.WaitGroup
	for _, d := range devices {
		s.pushSlots <- struct{}{}
		wg.Go(func() {
			defer func() { <-s.pushSlots }()
			_ = s.send(d, msg)
		})
	}
	wg.Wait()
}

// withdrawnFor is an account's withdrawals of the last withdrawTTL, as the API gives them.
func (s *Server) withdrawnFor(user string) []*inabav1.Withdrawal {
	w := &s.withdraws
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now().UnixMilli()
	var out []*inabav1.Withdrawal
	for tag, b := range w.withdrawn[user] {
		if now-b <= withdrawTTL.Milliseconds() {
			out = append(out, withdrawalMessage(rules.Withdrawal{Tag: tag, Before: b}))
		}
	}
	slices.SortFunc(out, func(a, b *inabav1.Withdrawal) int { return cmp.Compare(a.Tag, b.Tag) })
	return out
}

func withdrawalMessage(w rules.Withdrawal) *inabav1.Withdrawal {
	return &inabav1.Withdrawal{Tag: w.Tag, Before: timestamppb.New(time.UnixMilli(w.Before))}
}

func (n notifications) ListWithdrawals(ctx context.Context, _ *inabav1.ListWithdrawalsRequest) (*inabav1.ListWithdrawalsResponse, error) {
	uid, err := me(ctx)
	if err != nil {
		return nil, err
	}
	return &inabav1.ListWithdrawalsResponse{Withdrawals: n.s.withdrawnFor(uid)}, nil
}
