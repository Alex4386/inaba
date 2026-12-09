package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/store"
)

// maxActivities is how many Live Activities one account's devices follow at once; past it the oldest goes.
const maxActivities = 10

// liveActivity is a Live Activity an app device follows a thread's turn with (StartLiveActivity).
// Kept in memory only: a server restart loses them, and the app gives them again.
// shortcut: a device removed, or an account taken off the host, is noticed at the activity's next
// push, not when it happens; the account's cap bounds what waits until then.
type liveActivity struct {
	user, device, handle string
	// phase is the last one pushed to it, "" before any, and agents the background agents' counts with it.
	phase   string
	agents  agentCounts
	started time.Time
}

// agentCounts are a thread's background agents running and in all, as thread.state tells them.
type agentCounts struct{ running, total uint32 }

// activityKey is the thread an activity follows.
type activityKey struct{ host, thread string }

// seenPhase is a thread's last phase, kept a while for an activity started after it: a short turn
// can end before the app has its activity's token to give.
type seenPhase struct {
	phase    string
	agents   agentCounts
	at, seen time.Time
}

// phaseMemory is how long a thread's last phase waits for an activity, and maxSeenPhases how many threads' wait.
const (
	phaseMemory   = time.Minute
	maxSeenPhases = 1024
)

// legacyPhases are the phases an older host's alerts tell, one that sends no thread.state: it says
// nothing of a turn going on after a question, nor of background tasks.
var legacyPhases = map[string]string{rules.EventTurnEnded: rules.PhaseDone, rules.EventTurnFailed: rules.PhaseFailed, rules.EventInputNeeded: rules.PhaseNeedsYou}

// relayHandle says whether s is shaped like a push relay's handle: base64url, bounded.
func relayHandle(s string) bool {
	return s != "" && len(s) <= 1024 && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") == ""
}

func (n notifications) StartLiveActivity(ctx context.Context, req *inabav1.StartLiveActivityRequest) (*inabav1.StartLiveActivityResponse, error) {
	uid, err := me(ctx)
	if err != nil {
		return nil, err
	}
	if _, ok := n.s.senders["apns"].(push.ActivitySender); !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "this server sends the apps no notifications: push.relay.enable is off")
	}
	// Everyone who can see a host sees its threads.
	if _, err := n.s.reachable(ctx, req.HostId); err != nil {
		return nil, err
	}
	// Only those the host's alerts go to: an administrator outside it would be dropped at the first push.
	users, err := n.s.store.UsersOf(req.HostId)
	if err != nil {
		return nil, internal("could not tell who may follow the thread", err)
	}
	if !slices.Contains(users, uid) {
		return nil, connect.NewError(connect.CodeNotFound, "no host "+req.HostId)
	}
	if req.ThreadId == "" || len(req.ThreadId) > maxTargetID {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a thread id is 1 to 64 characters")
	}
	if !relayHandle(req.Handle) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the handle is not a push relay handle")
	}
	d, err := n.s.store.Device(uid, req.DeviceId)
	if errors.Is(err, store.ErrNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, "no device "+req.DeviceId)
	} else if err != nil {
		return nil, internal("could not read the device", err)
	}
	if d.Platform != "apns" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "Live Activities are on iPhone and iPad")
	}
	key := activityKey{req.HostId, req.ThreadId}
	a := &liveActivity{user: uid, device: d.ID, handle: req.Handle, started: time.Now()}
	// A phase the thread came to before the activity was given goes to it now, its end above all.
	if seen, ok := n.s.followActivity(key, a); ok {
		n.s.pushActivities(req.HostId, key, seen.phase, seen.agents, seen.at, []*liveActivity{a})
	}
	return &inabav1.StartLiveActivityResponse{}, nil
}

// followActivity keeps a, in place of one the same device had on the thread, dropping the account's
// oldest past maxActivities. It returns the thread's phase of the last minute when that is past the
// working the app started the activity with, which a has then taken; a has not been kept if it ended.
// shortcut: an activity given before the host tells its new turn's working takes the turn before's
// end and ends at once; the app's token and relay round trip come first in practice, so tell the turn
// apart (a turn id in thread.state) if that is ever seen.
func (s *Server) followActivity(key activityKey, a *liveActivity) (seenPhase, bool) {
	s.activitiesMu.Lock()
	defer s.activitiesMu.Unlock()
	if s.activities == nil {
		s.activities = map[activityKey][]*liveActivity{}
	}
	s.activities[key] = slices.DeleteFunc(s.activities[key], func(b *liveActivity) bool { return b.device == a.device })
	seen, ok := s.seenPhases[key]
	if ok && time.Since(seen.seen) < phaseMemory && seen.phase != rules.PhaseWorking {
		a.phase, a.agents = seen.phase, seen.agents
		if seen.phase == rules.PhaseDone || seen.phase == rules.PhaseFailed {
			if len(s.activities[key]) == 0 {
				delete(s.activities, key)
			}
			return seen, true
		}
	} else {
		ok = false
	}
	for {
		var oldest *liveActivity
		var oldestKey activityKey
		count := 0
		for k, list := range s.activities {
			for _, b := range list {
				if b.user != a.user {
					continue
				}
				count++
				if oldest == nil || b.started.Before(oldest.started) {
					oldest, oldestKey = b, k
				}
			}
		}
		if count < maxActivities {
			break
		}
		s.dropActivity(oldestKey, oldest)
	}
	s.activities[key] = append(s.activities[key], a)
	return seen, ok
}

