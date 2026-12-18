package host

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

// alertBacklog is how many alerts may wait for a slow server before some are dropped.
const alertBacklog = 64

// alerts serves AlertService: what inaba-server pushes to people's devices.
type alerts struct {
	inabav1connect.UnimplementedAlertServiceHandler
	h *Host
}

// WatchAlerts streams finished and failed turns, questions and, to a server that asks for them,
// what agents tell their people, as they happen, and deleted threads so the server can forget
// their snoozes. Forked copies of events are left out.
func (a alerts) WatchAlerts(ctx context.Context, req *inabav1.WatchAlertsRequest, stream inabav1connect.AlertServiceWatchAlertsServerStream) error {
	h := a.h
	ch := make(chan *inabav1.Alert, alertBacklog)
	offer := func(al *inabav1.Alert) {
		select {
		case ch <- al:
		default:
			slog.Warn("the server fell behind on alerts; dropped one", "thread", al.ThreadId, "event", al.Event)
		}
	}
	// The last state sent of each thread, to a server that asks for phases; a deleted thread's stays
	// until the stream ends, a few bytes each. A state is never dropped, as an end lost would leave a
	// Live Activity working for hours: past the backlog it waits in pending, the latest of each thread,
	// sent once the backlog is (so after the older ones in it).
	var (
		mu      sync.Mutex
		states  map[string]sentState
		pending = map[string]*inabav1.Alert{}
		wake    = make(chan struct{}, 1)
	)
	if slices.Contains(req.Events, rules.EventThreadState) {
		states = map[string]sentState{}
	}
	// tell sends th's state if it changed, its phase and when that began as the host keeps them; mu is held.
	tell := func(th *inabav1.Thread) {
		var since time.Time
		if s := th.GetPhaseSince(); s != nil {
			since = s.AsTime()
		}
		st := sentState{th.GetPhase(), th.GetBackgroundAgents(), th.GetBackgroundAgentsTotal(), rules.Activity(th.GetPhase(), th.GetActivity(), th.GetWaitingFor()), th.GetTitle(), since, "", time.Time{}}
		// What the host will do by itself, the resume first, as a planned send waits on none.
		switch {
		case th.GetResumeAt() != nil:
			st.planned, st.until = rules.PlannedResume, th.GetResumeAt().AsTime()
		case th.GetContinueAt() != nil:
			st.planned, st.until, st.activity = rules.PlannedContinue, th.GetContinueAt().AsTime(), th.GetContinueText()
		}
		if states[th.GetId()] == st {
			return
		}
		states[th.GetId()] = st
		al := &inabav1.Alert{Event: rules.EventThreadState, ThreadId: th.GetId(), Message: st.phase, AgentsRunning: st.running, AgentsTotal: st.total,
			Activity: st.activity, ThreadTitle: st.title, Planned: st.planned}
		if !st.until.IsZero() {
			al.Until = timestamppb.New(st.until)
		}
		if !since.IsZero() {
			al.At = th.GetPhaseSince()
		}
		if _, waits := pending[th.GetId()]; waits {
			pending[th.GetId()] = al
			return
		}
		select {
		case ch <- al:
		default:
			pending[th.GetId()] = al
			select {
			case wake <- struct{}{}:
			default:
			}
		}
	}
	stop := h.Follow(func(e *inabav1.Event) bool {
		return e.GetTurnEnded() != nil || e.GetPermissionRequest() != nil || e.GetFormRequest() != nil || e.GetNotice().GetNotified() ||
			e.GetTurnStarted() != nil || e.GetPermissionResolved() != nil || e.GetThreadTitle() != nil || e.GetRewound() != nil ||
			// A send planned or called off, a resume called off.
			e.GetPromptSuggestions() != nil || e.GetQueueChanged() != nil ||
			(e.GetToolCall() != nil && (e.GetToolCall().Title != "" || e.GetToolCall().Background != nil || len(e.GetToolCall().Agents) > 0))
	}, func(te module.ThreadEvent) {
		if te.Copied {
			return
		}
		// The phase goes before the alert of the same event, so a server that hears phases knows it
		// does before it would read the alert as one. Its background agents' counts go with it.
		if states != nil {
			mu.Lock()
			tell(te.Thread)
			mu.Unlock()
		}
		// An older server would word an event it does not know as "Finished".
		if al := h.alertFor(te); al != nil && (al.Event != rules.EventAgentNotified || slices.Contains(req.Events, al.Event)) {
			offer(al)
		}
	})
	defer stop()
	stopDeleted := h.OnDelete(func(threadID string) {
		offer(&inabav1.Alert{Event: rules.EventThreadDeleted, ThreadId: threadID, At: timestamppb.Now()})
	})
	defer stopDeleted()
	// A server that hears phases is told first where each thread is that it may follow: the stream it
	// had broke (the host restarted, or the tunnel dropped), and a turn may have ended meanwhile. Only
	// threads at work, changed lately, or that the server names as holding activities, which bounds the lot.
	if states != nil {
		h.mu.Lock()
		threads := make([]*thread, 0, len(h.threads))
		for _, t := range h.threads {
			threads = append(threads, t)
		}
		h.mu.Unlock()
		mu.Lock()
		for _, t := range threads {
			th := t.snapshot()
			if _, told := states[th.GetId()]; told {
				continue
			}
			if p := th.GetPhase(); (p == rules.PhaseDone || p == rules.PhaseFailed) && time.Since(th.GetUpdatedAt().AsTime()) > recentlyChanged &&
				!slices.Contains(req.Threads, th.GetId()) {
				continue
			}
			tell(th)
		}
		mu.Unlock()
	}
	// Answer the call now that it listens, so the caller knows nothing after this is missed.
	if err := stream.SendHeaders(); err != nil {
		return err
	}
	for {
		mu.Lock()
		var waiting []*inabav1.Alert
		if len(ch) == 0 && len(pending) > 0 {
			for _, al := range pending {
				waiting = append(waiting, al)
			}
			clear(pending)
		}
		mu.Unlock()
		for _, al := range waiting {
			if err := stream.Send(al); err != nil {
				return err
			}
		}
		select {
		case al := <-ch:
			if err := stream.Send(al); err != nil {
				return err
			}
		case <-wake:
		case <-ctx.Done():
			return nil
		}
	}
}

