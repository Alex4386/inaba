package host

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/pkg/module"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// openAlerts opens a host's alert stream with req, aside, and waits until it listens: the call may not
// return before its first message, so its stream comes on the channel.
func openAlerts(t *testing.T, req *inabav1.WatchAlertsRequest) (inabav1connect.ThreadServiceClient, context.Context, <-chan inabav1connect.AlertServiceWatchAlertsClientStream, *Host) {
	h := New(fakeProvider{})
	handler, err := h.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(asServer(handler))
	t.Cleanup(srv.Close)
	t.Cleanup(h.Close)
	client := connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	opened := make(chan inabav1connect.AlertServiceWatchAlertsClientStream, 1)
	go func() {
		watch, err := inabav1connect.NewAlertServiceClient(client).WatchAlerts(ctx, req)
		if err != nil {
			t.Error(err)
		}
		opened <- watch
	}()
	for listening := false; !listening; time.Sleep(10 * time.Millisecond) {
		h.bus.mu.Lock()
		listening = len(h.bus.subs) > 0
		h.bus.mu.Unlock()
	}
	return inabav1connect.NewThreadServiceClient(client), ctx, opened, h
}

// A finished turn comes out as an alert with the thread's title, and a deleted thread as thread.deleted.
func TestWatchAlerts(t *testing.T) {
	threads, ctx, opened, h := openAlerts(t, &inabav1.WatchAlertsRequest{})
	th, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	watch := <-opened
	defer watch.Close()
	al, err := watch.Receive()
	if err != nil {
		t.Fatal(err)
	}
	if al.Event != "turn.ended" || al.ThreadId != th.Id || al.ThreadTitle != "hi" || al.Automation || al.Message != "echo hi resumed=" {
		t.Fatalf("alert = %v", al)
	}
	waitIdle(t, threads, th.Id)
	// A server that did not ask for agent.notified is not sent it: next comes the deletion.
	if err := h.Notify(th.Id, "", "half done"); err != nil {
		t.Fatal(err)
	}
	if _, err := threads.DeleteThread(ctx, &inabav1.DeleteThreadRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	if al, err = watch.Receive(); err != nil || al.Event != "thread.deleted" || al.ThreadId != th.Id {
		t.Fatalf("alert = %v, %v", al, err)
	}
}

// A server that asks for phases hears each change of one, before the alert of the same event.
func TestWatchAlertsPhases(t *testing.T) {
	threads, ctx, opened, _ := openAlerts(t, &inabav1.WatchAlertsRequest{Events: []string{rules.EventThreadState}})
	th, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	watch := <-opened
	defer watch.Close()
	for _, want := range []string{"thread.state working", "thread.state done", "turn.ended "} {
		al, err := watch.Receive()
		if err != nil {
			t.Fatal(err)
		}
		got := al.Event + " "
		if al.Event == rules.EventThreadState {
			got += al.Message
		}
		if got != want || al.ThreadId != th.Id || al.At == nil {
			t.Fatalf("alert = %v, want %q", al, want)
		}
	}
}

// A thread's phase is what its people's clients show: a background task keeps it waiting, not done.
func TestPhaseOf(t *testing.T) {
	idle, running, asking := inabav1.ThreadStatus_THREAD_STATUS_IDLE, inabav1.ThreadStatus_THREAD_STATUS_RUNNING, inabav1.ThreadStatus_THREAD_STATUS_WAITING
	for _, c := range []struct {
		th   *inabav1.Thread
		want string
	}{
		{&inabav1.Thread{Status: asking, WaitingFor: []string{"tests"}}, rules.PhaseNeedsYou},
		{&inabav1.Thread{Status: running, LastTurnFailed: true}, rules.PhaseWorking},
		{&inabav1.Thread{Status: idle, WaitingFor: []string{"tests"}, LastTurnFailed: true}, rules.PhaseWaiting},
		{&inabav1.Thread{Status: idle, BackgroundAgents: 2}, rules.PhaseWaiting},
		{&inabav1.Thread{Status: idle, LastTurnFailed: true}, rules.PhaseFailed},
		{&inabav1.Thread{Status: idle}, rules.PhaseDone},
	} {
		if got := phaseOf(c.th); got != c.want {
			t.Fatalf("%v: %q, want %q", c.th, got, c.want)
		}
	}
}

// A question, a failure and what the agent tells its people alert; a turn someone stopped and a plain notice do not.
func TestAlertFor(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	th := &inabav1.Thread{Id: "t1"}
	notice := func(n *inabav1.Notice) *inabav1.Event {
		return &inabav1.Event{Payload: &inabav1.Event_Notice{Notice: n}}
	}
	for _, c := range []struct {
		event                *inabav1.Event
		want, message, title string
	}{
		// Tool permissions, plan approval included, and questions and pages to open, which come as forms.
		{&inabav1.Event{Payload: &inabav1.Event_PermissionRequest{PermissionRequest: &inabav1.PermissionRequest{Title: "Run make"}}}, "input.needed", "Run make", ""},
		{&inabav1.Event{Payload: &inabav1.Event_FormRequest{FormRequest: &inabav1.FormRequest{Message: "Which one?"}}}, "input.needed", "Which one?", ""},
		{&inabav1.Event{Payload: &inabav1.Event_FormRequest{FormRequest: &inabav1.FormRequest{Message: "Sign in", Url: "https://example.com"}}}, "input.needed", "Sign in", ""},
		{&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{Error: "boom"}}}, "turn.failed", "", ""},
		{&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{StopReason: "cancelled"}}}, "", "", ""},
		{notice(&inabav1.Notice{Title: "Limit soon"}), "", "", ""},
		{notice(&inabav1.Notice{Description: "half done", Notified: true}), "agent.notified", "half done", ""},
		{notice(&inabav1.Notice{Title: "Tests", Description: "all pass", Notified: true}), "agent.notified", "all pass", "Tests"},
	} {
		var got, message, title string
		if al := h.alertFor(module.ThreadEvent{Thread: th, Event: c.event}); al != nil {
			got, message, title = al.Event, al.Message, al.Title
		}
		if got != c.want || message != c.message || title != c.title {
			t.Fatalf("%v: %q %q %q", c.event, got, message, title)
		}
	}
}

