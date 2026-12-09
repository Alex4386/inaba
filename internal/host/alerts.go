package host

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strings"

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
	// until the stream ends, a few bytes each.
	var states map[string]sentState
	if slices.Contains(req.Events, rules.EventThreadState) {
		states = map[string]sentState{}
	}
	stop := h.Follow(func(e *inabav1.Event) bool {
		return e.GetTurnEnded() != nil || e.GetPermissionRequest() != nil || e.GetFormRequest() != nil || e.GetNotice().GetNotified() ||
			e.GetTurnStarted() != nil || e.GetPermissionResolved() != nil || (e.GetToolCall() != nil && (e.GetToolCall().Title != "" || e.GetToolCall().Background != nil || len(e.GetToolCall().Agents) > 0))
	}, func(te module.ThreadEvent) {
		if te.Copied {
			return
		}
		// The phase goes before the alert of the same event, so a server that hears phases knows it
		// does before it would read the alert as one. Its background agents' counts go with it.
		th := te.Thread
		// Counts that change in a phase keep its start, as a server that keeps none times from it.
		prev := states[th.GetId()]
		if st := (sentState{phaseOf(th), th.GetBackgroundAgents(), th.GetBackgroundAgentsTotal(), activityOf(th), prev.since}); states != nil && prev != st {
			if st.phase != prev.phase {
				st.since = cmp.Or(te.Event.GetTime(), timestamppb.Now())
			}
			states[th.GetId()] = st
			offer(&inabav1.Alert{Event: rules.EventThreadState, ThreadId: th.GetId(), Message: st.phase, AgentsRunning: st.running, AgentsTotal: st.total, Activity: st.activity, At: st.since})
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
	// Answer the call now that it listens, so the caller knows nothing after this is missed.
	if err := stream.SendHeaders(); err != nil {
		return err
	}
	for {
		select {
		case al := <-ch:
			if err := stream.Send(al); err != nil {
				return err
			}
		case <-ctx.Done():
			return nil
		}
	}
}

// sentState is what a thread.state alert tells of a thread.
type sentState struct {
	phase          string
	running, total uint32
	activity       string
	since          *timestamppb.Timestamp // when the phase began
}

// activityOf is what a thread.state tells the agent is doing: its activity while working, what it
// waits on first while waiting, as the threads list shows them.
func activityOf(th *inabav1.Thread) string {
	switch phaseOf(th) {
	case rules.PhaseWorking:
		return th.GetActivity()
	case rules.PhaseWaiting:
		if w := th.GetWaitingFor(); len(w) > 0 {
			return w[0]
		}
	}
	return ""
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
	al := &inabav1.Alert{ThreadId: th.GetId(), ProjectId: th.GetProjectId(), ThreadTitle: th.GetTitle(), Automation: th.GetLabels()[module.AutomationLabel] != "", At: timestamppb.Now()}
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
