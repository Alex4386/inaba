package desktop

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
)

// How long a desktop someone took stays theirs with no one watching: a viewer that only
// reconnects keeps it.
var unwatchedGrace = 10 * time.Second

// setControl hands the desktop over; the caller holds s.mu.
func (s *service) setControl(c inabav1.DesktopControl, thread string) {
	if s.state.Control == c && s.state.AgentThreadId == thread {
		return
	}
	s.update(func(st *inabav1.DesktopState) { st.Control, st.AgentThreadId = c, thread })
}

// agentActs is the agent of thread acting on the desktop: it takes it, or waits while a
// person has it. It fails only when ctx ends first.
func (s *service) agentActs(ctx context.Context, thread string) error {
	for {
		s.mu.Lock()
		if s.state.Control != inabav1.DesktopControl_DESKTOP_CONTROL_USER {
			s.setControl(inabav1.DesktopControl_DESKTOP_CONTROL_AGENT, thread)
			s.mu.Unlock()
			return nil
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// agentDone lets go of the desktop for thread's agent, if it has it: its turn ended.
func (s *service) agentDone(thread string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Control == inabav1.DesktopControl_DESKTOP_CONTROL_AGENT && s.state.AgentThreadId == thread {
		s.setControl(inabav1.DesktopControl_DESKTOP_CONTROL_UNSPECIFIED, "")
	}
}

// personMay refuses what a person does to the desktop unless people have it: a person
// takes control to use it, and once given back, it is the agents' to use, not anyone's.
func (s *service) personMay() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.state.Control {
	case inabav1.DesktopControl_DESKTOP_CONTROL_USER:
		return nil
	case inabav1.DesktopControl_DESKTOP_CONTROL_AGENT:
		return connect.NewError(connect.CodeFailedPrecondition, "an agent is using the desktop; take control to use it")
	default:
		return connect.NewError(connect.CodeFailedPrecondition, "take control of the desktop to use it")
	}
}

// view counts a person watching; once the last has been gone a while, a desktop they had
// taken is given back, so an agent is not left waiting on no one.
func (s *service) view(delta int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.viewers += delta
	if s.viewers > 0 || s.state.Control != inabav1.DesktopControl_DESKTOP_CONTROL_USER {
		return
	}
	if s.unwatched != nil {
		s.unwatched.Stop()
	}
	s.unwatched = time.AfterFunc(unwatchedGrace, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.viewers <= 0 && s.state.Control == inabav1.DesktopControl_DESKTOP_CONTROL_USER {
			s.setControl(inabav1.DesktopControl_DESKTOP_CONTROL_UNSPECIFIED, "")
		}
	})
}

func (s *service) SetDesktopControl(ctx context.Context, req *inabav1.SetDesktopControlRequest) (*inabav1.DesktopState, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	if req.Control == inabav1.DesktopControl_DESKTOP_CONTROL_AGENT {
		return nil, connect.NewError(connect.CodeInvalidArgument, "an agent takes the desktop by using it; take it, or give it back")
	}
	s.mu.Lock()
	s.setControl(req.Control, "")
	s.mu.Unlock()
	// Taken with no one watching, it is given back like one whose watchers left.
	s.view(0)
	st, _ := s.snapshot()
	return st, nil
}
