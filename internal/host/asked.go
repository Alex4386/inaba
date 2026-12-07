package host

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
)

// askedBy is what whoever sends a message may do, for AskerMay: a person's permissions as inaba-server
// said them, everything for the machine's own user (the control socket), and nothing for a module's
// message (an automation's, another thread's agent's), which comes with no call behind it.
func askedBy(ctx context.Context) func(string) bool {
	info, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return nil
	}
	if _, trusted := rpc.Caller(ctx); trusted {
		return func(string) bool { return true }
	}
	held := strings.Split(info.RequestHeader().Get(rpc.PermissionsHeader), ",")
	return func(p string) bool { return slices.Contains(held, p) }
}

// AskerMay is module.Threads'.
func (h *Host) AskerMay(threadID, permission string) bool {
	t, err := h.thread(threadID)
	if err != nil {
		return false
	}
	t.mu.Lock()
	may := t.asker
	t.mu.Unlock()
	return may != nil && may(permission)
}

// ReloadTools is module.Threads'. Agents running in the background end with the session, so a thread
// that has some waits for a turn that ends without.
func (h *Host) ReloadTools(threadID string) {
	t, err := h.thread(threadID)
	if err != nil {
		return
	}
	t.op.Lock()
	defer t.op.Unlock()
	t.mu.Lock()
	now := t.meta.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE && t.meta.BackgroundAgents == 0
	t.reload = !now
	t.mu.Unlock()
	if now {
		t.closeSession()
	}
}

// reloadAfterTurn ends the session ReloadTools asked to have started again, now the turn is over; the next
// turn opens it again. The caller holds t.op.
func (t *thread) reloadAfterTurn() {
	t.mu.Lock()
	reload := t.reload && t.meta.BackgroundAgents == 0
	if reload {
		t.reload = false
	}
	t.mu.Unlock()
	if reload {
		t.closeSession()
	}
}

// SetServer says which inaba-server the host is signed in to, for modules to make links back to it.
func (h *Host) SetServer(s module.Server) { h.server = s }

// Server is the inaba-server SetServer named.
func (h *Host) Server() module.Server { return h.server }
