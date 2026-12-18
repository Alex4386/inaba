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
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/store"
)

// maxActivityText is how long, in bytes, what the agent is doing may be in a Live Activity's push.
const maxActivityText = 120

// activityEvery is how often what the agent is doing alone is pushed to an activity, the latest at each: the
// relay takes a device's pushes a minute (pushrelay's perMinute) with its notifications', which a busy turn's
// tool calls would use up, and then its end would not come through.
var activityEvery = 10 * time.Second

// maxActivities is how many Live Activities one account's devices follow at once; past it the oldest goes.
const maxActivities = 10

// A push to an activity that fails (the relay's budget, a timeout) is tried again after retryFirst,
// twice as long each time up to retryMost, retryTimes in all: the turn's end may come no other way.
var retryFirst = 2 * time.Second

const (
	retryMost  = time.Minute
	retryTimes = 6
)

// startSkew is how far an app's clock may be behind the host's for a turn that ended before the app
// started its activity to be told from its own (StartLiveActivityRequest.since).
const startSkew = 5 * time.Second

// liveActivity is a Live Activity an app device follows a thread's turn with (StartLiveActivity): on
// an iPhone, by its handle; on an Android device in FCM mode, by the device's own registration; with
// no device, on the account's WatchNotifications calls.
// Kept in memory only: a server restart loses them. The apps give them again when woken after it
// (WakeApps), or when next opened or back in front, and the host is asked where each thread is (askPhase).
// shortcut: an app the person closed is not woken, and its activities stay as they were until it is
// opened; keep them in the store if that turns out to matter.
// shortcut: a device removed, or an account taken off the host, is noticed at the activity's next
// push, not when it happens; the account's cap bounds what waits until then.
type liveActivity struct {
	user, device, handle string
	// watch is the one with no device, which the account's WatchNotifications calls are told.
	watch bool
	// phase is the last one pushed to it, "" before any, agents the background agents' counts with it, and at
	// when the host said the phase began.
	phase  string
	agents agentCounts
	at     time.Time
	// plan is what the host will do by itself, as last pushed.
	plan plan
	// activity is what the agent was doing, and title the thread's, as last pushed with the phase,
	// and pushed when that was.
	activity, title string
	pushed          time.Time
	started         time.Time
	// since is when the app started it, by the app's clock; zero from an older app.
	since time.Time
	// retry is the state whose push failed, to try again by a timer of its own (retryActivity), high
	// if any it stands for was; tries how many times running it failed. activitiesMu is held for them.
	retry      *seenPhase
	retryHigh  bool
	retryTimer *time.Timer
	tries      int
	// pushMu keeps its pushes one at a time, in order; sent is the stamp of the last state that went,
	// and sentAt the second it went as, which APNs orders by.
	pushMu sync.Mutex
	sent   int64
	sentAt int64
}

// plan is what a thread.state tells the host will do by itself (rules.Planned…) and when; zero when nothing.
type plan struct {
	planned string
	until   time.Time
}

// agentCounts are a thread's background agents running and in all, as thread.state tells them.
type agentCounts struct{ running, total uint32 }

// activityKey is the thread an activity follows.
type activityKey struct{ host, thread string }

// seenPhase is a thread's last state, kept a while for an activity started after it: a short turn
// can end before the app has its activity's token to give. stamp orders the states the server made,
// in milliseconds: a device drops one older than what it shows.
type seenPhase struct {
	phase           string
	agents          agentCounts
	activity, title string
	at, seen        time.Time
	stamp           int64
	plan            plan
}

// ended says whether the state ends a thread's activities: a turn over with nothing planned after it. One the
// host will go on with by itself (a resume after a usage limit, a suggestion sent) counts down instead.
func (p seenPhase) ended() bool {
	return (p.phase == rules.PhaseDone || p.phase == rules.PhaseFailed) && p.plan.planned == ""
}

