package devices

import (
	"context"
	"slices"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
)

// Who has a device works as the desktop's and the browser's control do: the agent takes it by
// using it, a person takes it from the agent and gives it back, the agent lets go when its turn
// ends, and a device a person took is given back once no one has watched it for a while.

// How long a device someone took stays theirs with no one watching: a viewer that only
// reconnects keeps it.
var unwatchedGrace = 10 * time.Second

// holder is who has the device, nil for no one; the caller holds s.mu.
func (s *service) holder(device string) *inabav1.DeviceHolder {
	i := slices.IndexFunc(s.state.Holders, func(h *inabav1.DeviceHolder) bool { return h.DeviceId == device })
	if i < 0 {
		return nil
	}
	return s.state.Holders[i]
}

// setControl hands the device over; the caller holds s.mu.
func (s *service) setControl(device string, c inabav1.DeviceControl, thread string) {
	h := s.holder(device)
	if h.GetControl() == c && h.GetAgentThreadId() == thread {
		return
	}
	s.update(func(st *inabav1.DeviceState) {
		st.Holders = slices.DeleteFunc(st.Holders, func(h *inabav1.DeviceHolder) bool { return h.DeviceId == device })
		if c != inabav1.DeviceControl_DEVICE_CONTROL_UNSPECIFIED {
			st.Holders = append(st.Holders, &inabav1.DeviceHolder{DeviceId: device, Control: c, AgentThreadId: thread})
		}
	})
}

// agentActs is the agent of thread acting on the device: it takes it, or waits while a person
// has it. It fails only when ctx ends first.
func (s *service) agentActs(ctx context.Context, thread, device string) error {
	for {
		s.mu.Lock()
		if s.holder(device).GetControl() != inabav1.DeviceControl_DEVICE_CONTROL_USER {
			s.setControl(device, inabav1.DeviceControl_DEVICE_CONTROL_AGENT, thread)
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

// agentDone lets go of the devices thread's agent has: its turn ended, or it closed them.
func (s *service) agentDone(thread string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agentDoneLocked(thread, "")
}

// agentDoneLocked lets go of the device (any, when empty) thread's agent has; the caller holds s.mu.
func (s *service) agentDoneLocked(thread, device string) {
	for _, h := range slices.Clone(s.state.Holders) {
		if h.Control == inabav1.DeviceControl_DEVICE_CONTROL_AGENT && h.AgentThreadId == thread && (device == "" || h.DeviceId == device) {
			s.setControl(h.DeviceId, inabav1.DeviceControl_DEVICE_CONTROL_UNSPECIFIED, "")
		}
	}
}

// view counts a person watching the device; once the last has been gone a while, a device they
// had taken is given back, so an agent is not left waiting on no one.
func (s *service) view(device string, delta int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewers == nil {
		s.viewers, s.unwatched = map[string]int{}, map[string]*time.Timer{}
	}
	s.viewers[device] += delta
	if s.viewers[device] > 0 || s.holder(device).GetControl() != inabav1.DeviceControl_DEVICE_CONTROL_USER {
		return
	}
	// Counted from the last to leave, not the first: a viewer that came and went since starts it again.
	if t := s.unwatched[device]; t != nil {
		t.Stop()
	}
	s.unwatched[device] = time.AfterFunc(unwatchedGrace, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.viewers[device] <= 0 && s.holder(device).GetControl() == inabav1.DeviceControl_DEVICE_CONTROL_USER {
			s.setControl(device, inabav1.DeviceControl_DEVICE_CONTROL_UNSPECIFIED, "")
		}
	})
}

func (s *service) SetDeviceControl(ctx context.Context, req *inabav1.SetDeviceControlRequest) (*inabav1.DeviceState, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	if req.Control == inabav1.DeviceControl_DEVICE_CONTROL_AGENT {
		return nil, connect.NewError(connect.CodeInvalidArgument, "an agent takes a device by using it; take it, or give it back")
	}
	// The thread names whose driver seat the call is held to (seats.go), which an empty one would skip.
	if req.DeviceId == "" || req.ThreadId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "name the device and the thread")
	}
	s.mu.Lock()
	s.setControl(req.DeviceId, req.Control, "")
	s.mu.Unlock()
	// Taken with no one watching, it is given back like one whose watchers left.
	s.view(req.DeviceId, 0)
	st, _ := s.snapshot()
	return st, nil
}
