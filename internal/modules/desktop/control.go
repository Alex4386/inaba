package desktop

import (
	"context"
	"errors"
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
	if err := s.agentMayUse(ctx, thread); err != nil {
		return err
	}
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

// desktopAllowedLabel marks a thread whose people let its agent use the desktop without asking again.
const desktopAllowedLabel = "desktop-allowed"

// What an agent is told when it may not use the desktop: its people said no, or no one answered in the call's time.
var (
	errDeclined   = errors.New("The user did not allow you to use the desktop. Do not use it unless they ask you to.")
	errUnanswered = errors.New("The user has not yet answered whether you may use the desktop; the question is in the chat. Call this tool again to keep waiting, or tell the user you are waiting.")
)

// askLimit is how long a question about the desktop stays in the chat unanswered.
var askLimit = 30 * time.Minute

// agentMayUse is whether the thread's agent may use the desktop in this turn: the host lets agents use it without
// asking (DesktopSettings.agent_auto_allow), the thread's people let it before (this turn, or in the thread), or they
// are asked in the chat. The question outlives the call, so one that ends first leaves it up for the next to wait on;
// each call waits up to callBudget.
func (s *service) agentMayUse(ctx context.Context, thread string) error {
	s.mu.Lock()
	if s.settings.AgentAutoAllow || s.allowed[thread] {
		s.mu.Unlock()
		return nil
	}
	if s.asking == nil {
		s.asking, s.allowed = map[string]chan struct{}{}, map[string]bool{}
	}
	done, ok := s.asking[thread]
	if !ok {
		done = make(chan struct{})
		s.asking[thread] = done
		go func() {
			ctx, cancel := context.WithTimeout(s.life, askLimit)
			defer cancel()
			ok, _ := s.ask(ctx, thread)
			s.mu.Lock()
			delete(s.asking, thread)
			if ok {
				s.allowed[thread] = true
			}
			s.mu.Unlock()
			close(done)
		}()
	}
	s.mu.Unlock()
	wait, cancel := context.WithTimeout(ctx, callBudget)
	defer cancel()
	select {
	case <-done:
	case <-wait.Done():
		return errUnanswered
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.allowed[thread] {
		return nil
	}
	// A later call asks again.
	return errDeclined
}

// ask asks the thread's people in its chat whether its agent may use the desktop, unless they let it in the thread.
func (s *service) ask(ctx context.Context, thread string) (bool, error) {
	if th, err := s.threads.GetThread(rpc.Trusted(context.Background()), &inabav1.GetThreadRequest{ThreadId: thread}); err == nil && th.Labels[desktopAllowedLabel] != "" {
		return true, nil
	}
	option, _, err := s.threads.Ask(ctx, thread, &inabav1.PermissionRequest{
		Title: "Let the agent use this machine's desktop?",
		Options: []*inabav1.PermissionRequest_Option{
			{Id: "allow_once", Name: "Allow", Kind: "allow_once"},
			{Id: "allow_always", Name: "Allow in this thread", Kind: "allow_always"},
			{Id: "reject_once", Name: "Deny", Kind: "reject_once"},
		},
	})
	if err != nil {
		return false, err
	}
	if option == "allow_always" {
		_ = s.threads.SetLabel(thread, desktopAllowedLabel, "1")
	}
	return option == "allow_once" || option == "allow_always", nil
}

// agentDone lets go of any desktop thread's agent has: its turn ended. The next turn asks again.
func (s *service) agentDone(thread string) {
	s.mu.Lock()
	delete(s.allowed, thread)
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