// take notes p as pushed to a.
func (a *liveActivity) take(p seenPhase) {
	a.phase, a.agents, a.at, a.activity, a.title, a.plan, a.pushed = p.phase, p.agents, p.at, p.activity, p.title, p.plan, time.Now()
}

// duePush is an activity due a state, and whether at high priority: a change of phase, which the
// person waits on, where counts, words and titles may come when the device likes.
type duePush struct {
	a    *liveActivity
	high bool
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
	a := &liveActivity{user: uid, watch: req.DeviceId == "", started: time.Now()}
	if req.Since != nil {
		a.since = req.Since.AsTime()
	}
	if !a.watch {
		if _, ok := n.s.senders["apns"].(push.ActivitySender); !ok {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "this server sends the apps no notifications: push.relay.enable is off")
		}
		d, err := n.s.store.Device(uid, req.DeviceId)
		if errors.Is(err, store.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, "no device "+req.DeviceId)
		} else if err != nil {
			return nil, internal("could not read the device", err)
		}
		switch {
		case d.Platform == "apns" && !relayHandle(req.Handle):
			return nil, connect.NewError(connect.CodeInvalidArgument, "the handle is not a push relay handle")
		case d.Platform != "apns" && d.Platform != "fcm":
			return nil, connect.NewError(connect.CodeInvalidArgument, "Live Activities are on the apps' devices")
		}
		// An FCM device's handle is read at each push, as registering again changes it.
		a.device = d.ID
		if d.Platform == "apns" {
			a.handle = req.Handle
		}
	}
	key := activityKey{req.HostId, req.ThreadId}
	// A phase the thread came to before the activity was given goes to it now, its end above all; the
	// working the app started it with only for when it began, which waits on the device's while.
	if seen, ok := n.s.followActivity(key, a); ok {
		n.s.pushActivities(req.HostId, key, seen, []duePush{{a, seen.phase != rules.PhaseWorking}})
	} else {
		// Not on the app's call: it may be suspended right after, and the host answers in its own time.
		n.s.askPhase(req.HostId, uid, key)
	}
	return &inabav1.StartLiveActivityResponse{}, nil
}

// askSlots is how many hosts are asked at once where a Live Activity's thread is: after a restart every app
// gives its activities again together (WakeApps).
const askSlots = 8

// askPhase asks the host where the thread is, for its activities given with no phase of the last minute to
// go by: those the apps give again after the server restarted, or one given long after its turn ended, would
// otherwise wait for the thread's next change, its end lost and no time shown. user is whose call it is. The
// host's answer goes to those still with no phase as an alert's would, unless an alert came meanwhile. One ask
// a thread at a time: an activity given while it is asked takes its answer. An older host says no phase, and
// they wait on its alerts as before.
func (s *Server) askPhase(hostID, user string, key activityKey) {
	s.activitiesMu.Lock()
	if s.asking[key] {
		s.activitiesMu.Unlock()
		return
	}
	if s.asking == nil {
		s.asking = map[activityKey]bool{}
	}
	s.asking[key] = true
	s.activitiesMu.Unlock()
	if !s.spawn(func() { s.ask(hostID, user, key) }) {
		s.activitiesMu.Lock()
		delete(s.asking, key)
		s.activitiesMu.Unlock()
	}
}

func (s *Server) ask(hostID, user string, key activityKey) {
	var th *inabav1.Thread
	asked := time.Now()
	defer func() {
		s.activitiesMu.Lock()
		delete(s.asking, key)
		seen, due := s.answered(key, th, asked)
		s.activitiesMu.Unlock()
		s.pushActivities(hostID, key, seen, due)
	}()
	select {
	case s.askSlots <- struct{}{}:
		defer func() { <-s.askSlots }()
	case <-s.life.Done():
		return
	}
	h, err := s.store.Host(hostID)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.life, pushTimeout)
	defer cancel()
	ctx, calls, done, err := s.callHost(ctx, h, user, nil, "", nil)
	if err != nil {
		// Not connected: its alert stream tells the threads of its activities when it comes back.
		return
	}
	defer done()
	if th, err = calls.threads.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: key.thread}); err != nil {
		slog.Info("could not ask the host where a Live Activity's thread is", "host", hostID, "thread", key.thread, "error", err)
	}
}

