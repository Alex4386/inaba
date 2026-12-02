package host

import (
	"context"
	"log/slog"
	"slices"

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
	stop := h.Follow(func(e *inabav1.Event) bool {
		return e.GetTurnEnded() != nil || e.GetPermissionRequest() != nil || e.GetFormRequest() != nil || e.GetNotice().GetNotified()
	}, func(te module.ThreadEvent) {
		if te.Copied {
			return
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
