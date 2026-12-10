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

// setControl hands the screen over; the caller holds s.mu.
func (sc *screen) setControl(c inabav1.DesktopControl, thread string) {
	if sc.state.Control == c && sc.state.AgentThreadId == thread {
		return
	}
	sc.update(func(st *inabav1.DesktopState) {
		st.Control, st.AgentThreadId = c, thread
		// What an agent held is let go when the desktop changes hands (letGo, act's release).
		if st.AgentPointer != nil {
			st.AgentPointer.Held = false
		}
	})
}

// agentActs is the agent of thread acting on the screen: it takes it, or waits while a
// person has it. It fails only when ctx ends first.
func (s *service) agentActs(ctx context.Context, sc *screen, thread string) error {
	for {
		s.mu.Lock()
		if sc.state.Control != inabav1.DesktopControl_DESKTOP_CONTROL_USER {
			sc.setControl(inabav1.DesktopControl_DESKTOP_CONTROL_AGENT, thread)
			s.mu.Unlock()
			s.letGo(sc)
			return nil
		}
		changed := sc.changed
		s.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// agentDone lets go of any desktop thread's agent has: its turn ended.
func (s *service) agentDone(thread string) {
	s.mu.Lock()
	screens := append(s.shared.all(), s.host)
	for _, sc := range screens {
		if sc.state.Control == inabav1.DesktopControl_DESKTOP_CONTROL_AGENT && sc.state.AgentThreadId == thread {
			sc.setControl(inabav1.DesktopControl_DESKTOP_CONTROL_UNSPECIFIED, "")
		}
	}
	s.mu.Unlock()
	for _, sc := range screens {
		s.letGo(sc)
	}
}

// personMay refuses what a person does to the screen unless people have it: a person
// takes control to use it, and once given back, it is the agents' to use, not anyone's.
func (s *service) personMay(sc *screen) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch sc.state.Control {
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
func (s *service) view(sc *screen, delta int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc.viewers += delta
	sc.used = time.Now()
	if sc.viewers > 0 || sc.state.Control != inabav1.DesktopControl_DESKTOP_CONTROL_USER {
		return
	}
	if sc.unwatched != nil {
		sc.unwatched.Stop()
	}
	sc.unwatched = time.AfterFunc(unwatchedGrace, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if sc.viewers <= 0 && sc.state.Control == inabav1.DesktopControl_DESKTOP_CONTROL_USER {
			sc.setControl(inabav1.DesktopControl_DESKTOP_CONTROL_UNSPECIFIED, "")
		}
	})
}

// watch counts one following the screen's state, which keeps a shared one from ending as unused.
func (s *service) watch(sc *screen, delta int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc.watchers += delta
	sc.used = time.Now()
}

func (s *service) SetDesktopControl(ctx context.Context, req *inabav1.SetDesktopControlRequest) (*inabav1.DesktopState, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	if req.Control == inabav1.DesktopControl_DESKTOP_CONTROL_AGENT {
		return nil, connect.NewError(connect.CodeInvalidArgument, "an agent takes the desktop by using it; take it, or give it back")
	}
	sc, err := s.screenFor(ctx, req.ThreadId)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	sc.setControl(req.Control, "")
	s.mu.Unlock()
	s.letGo(sc)
	// Taken with no one watching, it is given back like one whose watchers left.
	s.view(sc, 0)
	st, _ := s.snapshot(sc)
	return st, nil
}