// recentlyChanged is how lately a thread whose turn is over changed for a new alert stream to be told its state.
const recentlyChanged = 15 * time.Minute

// sentState is what a thread.state alert tells of a thread.
type sentState struct {
	phase          string
	running, total uint32
	activity       string
	title          string
	since          time.Time // when the phase began, zero when not known
	planned        string    // rules.Planned…, "" when nothing is
	until          time.Time // when what is planned happens
}

// setPhase notes the thread's phase and when it began, which every client times from, once here: a turn from
// its start, background work from when the oldest of it still running started, a question from when it was
// asked, a turn's end from when it ended. A phase kept keeps its start, so neither a reconnect nor a read
// resets a timer. e moved the thread; t.mu is held.
func (t *thread) setPhase(e *inabav1.Event) {
	p, since := phaseOf(t.meta), t.meta.PhaseSince
	switch {
	case p == rules.PhaseWorking:
		since = t.turnAt
	case p == rules.PhaseWaiting && len(t.meta.BackgroundTasks) > 0:
		// Oldest first, as backgroundTasks sorts them.
		since = t.meta.BackgroundTasks[0].StartedAt
	case p != t.meta.Phase:
		since = e.Time
	}
	t.meta.Phase, t.meta.PhaseSince = p, since
}

// phaseSince is when the thread came to its phase, as near as its log tells: its last event that moves one.
// For a thread saved before the host kept its phase. t.mu is held.
func (t *thread) phaseSince() *timestamppb.Timestamp {
	for i := len(t.events) - 1; i >= 0; i-- {
		switch t.events[i].Payload.(type) {
		case *inabav1.Event_TurnStarted, *inabav1.Event_TurnEnded, *inabav1.Event_PermissionRequest, *inabav1.Event_FormRequest, *inabav1.Event_PermissionResolved:
			return t.events[i].Time
		}
	}
	return nil
}

