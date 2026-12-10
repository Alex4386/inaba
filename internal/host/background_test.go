package host

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/internal/threadlog"
	"github.com/Alex4386/inaba/pkg/provider"
)

// plainProvider's agent has no way to stop one background task alone, as Codex.
type plainProvider struct{ fakeProvider }

func (plainProvider) ID() string { return "plain" }
func (p plainProvider) Open(ctx context.Context, cfg provider.Config, emit provider.Emit) (provider.Session, error) {
	s, err := p.fakeProvider.Open(ctx, cfg, emit)
	return struct{ provider.Session }{s}, err
}

// settle waits until the thread's turn is over and nothing more starts by itself.
func settle(t *testing.T, h *Host, id string) *inabav1.Thread {
	t.Helper()
	for range 300 {
		th, _ := h.GetThread(Trusted(context.Background()), &inabav1.GetThreadRequest{ThreadId: id})
		if th.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE && (len(th.Queue) == 0 || th.QueuePaused) {
			return th
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("thread did not settle")
	return nil
}

// startTasks runs a turn, so the agent is up, and has it start a command, a subagent and a workflow of two
// agents, one of them done, in the background.
func startTasks(t *testing.T, h *Host, providerID string) (*inabav1.Thread, *thread) {
	t.Helper()
	ctx := Trusted(context.Background())
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: providerID, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	settle(t, h, th.Id)
	tr, _ := h.thread(th.Id)
	call := func(id, kind string) {
		tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Kind: kind, Title: id + " title"}}})
	}
	bg := func(id, what string) {
		tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Background: &what}}})
	}
	call("cmd", "execute")
	bg("cmd", "Watch the build")
	call("sub", "think")
	bg("sub", "Review the diff")
	call("wf", "other")
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "wf", Agents: []*inabav1.WorkflowAgent{
		{Id: "a1", Label: "Find bugs", Activity: "Bash: go test", StartedAt: timestamppb.Now()}, {Id: "a2", Label: "Done one", Done: true},
	}}}})
	return th, tr
}

func tasksLine(th *inabav1.Thread) string {
	var out []string
	for _, b := range th.BackgroundTasks {
		out = append(out, fmt.Sprintf("%s/%s:%s:%s:%s:%v", b.ToolCallId, b.AgentId, b.Kind, b.What, b.Stop, b.EndsWithTurn))
	}
	return strings.Join(out, " ")
}

// Each piece of background work is listed alone, oldest first, with where its call began and how it stops,
// and leaves the list when it ends.
func TestBackgroundTasksAreListedOneByOne(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	th, tr := startTasks(t, h, "fake")
	got, _ := h.GetThread(Trusted(context.Background()), &inabav1.GetThreadRequest{ThreadId: th.Id})
	want := "cmd/:KIND_COMMAND:Watch the build:STOP_ALONE:false sub/:KIND_SUBAGENT:Review the diff:STOP_ALONE:false wf/a1:KIND_WORKFLOW_AGENT:Find bugs:STOP_WORKFLOW:true"
	if l := tasksLine(got); l != want {
		t.Fatalf("tasks:\n %s\nwant\n %s", l, want)
	}
	// Each points at the event its call began with, not the later one that said it went to the background.
	tr.mu.Lock()
	for _, b := range got.BackgroundTasks {
		var first uint64
		for _, e := range tr.events {
			if e.GetToolCall().GetId() == b.ToolCallId {
				first = e.Seq
				break
			}
		}
		if b.CallSeq != first || first == 0 {
			t.Errorf("%s: call_seq %d, want %d", b.ToolCallId, b.CallSeq, first)
		}
	}
	tr.mu.Unlock()
	if got.BackgroundTasks[2].Activity != "Bash: go test" {
		t.Errorf("a workflow agent's activity is %q", got.BackgroundTasks[2].Activity)
	}
	none := ""
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "cmd", Background: &none}}})
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "wf", Agents: []*inabav1.WorkflowAgent{{Id: "a1", Stopped: true}, {Id: "a2", Done: true}}}}})
	got, _ = h.GetThread(Trusted(context.Background()), &inabav1.GetThreadRequest{ThreadId: th.Id})
	if l := tasksLine(got); l != "sub/:KIND_SUBAGENT:Review the diff:STOP_ALONE:false" {
		t.Fatalf("after two ended: %s", l)
	}
}

