package host

import (
	"context"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// An agent asked to take up new tools mid-turn is started again once the turn ends, on the same conversation;
// one asked while idle, at its next turn.
func TestReloadToolsStartsTheAgentAgainAfterItsTurn(t *testing.T) {
	p := languageProvider{opened: make(chan [2]string, 4)}
	h := New(p)
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	<-p.opened
	idle := func() {
		t.Helper()
		for range 300 {
			if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the turn never ended")
	}
	reopened := func() string {
		select {
		case o := <-p.opened:
			return o[1]
		case <-time.After(time.Second):
			return "(not opened again)"
		}
	}
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hang"}); err != nil {
		t.Fatal(err)
	}
	h.ReloadTools(th.Id)
	if _, err := h.Interrupt(ctx, &inabav1.InterruptRequest{ThreadId: th.Id}); err != nil {
		t.Fatalf("the session was closed mid-turn: %v", err)
	}
	idle()
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	if got := reopened(); got != "native-1" {
		t.Fatalf("after the turn it opened resuming %q", got)
	}
	idle()
	h.ReloadTools(th.Id)
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	if got := reopened(); got != "native-1" {
		t.Fatalf("while idle it opened resuming %q", got)
	}
	idle()
	// Sent in-process, as a module sends, with no call behind it: no one asked.
	if h.AskerMay(th.Id, "host-settings") {
		t.Fatal("a module's message holds permissions")
	}
}

// A message queued behind a running turn keeps its sender's permissions for its own turn: it neither lends them
// to the turn already running, nor runs with that turn's.
func TestAQueuedMessageRunsWithItsOwnSendersPermissions(t *testing.T) {
	p := languageProvider{opened: make(chan [2]string, 4)}
	h := New(p)
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	<-p.opened
	// One who may not: a module's message, with no call behind it, runs and hangs.
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hang"}); err != nil {
		t.Fatal(err)
	}
	r, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"})
	if err != nil || r.QueuedId == "" {
		t.Fatalf("not queued: %v %v", r, err)
	}
	// Its sender may (askedBy needs a real call, which a test cannot make): what the turn running gets is not that.
	tt, _ := h.thread(th.Id)
	tt.mu.Lock()
	tt.askers[r.QueuedId] = func(string) bool { return true }
	tt.mu.Unlock()
	if h.AskerMay(th.Id, "host-settings") {
		t.Fatal("the running turn took the permissions of a message queued after it")
	}
	if _, err := h.Interrupt(ctx, &inabav1.InterruptRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	// Stopping holds the queue; going on runs the queued message.
	for range 300 {
		if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id}); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := h.ResumeQueue(ctx, &inabav1.ResumeQueueRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	for range 300 {
		if h.AskerMay(th.Id, "host-settings") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the queued message ran without its sender's permissions")
}