// A finished turn's alert carries what the agent said after its last tool call, on one line and cut short.
func TestLastWords(t *testing.T) {
	text := func(seq uint64, s string, kind inabav1.TextDelta_Kind) *inabav1.Event {
		return &inabav1.Event{Seq: seq, Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: s, Kind: kind}}}
	}
	th := &thread{events: []*inabav1.Event{
		{Seq: 1, Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "fix it"}}},
		text(2, "Looking.", inabav1.TextDelta_KIND_MESSAGE),
		{Seq: 3, Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "c"}}},
		text(4, "Fixed the\n\nbug ", inabav1.TextDelta_KIND_MESSAGE),
		text(5, "(should I?)", inabav1.TextDelta_KIND_THOUGHT),
		text(6, " in main.go.", inabav1.TextDelta_KIND_UNSPECIFIED),
		{Seq: 7, Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{}}},
		text(8, "next turn", inabav1.TextDelta_KIND_MESSAGE),
	}}
	if got := th.lastWords(7); got != "Fixed the bug in main.go." {
		t.Fatalf("last words %q", got)
	}
	if got := th.lastWords(3); got != "" {
		t.Fatalf("after a tool call with nothing said %q", got)
	}
	th.events = append(th.events[:7], text(8, strings.Repeat("a", maxLastWords+10), inabav1.TextDelta_KIND_MESSAGE))
	if got := []rune(th.lastWords(8)); len(got) != maxLastWords || got[len(got)-1] != '…' {
		t.Fatalf("cut to %d runes", len(got))
	}
}

// A server that asks for phases hears each change of a thread's background agents too, in its phase or
// not, and not the same counts again.
func TestWatchAlertsAgents(t *testing.T) {
	threads, ctx, opened, h := openAlerts(t, &inabav1.WatchAlertsRequest{Events: []string{rules.EventThreadState}})
	th, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	tr, _ := h.thread(th.Id)
	workflow := func(done ...bool) {
		var as []*inabav1.WorkflowAgent
		for _, d := range done {
			as = append(as, &inabav1.WorkflowAgent{Done: d})
		}
		tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "wf", Agents: as}}})
	}
	workflow(false, false, false, false)
	workflow(true, false, false, false)
	workflow(true, false, false, false)
	workflow(true, true, true, true)
	watch := <-opened
	defer watch.Close()
	var since *timestamppb.Timestamp
	for _, want := range []string{"waiting 4/4", "waiting 3/4", "done 0/0"} {
		al, err := watch.Receive()
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%s %d/%d", al.Message, al.AgentsRunning, al.AgentsTotal); al.Event != rules.EventThreadState || got != want {
			t.Fatalf("alert = %v, want %q", al, want)
		}
		// Counts that change in a phase keep its start, for a server that keeps none.
		if want == "waiting 3/4" && !proto.Equal(al.At, since) {
			t.Fatalf("at %v, want the phase's start %v", al.At.AsTime(), since.AsTime())
		}
		since = al.At
	}
}