// answered moves the thread's activities with no phase yet to th, the host's answer asked for at asked, and
// says what to push to which; activitiesMu is held.
func (s *Server) answered(key activityKey, th *inabav1.Thread, asked time.Time) (seenPhase, []duePush) {
	if !slices.Contains(livePhases, th.GetPhase()) {
		return seenPhase{}, nil
	}
	// An alert since says it better.
	if old, ok := s.seenPhases[key]; ok && old.seen.After(asked) {
		return seenPhase{}, nil
	}
	var at time.Time
	if th.GetPhaseSince() != nil {
		at = th.GetPhaseSince().AsTime()
	}
	seen := seenPhase{th.GetPhase(), agentCounts{th.GetBackgroundAgents(), th.GetBackgroundAgentsTotal()},
		liveText(rules.Activity(th.GetPhase(), th.GetActivity(), th.GetWaitingFor())), liveText(th.GetTitle()), at, time.Now(), s.stamp(), plan{}}
	if seen.agents.running > seen.agents.total {
		seen.agents = agentCounts{}
	}
	// As the host's alerts tell it (WatchAlerts' tell).
	switch {
	case th.GetResumeAt() != nil:
		seen.plan = plan{rules.PlannedResume, th.GetResumeAt().AsTime()}
	case th.GetContinueAt() != nil:
		seen.plan, seen.activity = plan{rules.PlannedContinue, th.GetContinueAt().AsTime()}, liveText(th.GetContinueText())
	}
	s.seePhase(key, seen)
	ended := seen.ended()
	var due []duePush
	for _, a := range slices.Clone(s.activities[key]) {
		// An end from before the app started a is the turn before's, as followActivity has it.
		if a.phase != "" || ended && !a.since.IsZero() && seen.at.Before(a.since.Add(-startSkew)) {
			continue
		}
		a.take(seen)
		if ended {
			s.dropActivity(key, a)
		}
		due = append(due, duePush{a, seen.phase != rules.PhaseWorking})
	}
	return seen, due
}

