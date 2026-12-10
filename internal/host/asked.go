package host

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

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

// agentFrom is where a message came from when another thread's agent sent it, as inaba-server said in
// rpc.AgentFromHeader; nil for anyone else's. Direct connections and the local listener drop the header, and the
// relay sets it only on the server's own calls, so it is the server's word. A module in this process passes one
// on with module.WithAgentFrom.
func agentFrom(ctx context.Context) *inabav1.AgentFrom {
	if from := module.AgentFromOf(ctx); from != nil {
		return from
	}
	info, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return nil
	}
	raw := info.RequestHeader().Get(rpc.AgentFromHeader)
	if raw == "" {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	from := &inabav1.AgentFrom{}
	if err != nil || proto.Unmarshal(b, from) != nil {
		return nil
	}
	return from
}

// SentFrom is module.Threads'.
func (h *Host) SentFrom(threadID string) *inabav1.AgentFrom {
	t, err := h.thread(threadID)
	if err != nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.from
}

type askKey struct{ thread, request string }

// Ask is module.Threads'.
func (h *Host) Ask(ctx context.Context, threadID string, req *inabav1.PermissionRequest) (option, by string, err error) {
	t, err := h.thread(threadID)
	if err != nil {
		return "", "", err
	}
	req.RequestId = "inaba-" + randomID()
	k := askKey{threadID, req.RequestId}
	answered := make(chan [2]string, 1)
	h.asksMu.Lock()
	if h.asks == nil {
		h.asks = map[askKey]chan [2]string{}
	}
	h.asks[k] = answered
	h.asksMu.Unlock()
	t.emit(&inabav1.Event{Payload: &inabav1.Event_PermissionRequest{PermissionRequest: req}})
	var got [2]string
	select {
	case got = <-answered:
	case <-ctx.Done():
		h.asksMu.Lock()
		delete(h.asks, k)
		h.asksMu.Unlock()
		// Answered just as it ended: the answer stands.
		select {
		case got = <-answered:
		default:
		}
	}
	option, by = got[0], got[1]
	// Withdrawn unanswered, it is cancelled, so no one answers it later.
	t.emit(&inabav1.Event{Payload: &inabav1.Event_PermissionResolved{PermissionResolved: &inabav1.PermissionResolved{RequestId: req.RequestId, OptionId: option}}})
	if option == "" {
		return "", "", context.Cause(ctx)
	}
	return option, by, nil
}

// answer gives a question Ask has open its answer, by the account that gave it, and says whether there was one.
func (h *Host) answer(threadID, requestID, option, by string) bool {
	h.asksMu.Lock()
	defer h.asksMu.Unlock()
	answered, ok := h.asks[askKey{threadID, requestID}]
	if ok && option != "" {
		delete(h.asks, askKey{threadID, requestID})
		answered <- [2]string{option, by}
	}
	return ok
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
	now := t.meta.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE && !inBackground(t.meta)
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
	reload := t.reload && !inBackground(t.meta)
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
