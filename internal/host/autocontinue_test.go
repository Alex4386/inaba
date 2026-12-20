package host

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/testdir"
)

func TestAutoContinueSendsTheFirstSuggestionAfterItsWait(t *testing.T) {
	ctx := Trusted(context.Background())
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	get := func() *inabav1.Thread {
		got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
		return got
	}
	offer := func(next string) *inabav1.Thread {
		t.Helper()
		h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "suggest:" + next})
		waitIdleHost(t, h, th.Id)
		return get()
	}
	// Off, the default: nothing is planned.
	if got := offer("a"); got.ContinueAt != nil {
		t.Fatalf("planned with auto-continue off: %v", got.ContinueAt)
	}
	// On at the thread, the wait from the host's: the first suggestion, planned that far ahead.
	h.SetAutoContinue(ctx, &inabav1.SetAutoContinueRequest{Setting: &inabav1.AutoContinue{WaitMinutes: 3}})
	h.SetAutoContinue(ctx, &inabav1.SetAutoContinueRequest{ThreadId: th.Id, Setting: &inabav1.AutoContinue{On: true}})
	got := offer("next")
	if got.ContinueText != "next" || got.ContinueAt == nil {
		t.Fatalf("not planned: %v", got)
	}
	if wait := time.Until(got.ContinueAt.AsTime()); wait < 2*time.Minute || wait > 3*time.Minute {
		t.Fatalf("planned %v ahead, want 3 minutes", wait)
	}
	// Called off, and turned off where the thread is.
	if got, _ := h.CancelContinue(ctx, &inabav1.CancelContinueRequest{ThreadId: th.Id}); got.ContinueAt != nil {
		t.Fatalf("still planned after cancelling: %v", got.ContinueAt)
	}
	offer("again")
	h.SetAutoContinue(ctx, &inabav1.SetAutoContinueRequest{ThreadId: th.Id, Setting: &inabav1.AutoContinue{On: false}})
	if got := get(); got.ContinueAt != nil {
		t.Fatalf("still planned with it turned off: %v", got.ContinueAt)
	}
	// A failed turn plans nothing; sent now, the suggestion goes as a message.
	h.SetAutoContinue(ctx, &inabav1.SetAutoContinueRequest{ThreadId: th.Id, Setting: &inabav1.AutoContinue{On: true}})
	h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "fail"})
	waitIdleHost(t, h, th.Id)
	if got := get(); got.ContinueAt != nil {
		t.Fatalf("planned after a failed turn: %v", got.ContinueAt)
	}
	offer("go on")
	before := logLine(t, h, th.Id)
	if _, err := h.SendContinueNow(ctx, &inabav1.SendContinueNowRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	endsWith(t, h, th.Id, before+" user:go on ended:end_turn")
	if got := get(); got.ContinueAt != nil {
		t.Fatalf("still planned once sent: %v", got.ContinueAt)
	}
	if _, err := h.SendContinueNow(ctx, &inabav1.SendContinueNowRequest{ThreadId: th.Id}); err == nil {
		t.Fatal("sent with nothing planned")
	}
}

// A turn that ends with background agents still at work plans nothing: the agent takes their results up in a
// turn of its own, which plans from its own suggestions.
func TestAutoContinueWaitsOutBackgroundAgents(t *testing.T) {
	ctx := Trusted(context.Background())
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	h.SetAutoContinue(ctx, &inabav1.SetAutoContinueRequest{Setting: &inabav1.AutoContinue{On: true}})
	tr, _ := h.thread(th.Id)
	workflow := func(done bool) *inabav1.Event {
		return &inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "wf", Agents: []*inabav1.WorkflowAgent{{Id: "a", Done: done}}}}}
	}
	planned := func() bool {
		got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
		return got.ContinueAt != nil
	}
	tr.emit(workflow(false))
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_PromptSuggestions{PromptSuggestions: &inabav1.PromptSuggestions{Suggestions: []string{"next"}}}})
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{}}})
	if planned() {
		t.Fatal("planned with a background agent still at work")
	}
	tr.emit(workflow(true))
	if planned() {
		t.Fatal("planned as the background agent finished, ahead of the agent's own turn")
	}
}