func TestWatchAlertsActivity(t *testing.T) {
	threads, ctx, opened, h := openAlerts(t, &inabav1.WatchAlertsRequest{Events: []string{rules.EventThreadState}})
	th, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	tr, _ := h.thread(th.Id)
	tool := func(id, title string) {
		tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Title: title}}})
	}
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}})
	tool("a", "Bash: ls")
	tool("a", "Bash: ls")
	tool("b", "Read: x.go")
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{}}})
	watch := <-opened
	defer watch.Close()
	// What the agent is doing goes with its phase, again as it changes only; none once the turn is over.
	var got []string
	for len(got) < 4 {
		al, err := watch.Receive()
		if err != nil {
			t.Fatal(err)
		}
		if al.Event == rules.EventThreadState {
			got = append(got, al.Message+" "+al.Activity)
		}
	}
	if want := []string{"working ", "working Bash: ls", "working Read: x.go", "done "}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("states %q, want %q", got, want)
	}
}

// A thread renamed, by someone or by its agent, tells its state again with the new title, for the Live
// Activities that show it.
func TestWatchAlertsTitle(t *testing.T) {
	threads, ctx, opened, h := openAlerts(t, &inabav1.WatchAlertsRequest{Events: []string{rules.EventThreadState}})
	th, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	tr, _ := h.thread(th.Id)
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}})
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ThreadTitle{ThreadTitle: &inabav1.ThreadTitle{Title: "the agent's"}}})
	title, seq := "  someone's  ", tr.snapshot().LastSeq
	if _, err := threads.UpdateThread(ctx, &inabav1.UpdateThreadRequest{ThreadId: th.Id, Title: &title}); err != nil {
		t.Fatal(err)
	}
	watch := <-opened
	defer watch.Close()
	var got []string
	for len(got) < 3 {
		al, err := watch.Receive()
		if err != nil {
			t.Fatal(err)
		}
		if al.Event == rules.EventThreadState && al.ThreadId == th.Id {
			got = append(got, al.Message+" "+al.ThreadTitle)
		}
	}
	if want := []string{"working ", "working the agent's", "working someone's"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("states %q, want %q", got, want)
	}
	// Not logged: the conversation reads as it did.
	if tr.snapshot().LastSeq != seq {
		t.Fatal("the rename was logged")
	}
}

// A stream opened again is told first where each thread is at work, or changed lately: a turn may have
// ended while the server was not listening. A thread long done is not told, unless the server names it.
func TestWatchAlertsSnapshot(t *testing.T) {
	h := New(fakeProvider{})
	handler, err := h.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(asServer(handler))
	t.Cleanup(srv.Close)
	t.Cleanup(h.Close)
	conn := connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL))
	threads := inabav1connect.NewThreadServiceClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	running, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	old, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	tr, _ := h.thread(running.Id)
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}})
	since := tr.events[len(tr.events)-1].Time
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "a", Title: "Bash: ls"}}})
	to, _ := h.thread(old.Id)
	to.mu.Lock()
	to.meta.UpdatedAt = timestamppb.New(time.Now().Add(-recentlyChanged - time.Minute))
	to.mu.Unlock()

	watch, err := inabav1connect.NewAlertServiceClient(conn).WatchAlerts(ctx, &inabav1.WatchAlertsRequest{Events: []string{rules.EventThreadState}})
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	al, err := watch.Receive()
	if err != nil {
		t.Fatal(err)
	}
	if al.Event != rules.EventThreadState || al.ThreadId != running.Id || al.Message != "working" || al.Activity != "Bash: ls" || !proto.Equal(al.At, since) {
		t.Fatalf("first = %v", al)
	}
	// Told once: the next is what changes after.
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{}}})
	if al, err = watch.Receive(); err != nil || al.ThreadId != running.Id || al.Message != "done" {
		t.Fatalf("next = %v, %v", al, err)
	}
	// A thread long done that the server names, as one it holds activities for, is told: its turn may
	// have ended while the server was not listening, longer ago than lately.
	again, err := inabav1connect.NewAlertServiceClient(conn).WatchAlerts(ctx, &inabav1.WatchAlertsRequest{Events: []string{rules.EventThreadState}, Threads: []string{old.Id}})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	told := map[string]string{}
	for range 2 {
		al, err := again.Receive()
		if err != nil {
			t.Fatal(err)
		}
		told[al.ThreadId] = al.Message
	}
	if told[old.Id] != "done" || told[running.Id] != "done" {
		t.Fatalf("told = %v", told)
	}
}