// followActivity keeps a, in place of one the same device (or the account's calls) had on the thread, dropping the account's
// oldest past maxActivities. It returns the thread's phase of the last minute, which a has then taken:
// the app starts it working with no time, which a working seen gives it; a has not been kept if it ended.
// An end from before the app started a (by its since) is the turn before's, and not taken.
// shortcut: an older app gives no since, and its activity given before the host tells its new turn's
// working takes the turn before's end and ends at once.
func (s *Server) followActivity(key activityKey, a *liveActivity) (seenPhase, bool) {
	s.activitiesMu.Lock()
	defer s.activitiesMu.Unlock()
	if s.activities == nil {
		s.activities = map[activityKey][]*liveActivity{}
	}
	s.activities[key] = slices.DeleteFunc(s.activities[key], a.same)
	seen, ok := s.seenPhases[key]
	ended := seen.ended()
	before := ended && !a.since.IsZero() && seen.at.Before(a.since.Add(-startSkew))
	if ok && time.Since(seen.seen) < phaseMemory && !before {
		a.take(seen)
		if ended {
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

// same says whether b goes where a does: the same device, or the same account's calls.
func (a *liveActivity) same(b *liveActivity) bool {
	return b.user == a.user && b.device == a.device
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
	phase, activity, title := "", "", ""
	var agents agentCounts
	var pl plan
	switch {
	case al.Event == rules.EventThreadDeleted:
		// Nothing more is coming on it: its activities end as a finished turn's do.
		phase = rules.PhaseDone
	case al.Event == rules.EventThreadState:
		// A host is not trusted to say anything else.
		if slices.Contains(livePhases, al.Message) {
			phase = al.Message
		}
		if al.AgentsRunning <= al.AgentsTotal {
			agents = agentCounts{al.AgentsRunning, al.AgentsTotal}
		}
		// Kept short: they ride in a push, whose payload is small. An older host tells no title, and
		// the app keeps the one it started with.
		activity, title = liveText(al.Activity), liveText(al.ThreadTitle)
		if (al.Planned == rules.PlannedResume || al.Planned == rules.PlannedContinue) && al.Until != nil {
			pl = plan{al.Planned, al.Until.AsTime()}
		}
	case !phases:
		phase = legacyPhases[al.Event]
	}
	if phase == "" {
		return
	}
	// When the phase began is the host's to say (its Thread.phase_since), passed on as it is: zero when
	// it does not know, and the devices show no time.
	var at time.Time
	if al.At != nil {
		at = al.At.AsTime()
	}
	s.activitiesMu.Lock()
	seen := seenPhase{phase, agents, activity, title, at, time.Now(), s.stamp(), pl}
	s.seePhase(key, seen)
	var due []duePush
	later := false
	for _, a := range s.activities[key] {
		// A phase goes at once, at high priority but for the working the app started with; the rest
		// within one: the relay takes a device's pushes a minute (pushrelay's perMinute) with its
		// notifications', which a busy turn's tool calls and agents would use up, and then its end
		// would not come through.
		high := false
		switch {
		case a.phase != phase:
			high = a.phase != "" || phase != rules.PhaseWorking
		case a.plan != pl:
			// A countdown begun or called off, which the person waits on as on a phase.
			high = true
		case a.agents == agents && a.at.Equal(at) && a.activity == activity && a.title == title:
			continue
		case time.Since(a.pushed) < activityEvery:
			later = true
			continue
		}
		a.take(seen)
		due = append(due, duePush{a, high})
	}
	if later && s.activityLater[key] == nil {
		if s.activityLater == nil {
			s.activityLater = map[activityKey]*time.Timer{}
		}
		s.activityLater[key] = time.AfterFunc(activityEvery, func() { s.pushActivityLater(hostID, key) })
	}
	// An ended turn ends its activities: the server forgets them as it pushes the end.
	if seen.ended() {
		delete(s.activities, key)
	}
	s.activitiesMu.Unlock()
	s.pushActivities(hostID, key, seen, due)
}

// livePhases are the phases a host may tell a Live Activity.
var livePhases = []string{rules.PhaseWorking, rules.PhaseWaiting, rules.PhaseNeedsYou, rules.PhaseDone, rules.PhaseFailed}

// liveText is what the agent is doing, or a title, as an activity is pushed it: on one line, cut short.
func liveText(s string) string {
	return push.Cut(strings.Join(strings.Fields(s), " "), maxActivityText)
}

// stamp is a new state's: the time in milliseconds, past the last one's; activitiesMu is held.
func (s *Server) stamp() int64 {
	s.liveStamp = max(time.Now().UnixMilli(), s.liveStamp+1)
	return s.liveStamp
}

// pushActivityLater pushes the thread's counts, what the agent is doing and its title, as they are now, to its
// activities that were held back from them.
func (s *Server) pushActivityLater(hostID string, key activityKey) {
	s.activitiesMu.Lock()
	delete(s.activityLater, key)
	seen, ok := s.seenPhases[key]
	var due []duePush
	for _, a := range s.activities[key] {
		// One whose phase moved since went with it; one whose push failed takes the next.
		if ok && a.phase == seen.phase && (a.agents != seen.agents || !a.at.Equal(seen.at) || a.activity != seen.activity || a.title != seen.title) {
			a.agents, a.at, a.activity, a.title, a.pushed = seen.agents, seen.at, seen.activity, seen.title, time.Now()
			due = append(due, duePush{a, false})
		}
	}
	s.activitiesMu.Unlock()
	s.pushActivities(hostID, key, seen, due)
}

// liveThreads is the host's threads that Live Activities are held for, for its alert stream to tell on open.
func (s *Server) liveThreads(hostID string) []string {
	s.activitiesMu.Lock()
	defer s.activitiesMu.Unlock()
	var ids []string
	for key := range s.activities {
		if key.host == hostID {
			ids = append(ids, key.thread)
		}
	}
	return ids
}

// liveHostRenamed pushes the thread's state again to the host's activities, which show its name.
func (s *Server) liveHostRenamed(hostID string) {
	type job struct {
		key  activityKey
		seen seenPhase
		due  []duePush
	}
	var jobs []job
	s.activitiesMu.Lock()
	for key, list := range s.activities {
		seen, ok := s.seenPhases[key]
		if key.host != hostID || !ok {
			continue
		}
		seen.stamp = s.stamp()
		s.seenPhases[key] = seen
		j := job{key: key, seen: seen}
		for _, a := range list {
			// One whose push failed has its own state coming.
			if a.phase == seen.phase {
				j.due = append(j.due, duePush{a, false})
			}
		}
		jobs = append(jobs, j)
	}
	s.activitiesMu.Unlock()
	for _, j := range jobs {
		s.pushActivities(hostID, j.key, j.seen, j.due)
	}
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

// pushActivities pushes the thread's state (its phase, when it began, its background agents' counts, what
// the agent is doing and its title) to the activities due it, already moved to it, one push at a time
// to each and none older than what went to it. One the push fails for is tried again (retryLater).
func (s *Server) pushActivities(hostID string, key activityKey, st seenPhase, due []duePush) {
	phase, agents, at := st.phase, st.agents, st.at
	if len(due) == 0 {
		return
	}
	users, err := s.store.UsersOf(hostID)
	if err != nil {
		slog.Warn("could not tell who may follow the thread", "host", hostID, "error", err)
		return
	}
	hostName := ""
	if h, err := s.store.Host(hostID); err == nil {
		hostName = h.Name
	}
	// What the activity shows, sealed to the device: its phase, how many background agents run, left
	// out at none for an app that knows no counts, what the agent is doing, the thread's title and the
	// host's name, which the server already knows and the relay and Apple or Google do not learn, and
	// sent, the state's stamp, by which the app drops one older than what it shows. An FCM device is
	// also told which thread, as its pushes all come to the app's one registration, not to the activity.
	type turnState struct {
		Phase         string `json:"phase"`
		At            int64  `json:"at,omitempty"`
		AgentsRunning uint32 `json:"agentsRunning,omitempty"`
		AgentsTotal   uint32 `json:"agentsTotal,omitempty"`
		Activity      string `json:"activity,omitempty"`
		Title         string `json:"title,omitempty"`
		HostName      string `json:"hostName,omitempty"`
		Sent          int64  `json:"sent"`
		// What the host will do by itself (rules.Planned…), and when, in seconds since 1970: a countdown in place of the end.
		Planned string `json:"planned,omitempty"`
		Until   int64  `json:"until,omitempty"`
		Host    string `json:"host,omitempty"`
		Thread  string `json:"thread,omitempty"`
	}
	var atUnix int64
	var atStamp *timestamppb.Timestamp
	if !at.IsZero() {
		atUnix, atStamp = at.Unix(), timestamppb.New(at)
	}
	ts := turnState{phase, atUnix, agents.running, agents.total, st.activity, st.title, push.Cut(hostName, maxActivityText), st.stamp, st.plan.planned, 0, "", ""}
	if !st.plan.until.IsZero() {
		ts.Until = st.plan.until.Unix()
	}
	state, _ := json.Marshal(ts)
	ts.Host, ts.Thread = hostID, key.thread
	fcmState, _ := json.Marshal(ts)
	end := st.ended()
	event := "update"
	if end {
		event = "end"
	}
	var wg sync.WaitGroup
	for _, d := range due {
		a := d.a
		if a.watch {
			if slices.Contains(users, a.user) {
				s.tellWatchersLive(a.user, hostID, key.thread, &inabav1.LiveState{Phase: phase, At: atStamp, AgentsRunning: agents.running, AgentsTotal: agents.total, Activity: st.activity, Title: st.title})
			} else {
				s.forgetActivity(key, a)
			}
			continue
		}
		dev, err := s.store.Device(a.user, a.device)
		var sender push.ActivitySender
		handle, plain := a.handle, state
		if err == nil {
			sender, _ = s.senders[dev.Platform].(push.ActivitySender)
			if dev.Platform == "fcm" {
				handle, plain = dev.Endpoint, fcmState
			}
		}
		if sender == nil || err != nil || !slices.Contains(users, a.user) {
			// The device is gone, or its account no longer sees the host.
			s.forgetActivity(key, a)
			continue
		}
		s.pushSlots <- struct{}{}
		wg.Go(func() {
			defer func() { <-s.pushSlots }()
			a.pushMu.Lock()
			defer a.pushMu.Unlock()
			// A later state went first, as from a timer that ran alongside.
			if st.stamp <= a.sent {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), pushTimeout)
			defer cancel()
			// APNs orders by whole seconds, and takes a state of the same second as the one shown: a low
			// priority push it held back would land after a phase change in its second. Each goes a second on.
			at := max(st.stamp/1000, a.sentAt+1)
			err := sender.SendActivity(ctx, *dev, handle, event, plain, d.high, time.Unix(at, 0))
			if err == nil {
				a.sent, a.sentAt = st.stamp, at
				s.activitiesMu.Lock()
				a.tries = 0
				s.activitiesMu.Unlock()
				return
			}
			// Gone is the activity's handle, which the relay no longer takes: the activity ended on the device
			// (or, on FCM, the device is gone, which its next notification finds).
			if errors.Is(err, push.ErrGone) {
				s.forgetActivity(key, a)
				return
			}
			slog.Info("could not push to a Live Activity", "device", a.device, "error", err)
			s.retryLater(hostID, key, a, st, d.high)
		})
	}
	wg.Wait()
}

// retryLater has the push of st to a, which failed, tried again after a wait, unless a later state
// goes first; activitiesMu is not held.
func (s *Server) retryLater(hostID string, key activityKey, a *liveActivity, st seenPhase, high bool) {
	s.activitiesMu.Lock()
	defer s.activitiesMu.Unlock()
	// The thread's next state goes to it at once, even the same.
	if a.phase == st.phase {
		a.phase = ""
	}
	if a.retry != nil && a.retry.stamp > st.stamp {
		a.retryHigh = a.retryHigh || high
		return
	}
	a.retry, a.retryHigh = &st, a.retryHigh || high
	if a.retryTimer != nil {
		return
	}
	if a.tries >= retryTimes {
		slog.Warn("gave up pushing to a Live Activity", "device", a.device, "phase", st.phase)
		a.retry, a.retryHigh, a.tries = nil, false, 0
		return
	}
	wait := min(retryFirst<<a.tries, retryMost)
	a.tries++
	a.retryTimer = time.AfterFunc(wait, func() { s.retryActivity(hostID, key, a) })
}

// retryActivity pushes a the state whose push failed, or the thread's latest if a still follows it.
func (s *Server) retryActivity(hostID string, key activityKey, a *liveActivity) {
	s.activitiesMu.Lock()
	st, high := a.retry, a.retryHigh
	a.retry, a.retryHigh, a.retryTimer = nil, false, nil
	kept := slices.Contains(s.activities[key], a)
	replaced := slices.ContainsFunc(s.activities[key], a.same)
	if seen, ok := s.seenPhases[key]; kept && st != nil && ok && seen.stamp > st.stamp {
		high = high || seen.phase != st.phase
		st = &seen
	}
	if st != nil && kept {
		a.take(*st)
	}
	s.activitiesMu.Unlock()
	// One no longer followed went with its end, or was replaced by the device's next activity.
	if st == nil || !kept && (replaced || !st.ended()) {
		return
	}
	s.pushActivities(hostID, key, *st, []duePush{{a, high}})
}