// An agent that cannot stop one task alone has its tasks marked so, and StopBackground refuses them; one that is
// not running is not found.
func TestStopBackgroundRefuses(t *testing.T) {
	h := New(fakeProvider{}, plainProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, _ := startTasks(t, h, "plain")
	got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
	for _, b := range got.BackgroundTasks {
		if b.Stop != inabav1.BackgroundTask_STOP_ALL_ONLY {
			t.Errorf("%s: stop %s, want STOP_ALL_ONLY", b.ToolCallId, b.Stop)
		}
	}
	if _, err := h.StopBackground(ctx, &inabav1.StopBackgroundRequest{ThreadId: th.Id, ToolCallId: "cmd"}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("stopping alone with an agent that cannot: %v", err)
	}
	if _, err := h.StopBackground(ctx, &inabav1.StopBackgroundRequest{ThreadId: th.Id, ToolCallId: "nope"}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("stopping a task that is not running: %v", err)
	}
}

// StopBackground asks the agent with inaba's own message, which the log shows as such: at once while idle, and
// ahead of a paused queue, which stays paused, while a turn runs.
func TestStopBackgroundAsksTheAgent(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, _ := startTasks(t, h, "fake")
	if _, err := h.StopBackground(ctx, &inabav1.StopBackgroundRequest{ThreadId: th.Id, ToolCallId: "sub"}); err != nil {
		t.Fatal(err)
	}
	settle(t, h, th.Id)
	// Behind a paused queue it goes first, a workflow named by its call, as it stops whole.
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hang"}); err != nil {
		t.Fatal(err)
	}
	h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "later"})
	if _, err := h.Interrupt(ctx, &inabav1.InterruptRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	settle(t, h, th.Id)
	if _, err := h.StopBackground(ctx, &inabav1.StopBackgroundRequest{ThreadId: th.Id, ToolCallId: "wf"}); err != nil {
		t.Fatal(err)
	}
	after := settle(t, h, th.Id)
	if !after.QueuePaused || len(after.Queue) != 1 {
		t.Fatalf("the stop took the paused queue with it: paused=%v queue=%d", after.QueuePaused, len(after.Queue))
	}
	if got := logLine(t, h, th.Id); !strings.HasSuffix(got, "user:stop sub: Review the diff ended:end_turn user:hang ended:cancelled user:stop wf: wf title ended:end_turn") {
		t.Fatalf("transcript = %s", got)
	}
	tr, _ := h.thread(th.Id)
	tr.mu.Lock()
	log := threadlog.New()
	log.Apply(tr.events)
	tr.mu.Unlock()
	var notes []string
	for _, it := range log.Items() {
		if n := it.GetNote(); n.GetKind() == inabav1.ThreadLogItem_Note_KIND_STOP_ASKED {
			notes = append(notes, n.To)
		}
	}
	if strings.Join(notes, "|") != "Review the diff|wf title" {
		t.Fatalf("the log says it asked to stop %q", notes)
	}
}