// phaseOf is a thread's phase (rules.Phase…), as its people's clients show it: a background task
// it waits on keeps it at work after its turn, never done.
func phaseOf(th *inabav1.Thread) string {
	switch {
	case th.GetStatus() == inabav1.ThreadStatus_THREAD_STATUS_WAITING:
		return rules.PhaseNeedsYou
	case th.GetStatus() == inabav1.ThreadStatus_THREAD_STATUS_RUNNING:
		return rules.PhaseWorking
	case inBackground(th):
		return rules.PhaseWaiting
	case th.GetLastTurnFailed():
		return rules.PhaseFailed
	}
	return rules.PhaseDone
}

// EndPeers closes the direct connections of sign-ins the server says are gone: they skip the
// server, which can end only the calls that pass it.
func (a alerts) EndPeers(_ context.Context, req *inabav1.EndPeersRequest) (*inabav1.EndPeersResponse, error) {
	a.h.served.mu.Lock()
	p := a.h.served.peers
	a.h.served.mu.Unlock()
	if p != nil {
		p.end(req.UserId, req.TokenIds)
	}
	return &inabav1.EndPeersResponse{}, nil
}

// alertFor is the alert a thread event makes, nil for one that makes none.
func (h *Host) alertFor(te module.ThreadEvent) *inabav1.Alert {
	th := te.Thread
	al := &inabav1.Alert{ThreadId: th.GetId(), ProjectId: th.GetProjectId(), ThreadTitle: th.GetTitle(), Automation: th.GetLabels()[module.AutomationLabel] != "", At: timestamppb.Now(), Seq: te.Event.GetSeq()}
	switch {
	case te.Event.GetTurnEnded() != nil:
		ended := te.Event.GetTurnEnded()
		al.Event, al.Error = rules.EventTurnEnded, ended.Error
		switch {
		case al.Error != "":
			al.Event = rules.EventTurnFailed
		case ended.StopReason == provider.StopCancelled:
			// Someone stopped it on purpose; telling everyone it finished is only noise.
			return nil
		case ended.StopReason == hostRestarted:
			// Cut short by a restart and going on by itself; it has not finished.
			return nil
		default:
			if t, err := h.thread(th.GetId()); err == nil {
				al.Message = t.lastWords(te.Event.GetSeq())
			}
		}
	case te.Event.GetPermissionRequest() != nil:
		al.Event, al.Message = rules.EventInputNeeded, te.Event.GetPermissionRequest().Title
	case te.Event.GetFormRequest() != nil:
		al.Event, al.Message = rules.EventInputNeeded, te.Event.GetFormRequest().Message
	case te.Event.GetNotice().GetNotified():
		n := te.Event.GetNotice()
		al.Event, al.Title, al.Message = rules.EventAgentNotified, n.Title, n.Description
	default:
		return nil
	}
	if h.projects != nil && al.ProjectId != "" {
		if p, err := h.projects.Get(al.ProjectId); err == nil {
			al.ProjectName = p.Name
		}
	}
	return al
}

// maxLastWords is the most of an agent's last words an alert carries: a notification shows a line or two.
const maxLastWords = 500

// lastWords is what the agent said last in the turn that ended at seq, after its last tool call or
// question, on one line and cut short; "" when it said nothing after them.
func (t *thread) lastWords(seq uint64) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var parts []string
back:
	for i := t.index(seq) - 1; i >= 0; i-- {
		switch p := t.events[i].Payload.(type) {
		case *inabav1.Event_TextDelta:
			if p.TextDelta.Kind != inabav1.TextDelta_KIND_THOUGHT {
				parts = append(parts, p.TextDelta.Text)
			}
		case *inabav1.Event_ToolCall, *inabav1.Event_UserMessage, *inabav1.Event_PermissionRequest, *inabav1.Event_FormRequest:
			break back
		}
	}
	slices.Reverse(parts)
	words := strings.Join(strings.Fields(strings.Join(parts, "")), " ")
	if r := []rune(words); len(r) > maxLastWords {
		words = string(r[:maxLastWords-1]) + "…"
	}
	return words
}