// dropActivity forgets a; activitiesMu is held.
func (s *Server) dropActivity(key activityKey, a *liveActivity) {
	list := slices.DeleteFunc(s.activities[key], func(b *liveActivity) bool { return b == a })
	if len(list) == 0 {
		delete(s.activities, key)
	} else {
		s.activities[key] = list
	}
}

func (s *Server) forgetActivity(key activityKey, a *liveActivity) {
	s.activitiesMu.Lock()
	defer s.activitiesMu.Unlock()
	s.dropActivity(key, a)
}

// liveAlert moves the Live Activities following an alert's thread to the phase it tells: thread.state
// from a host that sends it (phases), else what an older host's alerts tell. A deleted thread's end.
func (s *Server) liveAlert(hostID string, al *inabav1.Alert, phases bool) {
	key := activityKey{hostID, al.ThreadId}
	phase := ""
	var agents agentCounts
	switch {
	case al.Event == rules.EventThreadDeleted:
		// Nothing more is coming on it: its activities end as a finished turn's do.
		phase = rules.PhaseDone
	case al.Event == rules.EventThreadState:
		// A host is not trusted to say anything else.
		if slices.Contains([]string{rules.PhaseWorking, rules.PhaseWaiting, rules.PhaseNeedsYou, rules.PhaseDone, rules.PhaseFailed}, al.Message) {
			phase = al.Message
		}
		if al.AgentsRunning <= al.AgentsTotal {
			agents = agentCounts{al.AgentsRunning, al.AgentsTotal}
		}
	case !phases:
		phase = legacyPhases[al.Event]
	}
	if phase == "" {
		return
	}
	at := time.Now()
	if al.At != nil {
		at = al.At.AsTime()
	}
	s.activitiesMu.Lock()
	// Counts that change in a phase leave the timer counting from when the phase began.
	if seen, ok := s.seenPhases[key]; ok && seen.phase == phase && time.Since(seen.seen) < phaseMemory {
		at = seen.at
	}
	s.seePhase(key, seenPhase{phase, agents, at, time.Now()})
	var due []*liveActivity
	for _, a := range s.activities[key] {
		if a.phase != phase || a.agents != agents {
			a.phase, a.agents = phase, agents
			due = append(due, a)
		}
	}
	// An ended turn ends its activities: the server forgets them as it pushes the end.
	if phase == rules.PhaseDone || phase == rules.PhaseFailed {
		delete(s.activities, key)
	}
	s.activitiesMu.Unlock()
	s.pushActivities(hostID, key, phase, agents, at, due)
}

// seePhase keeps a thread's last phase for an activity given after it; activitiesMu is held.
func (s *Server) seePhase(key activityKey, p seenPhase) {
	if s.seenPhases == nil {
		s.seenPhases = map[activityKey]seenPhase{}
	}
	if _, ok := s.seenPhases[key]; !ok && len(s.seenPhases) >= maxSeenPhases {
		for k, old := range s.seenPhases {
			if time.Since(old.seen) >= phaseMemory {
				delete(s.seenPhases, k)
			}
		}
		// A host telling more threads than this a minute is not followed past them.
		if len(s.seenPhases) >= maxSeenPhases {
			return
		}
	}
	s.seenPhases[key] = p
}

// pushActivities pushes phase, which began at at, and the background agents' counts to the activities
// due them, already moved to them. One the push fails for is put back to take the thread's next state,
// as is an ended one.
func (s *Server) pushActivities(hostID string, key activityKey, phase string, agents agentCounts, at time.Time, due []*liveActivity) {
	if len(due) == 0 {
		return
	}
	users, err := s.store.UsersOf(hostID)
	if err != nil {
		slog.Warn("could not tell who may follow the thread", "host", hostID, "error", err)
		return
	}
	// What the activity shows, sealed to the device: nothing of the thread but its phase and how many
	// background agents run, left out at none for an app that knows no counts.
	state, _ := json.Marshal(struct {
		Phase         string `json:"phase"`
		At            int64  `json:"at"`
		AgentsRunning uint32 `json:"agentsRunning,omitempty"`
		AgentsTotal   uint32 `json:"agentsTotal,omitempty"`
	}{phase, at.Unix(), agents.running, agents.total})
	end := phase == rules.PhaseDone || phase == rules.PhaseFailed
	event := "update"
	if end {
		event = "end"
	}
	sender, _ := s.senders["apns"].(push.ActivitySender)
	var wg sync.WaitGroup
	for _, a := range due {
		d, err := s.store.Device(a.user, a.device)
		if sender == nil || err != nil || !slices.Contains(users, a.user) {
			// The device is gone, or its account no longer sees the host.
			s.forgetActivity(key, a)
			continue
		}
		s.pushSlots <- struct{}{}
		wg.Go(func() {
			defer func() { <-s.pushSlots }()
			ctx, cancel := context.WithTimeout(context.Background(), pushTimeout)
			defer cancel()
			err := sender.SendActivity(ctx, *d, a.handle, event, state, phase != rules.PhaseWorking && phase != rules.PhaseWaiting)
			if err == nil {
				return
			}
			// Gone is the activity's handle, which the relay no longer takes: the activity ended on the device.
			if errors.Is(err, push.ErrGone) {
				s.forgetActivity(key, a)
				return
			}
			slog.Info("could not push to a Live Activity", "device", a.device, "error", err)
			s.activitiesMu.Lock()
			defer s.activitiesMu.Unlock()
			if a.phase == phase {
				a.phase = ""
			}
			if end && !slices.ContainsFunc(s.activities[key], func(b *liveActivity) bool { return b.device == a.device }) {
				if s.activities == nil {
					s.activities = map[activityKey][]*liveActivity{}
				}
				s.activities[key] = append(s.activities[key], a)
			}
		})
	}
	wg.Wait()
}