// Stopping with the background work ends the agent's process, as force does, which ends each task in the log.
func TestInterruptWithBackgroundClosesTheSession(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, tr := startTasks(t, h, "fake")
	// Without background, an idle thread has no turn to stop: its session stays.
	if _, err := h.Interrupt(ctx, &inabav1.InterruptRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	if sess, _ := tr.structured(); sess == nil {
		t.Fatal("stopping only the turn, with none running, closed the session")
	}
	if _, err := h.Interrupt(ctx, &inabav1.InterruptRequest{ThreadId: th.Id, Background: true}); err != nil {
		t.Fatal(err)
	}
	if sess, _ := tr.structured(); sess != nil {
		t.Fatal("stopping the background work left the session open")
	}
}

// A restart ended the agent's background work, so none is listed after it, nor a stop asked of one left to run.
func TestBackgroundTasksClearOnRestart(t *testing.T) {
	path := filepath.Join(testdir.New(t), "inaba.db")
	h := New(fakeProvider{})
	if err := h.OpenData(path); err != nil {
		t.Fatal(err)
	}
	th, tr := startTasks(t, h, "fake")
	tr.mu.Lock()
	tr.meta.Queue = append(tr.meta.Queue, &inabav1.QueuedMessage{Id: "s", Text: "stop it", StopTask: "it"}, &inabav1.QueuedMessage{Id: "k", Text: "keep"})
	tr.save.meta(tr.meta)
	tr.mu.Unlock()
	h.Close()
	h = New(fakeProvider{})
	t.Cleanup(h.Close)
	if err := h.OpenData(path); err != nil {
		t.Fatal(err)
	}
	got, _ := h.GetThread(Trusted(context.Background()), &inabav1.GetThreadRequest{ThreadId: th.Id})
	if len(got.BackgroundTasks) != 0 || len(got.WaitingFor) != 0 {
		t.Fatalf("after a restart: tasks %s, waiting for %q", tasksLine(got), got.WaitingFor)
	}
	for _, q := range got.Queue {
		if q.StopTask != "" {
			t.Fatal("a stop asked before the restart is still queued")
		}
	}
	if len(got.Queue) == 0 {
		t.Fatal("the person's own queued message went with it")
	}
}

// A stop asked twice is asked once, shown as asked meanwhile; one left queued when its task ended, or when all
// background work was stopped, never runs.
func TestStopBackgroundAsksOnce(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, tr := startTasks(t, h, "fake")
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hang"}); err != nil {
		t.Fatal(err)
	}
	for _, call := range []string{"wf", "wf", "cmd", "sub"} {
		if _, err := h.StopBackground(ctx, &inabav1.StopBackgroundRequest{ThreadId: th.Id, ToolCallId: call}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: th.Id})
	if len(got.Queue) != 3 {
		t.Fatalf("%d stops queued for three tasks", len(got.Queue))
	}
	for _, b := range got.BackgroundTasks {
		if !b.StopAsked {
			t.Errorf("%s is not shown as asked to stop", b.ToolCallId)
		}
	}
	// The command ends by itself; then all background work is stopped.
	none := ""
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "cmd", Background: &none}}})
	if _, err := h.Interrupt(ctx, &inabav1.InterruptRequest{ThreadId: th.Id, Background: true}); err != nil {
		t.Fatal(err)
	}
	after := settle(t, h, th.Id)
	if len(after.Queue) != 0 {
		t.Fatalf("stops still queued after stopping all: %d", len(after.Queue))
	}
	if l := logLine(t, h, th.Id); strings.Contains(l, "user:stop") {
		t.Fatalf("a stale stop ran: %s", l)
	}
}

// A queued stop whose task ended before its turn came is dropped, and the rest of the queue stays as it was.
func TestStaleStopIsDropped(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, tr := startTasks(t, h, "fake")
	if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hang"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.StopBackground(ctx, &inabav1.StopBackgroundRequest{ThreadId: th.Id, ToolCallId: "cmd"}); err != nil {
		t.Fatal(err)
	}
	h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "later"})
	none := ""
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "cmd", Background: &none}}})
	if _, err := h.Interrupt(ctx, &inabav1.InterruptRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	after := settle(t, h, th.Id)
	if len(after.Queue) != 1 || after.Queue[0].Text != "later" || !after.QueuePaused {
		t.Fatalf("queue after the stale stop: %v paused=%v", after.Queue, after.QueuePaused)
	}
	if l := logLine(t, h, th.Id); strings.Contains(l, "user:stop") {
		t.Fatalf("transcript = %s", l)
	}
}
