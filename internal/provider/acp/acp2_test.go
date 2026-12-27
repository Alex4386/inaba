package acp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/coder/acp-go-sdk"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/pkg/provider"
)

// fakeProvider2 is the fake agent speaking ACP v2.
func fakeProvider2(t *testing.T) *Provider {
	p := fakeProvider(t)
	p.Env = []string{"INABA_FAKE_ACP=2"}
	return p
}

func open2(t *testing.T, cfg provider.Config) (provider.Session, *recorder) {
	t.Helper()
	rec := &recorder{notify: make(chan struct{}, 1)}
	sess, err := fakeProvider2(t).Open(context.Background(), cfg, rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sess.Close() })
	return sess, rec
}

// text is all the agent's words so far.
func (r *recorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for _, e := range r.events {
		b.WriteString(e.GetTextDelta().GetText())
	}
	return b.String()
}

// The agent is spoken to in v2 when it speaks it: it says what it is, gives its options and commands in v2's
// shape, takes a turn that ends at its idle with how it ended and what it used, and changes an option.
func TestV2TurnEndsAtIdle(t *testing.T) {
	got, err := fakeProvider2(t).Check(context.Background())
	if err != nil || got.Name != "fake-agent-2" || got.Version != "2.0.0" {
		t.Fatalf("check: %+v %v", got, err)
	}
	sess, rec := open2(t, providerConfig(t, ""))
	if _, ok := sess.(provider.TaskStopper); !ok || sess.NativeSessionID() != "s2" {
		t.Fatalf("a v2 session is %T, %q", sess, sess.NativeSessionID())
	}
	opts := rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetOptionsChanged() != nil }).GetOptionsChanged().Options
	if len(opts) != 2 || opts[0].Id != "model" || opts[0].Choices[0].Group != "Big" || opts[1].Id != "fast" || !opts[1].Boolean {
		t.Fatalf("options = %v", opts)
	}
	if c := rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetCommandsChanged() != nil }).GetCommandsChanged().Commands; len(c) != 1 || c[0].Hint != "what" {
		t.Fatalf("commands = %v", c)
	}
	stop, err := sess.Prompt(context.Background(), provider.Prompt{Text: "hi"})
	if err != nil || stop != "end_turn" || rec.text() != "hello" {
		t.Fatalf("turn: %q %v, said %q", stop, err, rec.text())
	}
	if u := sess.(provider.TurnUsageReporter).LastTurnUsage(); u.GetInputTokens() != 120 || u.GetTotalTokens() != 150 {
		t.Fatalf("usage = %v", u)
	}
	if err := sess.(provider.Configurable).SetOption(context.Background(), "fast", "true"); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, func(e *inabav1.Event) bool {
		o := e.GetOptionsChanged().GetOptions()
		return len(o) == 2 && o[1].Value == "true"
	})
	// A failed turn and a refused message are the agent's, the session going on.
	if stop, err := sess.Prompt(context.Background(), provider.Prompt{Text: "fail"}); stop != "error" || !isTurnError(err) || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("failed turn: %q %v", stop, err)
	}
	if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: "reject"}); !isTurnError(err) {
		t.Fatalf("refused message: %v", err)
	}
}

func isTurnError(err error) bool {
	_, ok := err.(*provider.TurnError)
	return ok
}

// The idle of work before the message, and one that only says the background changed, do not end its turn.
func TestV2StaleIdleIsNotTaken(t *testing.T) {
	sess, rec := open2(t, providerConfig(t, ""))
	if stop, err := sess.Prompt(context.Background(), provider.Prompt{Text: "stale"}); err != nil || stop != "end_turn" {
		t.Fatalf("turn: %q %v", stop, err)
	}
	if rec.text() != "fresh" {
		t.Fatalf("the turn ended before its work: said %q", rec.text())
	}
}

// A subagent sent to the background: the turn ends at once, the subagent shows as a call of its own, with its
// task, going on in the background; its own words stay out of the answer, its tool calls show, as v1's did, and
// all of it is kept as its steps for its own sheet. Once it is done it says so, with its report, and the agent
// takes the report up in a turn of its own.
func TestV2TurnEndsWhileSubagentRuns(t *testing.T) {
	sess, rec := open2(t, providerConfig(t, ""))
	start := time.Now()
	if stop, err := sess.Prompt(context.Background(), provider.Prompt{Text: "subagent"}); err != nil || stop != "end_turn" {
		t.Fatalf("turn: %q %v", stop, err)
	}
	if time.Since(start) > 250*time.Millisecond {
		t.Fatal("the turn waited for the subagent")
	}
	call := func(id string, match func(*inabav1.ToolCall) bool) {
		t.Helper()
		rec.waitFor(t, func(e *inabav1.Event) bool { c := e.GetToolCall(); return c.GetId() == id && match(c) })
	}
	call("c1", func(c *inabav1.ToolCall) bool {
		return c.Kind == "think" && c.Title == "Review the diff" && c.Status == "in_progress"
	})
	call("c1", func(c *inabav1.ToolCall) bool { return c.Input == "look at the diff" })
	call("c1", func(c *inabav1.ToolCall) bool { return c.Background != nil && *c.Background == "Review the diff" })
	call("c1t", func(c *inabav1.ToolCall) bool { return c.Title == "Read a.go" })
	if rec.text() != "Started a reviewer." {
		t.Fatalf("said %q", rec.text())
	}
	call("c1", func(c *inabav1.ToolCall) bool { return c.Output == "all good" })
	call("c1", func(c *inabav1.ToolCall) bool { return c.Status == "completed" })
	call("c1", func(c *inabav1.ToolCall) bool { return c.Background != nil && *c.Background == "" })
	rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetTurnEnded() != nil })
	rec.mu.Lock()
	var order []string
	for _, e := range rec.events {
		switch {
		case e.GetTurnStarted() != nil:
			order = append(order, "started")
		case e.GetTurnEnded() != nil:
			order = append(order, "ended:"+e.GetTurnEnded().StopReason)
		case e.GetTextDelta() != nil:
			order = append(order, e.GetTextDelta().Text)
		}
	}
	rec.mu.Unlock()
	if got := strings.Join(order, "|"); got != "Started a reviewer.|started|The reviewer found nothing.|ended:end_turn" {
		t.Fatalf("the agent's own turn: %s", got)
	}
	reader := sess.(provider.AgentReader)
	groups, _ := reader.AgentGroups(context.Background())
	if len(groups) != 1 || groups[0].ToolCallId != "c1" || groups[0].Kind != inabav1.AgentGroup_KIND_SUBAGENT || !groups[0].Done ||
		len(groups[0].Agents) != 1 || groups[0].Agents[0].Id != "c1" || groups[0].Agents[0].Result != "all good" || groups[0].Agents[0].EndedAt == nil {
		t.Fatalf("groups %v", groups)
	}
	steps, err := reader.AgentSteps(context.Background(), "c1", "c1")
	var got []string
	for _, st := range steps {
		got = append(got, st.Kind+":"+st.Text+st.Tool)
	}
	if err != nil || strings.Join(got, "|") != "prompt:look at the diff|text:the child thinks aloud|tool:Read a.go" {
		t.Fatalf("steps %v %v", got, err)
	}
}

// Stopping the turn cancels the session; stopping a subagent cancels its own session alone, at once.
func TestV2CancelTurnAndStopSubagent(t *testing.T) {
	sess, rec := open2(t, providerConfig(t, ""))
	done := make(chan string, 1)
	go func() {
		stop, _ := sess.Prompt(context.Background(), provider.Prompt{Text: "hang"})
		done <- stop
	}()
	time.Sleep(50 * time.Millisecond)
	if err := sess.Interrupt(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case stop := <-done:
		if stop != "cancelled" {
			t.Fatalf("stop reason = %q", stop)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end")
	}
	if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: "subagent-wait"}); err != nil {
		t.Fatal(err)
	}
	if err := sess.(provider.TaskStopper).StopTask(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, func(e *inabav1.Event) bool { c := e.GetToolCall(); return c.GetId() == "c1" && c.Status == "failed" })
	rec.waitFor(t, func(e *inabav1.Event) bool {
		c := e.GetToolCall()
		return c.GetId() == "c1" && c.Background != nil && *c.Background == ""
	})
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, e := range rec.events {
		if e.GetTurnStarted() != nil {
			t.Fatal("a stopped subagent started a turn")
		}
	}
}

// A command's output streams into its call from its terminal, and the command, gone to the background, is
// stopped by its terminal.
func TestV2CommandOutputAndStop(t *testing.T) {
	sess, rec := open2(t, providerConfig(t, ""))
	if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: "bash"}); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, func(e *inabav1.Event) bool {
		return e.GetToolCall().GetId() == "b1" && e.GetToolCall().Output == "one\ntwo\n"
	})
	rec.waitFor(t, func(e *inabav1.Event) bool {
		c := e.GetToolCall()
		return c.GetId() == "b1" && c.Background != nil && *c.Background == "Wait a minute"
	})
	if err := sess.(provider.TaskStopper).StopTask(context.Background(), "b1"); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, func(e *inabav1.Event) bool {
		c := e.GetToolCall()
		return c.GetId() == "b1" && c.Background != nil && *c.Background == ""
	})
}

// A subagent's permission request and form come to the person as any other.
func TestV2ChildAsks(t *testing.T) {
	sess, rec := open2(t, providerConfig(t, ""))
	done := make(chan error, 1)
	go func() {
		_, err := sess.Prompt(context.Background(), provider.Prompt{Text: "child-asks"})
		done <- err
	}()
	perm := rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetPermissionRequest() != nil }).GetPermissionRequest()
	if perm.Title != "Run ls in the helper" || len(perm.Options) != 1 {
		t.Fatalf("permission = %v", perm)
	}
	if err := sess.Respond(context.Background(), perm.RequestId, "yes"); err != nil {
		t.Fatal(err)
	}
	form := rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetFormRequest() != nil }).GetFormRequest()
	answers, _ := structpb.NewStruct(map[string]any{"pick": "B"})
	if err := sess.(provider.FormAnswerer).AnswerForm(context.Background(), form.RequestId, "accept", answers); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := rec.text(); got != `{"outcome":{"optionId":"yes","outcome":"selected"}};{"action":"accept","content":{"pick":"B"}}` {
		t.Fatalf("the agent got %s", got)
	}
}

// A session taken up from elsewhere is resumed with its replay, brought in once complete; one the agent no
// longer has gives way to a new one, unless taking it up was the point. Its sessions are listed.
func TestV2Resume(t *testing.T) {
	cfg := providerConfig(t, "s-old")
	cfg.Replay = true
	sess, rec := open2(t, cfg)
	if sess.NativeSessionID() != "s-old" {
		t.Fatalf("id %q", sess.NativeSessionID())
	}
	rec.mu.Lock()
	var said []string
	for _, e := range rec.events {
		if m := e.GetUserMessage(); m != nil {
			said = append(said, "user:"+m.Text)
		} else if d := e.GetTextDelta(); d != nil {
			said = append(said, "agent:"+d.Text)
		}
	}
	rec.mu.Unlock()
	if strings.Join(said, "|") != "user:old question|agent:old history" {
		t.Fatalf("brought in %v", said)
	}
	// A plain resume brings nothing in.
	sess2, rec2 := open2(t, providerConfig(t, "s-old"))
	if _, err := sess2.Prompt(context.Background(), provider.Prompt{Text: "hi"}); err != nil || rec2.text() != "hello" {
		t.Fatalf("plain resume: %v, %q", err, rec2.text())
	}
	sess3, _ := open2(t, providerConfig(t, "gone"))
	if sess3.NativeSessionID() != "s2" {
		t.Fatalf("a lost session went on as %q", sess3.NativeSessionID())
	}
	cfg = providerConfig(t, "gone")
	cfg.Replay = true
	if _, err := fakeProvider2(t).Open(context.Background(), cfg, func(*inabav1.Event) {}); err == nil {
		t.Fatal("a lost session to take up opened")
	}
	list, err := fakeProvider2(t).Sessions(context.Background(), t.TempDir())
	if err != nil || len(list) != 1 || list[0].ID != "s-v2" || list[0].Title != "A v2 session" {
		t.Fatalf("sessions: %+v %v", list, err)
	}
}

// The agent's fork points before each message come as SessionCursor events; its other cursors do not.
func TestV2Cursors(t *testing.T) {
	sess, rec := open2(t, providerConfig(t, ""))
	for _, text := range []string{"hi", "stray"} {
		if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	var got []string
	for _, e := range rec.events {
		if c := e.GetSessionCursor(); c != nil {
			got = append(got, c.SessionId+"/"+c.CursorId)
		}
	}
	if strings.Join(got, ",") != "s2/before:m-hi" {
		t.Fatalf("cursors %v", got)
	}
}

// A session asked to start as a fork is one where the agent forks it; one it refuses, or one taken up with its
// history, starts as without it.
func TestV2Fork(t *testing.T) {
	cfg := providerConfig(t, "")
	cfg.ForkSessionID, cfg.ForkCursorID = "s-old", "before:m-x"
	sess, rec := open2(t, cfg)
	if sess.NativeSessionID() != "f2" || !sess.(provider.Forker).Forked() {
		t.Fatalf("fork: %q, forked %v", sess.NativeSessionID(), sess.(provider.Forker).Forked())
	}
	if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: "fork"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"sessionId":"s-old"`, `"cursorId":"before:m-x"`, `"cwd":` + quote(cfg.Cwd)} {
		if !strings.Contains(rec.text(), want) {
			t.Errorf("no %s in %s", want, rec.text())
		}
	}
	cfg.ForkCursorID = "bad"
	if sess, _ := open2(t, cfg); sess.NativeSessionID() != "s2" || sess.(provider.Forker).Forked() {
		t.Fatalf("a refused fork: %q", sess.NativeSessionID())
	}
	for _, catchUp := range []bool{false, true} {
		cfg := providerConfig(t, "s-old")
		cfg.Replay, cfg.CatchUp = !catchUp, catchUp
		cfg.ForkSessionID = "s-old"
		sess, rec := open2(t, cfg)
		if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: "fork"}); err != nil {
			t.Fatal(err)
		}
		if sess.NativeSessionID() != "s-old" || sess.(provider.Forker).Forked() || strings.Contains(rec.text(), "s-old") {
			t.Fatalf("taken up with catch-up %v: %q, asked to fork %q", catchUp, sess.NativeSessionID(), rec.text())
		}
	}
}

// MCP servers go by absolute path and marked as started ones, and Claude is asked to spare its subagents.
func TestV2SessionSetup(t *testing.T) {
	cfg := providerConfig(t, "")
	exe, _ := os.Executable()
	cfg.MCPServers = []provider.MCPServer{{Name: "tools", Command: exe}, {Name: "gone", Command: "inaba-no-such-command"}, {Name: "docs", URL: "https://mcp.example.com/mcp"}}
	sess, rec := open2(t, cfg)
	if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: "mcp"}); err != nil {
		t.Fatal(err)
	}
	got := rec.text()
	abs, _ := filepath.Abs(exe)
	for _, want := range []string{`"type":"stdio"`, `"command":` + quote(abs), `"type":"http"`, `"perTaskStopAffordance":true`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if strings.Contains(got, "inaba-no-such-command") {
		t.Errorf("a command not found was given: %s", got)
	}
}

// An agent that answers v2's introduction in v1 is started again in v1, that once: the provider remembers.
func TestV1AgentFallsBack(t *testing.T) {
	spawns := filepath.Join(t.TempDir(), "spawns")
	p := fakeProvider(t)
	p.Env = append(p.Env, "INABA_FAKE_SPAWNS="+spawns)
	count := func() int { b, _ := os.ReadFile(spawns); return len(b) }
	sess, err := p.Open(context.Background(), providerConfig(t, ""), func(*inabav1.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sess.(provider.TaskStopper); ok {
		t.Fatal("a v1 agent was taken for v2")
	}
	if stop, err := sess.Prompt(context.Background(), provider.Prompt{Text: "edit"}); err != nil || stop != "end_turn" {
		t.Fatalf("v1 turn: %q %v", stop, err)
	}
	sess.Close()
	if n := count(); n != 2 {
		t.Fatalf("started %d times, want 2", n)
	}
	sess, err = p.Open(context.Background(), providerConfig(t, ""), func(*inabav1.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	sess.Close()
	if n := count(); n != 3 {
		t.Fatalf("started %d times in all, want 3", n)
	}
}

// A v2 agent failing its introduction for a reason of its own fails that start, with no v1 one after it, and is
// tried in v2 again next time.
func TestV2InitFailureIsNotV1(t *testing.T) {
	spawns := filepath.Join(t.TempDir(), "spawns")
	p := fakeProvider2(t)
	p.Env = append(p.Env, "INABA_FAKE_INIT_FAIL=1", "INABA_FAKE_SPAWNS="+spawns)
	if _, err := p.Open(context.Background(), providerConfig(t, ""), func(*inabav1.Event) {}); err == nil || !strings.Contains(err.Error(), "no credentials") {
		t.Fatalf("open: %v", err)
	}
	if b, _ := os.ReadFile(spawns); len(b) != 1 || p.version != 0 {
		t.Fatalf("started %d times, version %d", len(b), p.version)
	}
}

// bare2 is a v2 session with no agent behind it, for tests that feed it the agent's lines.
func bare2(emit provider.Emit) *session {
	return &session{id: "s", emit: emit, pending: map[string]chan answer{}, booleans: map[string]bool{}, watching: map[string]bool{}, summaries: map[sdk.CompactionId]string{}, closed: make(chan struct{}),
		v2: newV2state(initialize2Response{})}
}

// A chatty command's output is emitted together, not once a piece, its last piece too; and what is kept of a
// call is dropped once the session is idle and it is not in the background.
func TestV2OutputIsCoalesced(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	s := bare2(rec.emit)
	line := func(u string) {
		s.onLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":` + u + `}}`))
	}
	line(`{"sessionUpdate":"tool_call_update","toolCallId":"b","title":"yes","kind":"execute","status":"in_progress","content":[{"type":"terminal","terminalId":"bt"}]}`)
	want := ""
	for i := range 200 {
		piece := fmt.Sprintf("%d\n", i)
		want += piece
		line(`{"sessionUpdate":"terminal_output_chunk","terminalId":"bt","data":"` + base64.StdEncoding.EncodeToString([]byte(piece)) + `"}`)
	}
	rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetToolCall().GetOutput() == want })
	rec.mu.Lock()
	n := 0
	for _, e := range rec.events {
		if e.GetToolCall().GetOutput() != "" {
			n++
		}
	}
	rec.mu.Unlock()
	if n > 3 {
		t.Fatalf("emitted the output %d times", n)
	}
	line(`{"sessionUpdate":"state_update","state":"idle","background":[]}`)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.v2.output)+len(s.v2.titles)+len(s.v2.terminals)+len(s.v2.shown) != 0 {
		t.Fatalf("kept %v %v %v", s.v2.output, s.v2.titles, s.v2.terminals)
	}
}

// A subagent's checklist is its own, apart from its parent's of the same id.
func TestV2ChildPlanIsItsOwn(t *testing.T) {
	var ids []string
	s := bare2(func(e *inabav1.Event) { ids = append(ids, e.GetPlan().GetId()) })
	for _, sid := range []string{"s", "c1"} {
		s.onLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"` + sid + `","update":{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"plan","entries":[{"content":"x","priority":"medium","status":"pending"}]}}}}`))
	}
	s.onLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"c1","update":{"sessionUpdate":"plan_removed","planId":"plan"}}}`))
	if strings.Join(ids, ",") != "plan,c1:plan,c1:plan" {
		t.Fatalf("plans %v", ids)
	}
}

// What Claude's adapter sends in v2 (0.113.0, beta.4), written from its code as each update leaves it, reads
// as the events it means: none falls to Raw but those inaba has no event for, and a later beta's update kind
// (quota_update) does too rather than failing. It catches the adapter's shapes drifting from what is read.
func TestV2AdapterShapes(t *testing.T) {
	data, err := os.ReadFile("testdata/claude-acp-v2-beta4.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	s := bare2(nil)
	s.emit = func(e *inabav1.Event) {
		switch p := e.Payload.(type) {
		case *inabav1.Event_TextDelta:
			got = append(got, "text:"+p.TextDelta.Text)
		case *inabav1.Event_ToolCall:
			c := p.ToolCall
			line := "tool:" + c.Id + ":" + c.Title + ":" + c.Status + ":" + c.Input + ":" + c.Output
			if c.Background != nil {
				line += ":bg=" + *c.Background
			}
			got = append(got, line)
		case *inabav1.Event_OptionsChanged:
			var ids []string
			for _, o := range p.OptionsChanged.Options {
				ids = append(ids, o.Id+"="+o.Value)
			}
			got = append(got, "options:"+strings.Join(ids, ","))
		case *inabav1.Event_CommandsChanged:
			got = append(got, fmt.Sprintf("commands:%d", len(p.CommandsChanged.Commands)))
		case *inabav1.Event_Raw:
			got = append(got, "raw")
		case *inabav1.Event_TurnStarted:
			got = append(got, "started")
		case *inabav1.Event_TurnEnded:
			got = append(got, "ended")
		default:
			got = append(got, string(e.ProtoReflect().WhichOneof(e.ProtoReflect().Descriptor().Oneofs().ByName("payload")).Name()))
		}
	}
	for _, line := range bytes.Split(data, []byte("\n")) {
		if len(line) > 0 && !(bytes.Contains(line, suggestionsMark) && s.onSuggestions(line)) && !s.onLine(line) {
			t.Errorf("not taken: %s", line)
		}
	}
	want := []string{
		"commands:2",
		"options:mode=default,model=opus",
		"started",
		"text:Let me look.",
		"tool:toolu_edit:Edit a.go:completed:{\n  \"file_path\": \"/w/a.go\",\n  \"old_string\": \"a\",\n  \"new_string\": \"b\"\n}:",
		"tool:toolu_bash:go test ./...:in_progress:go test ./...:",
		"tool:toolu_bash::::ok  ...\n",
		"tool:toolu_bash::completed::",
		"plan",
		"tool:agent_1:Explore: find callers:in_progress::",
		"tool:agent_1:::Find who calls f:",
		"tool:toolu_grep:grep f:completed::",
		"usage_changed",
		"text:Done.",
		"tool:agent_1:::::bg=Explore: find callers",
		"ended",
		"prompt_suggestions",
		"thread_title",
		"notice",
		"raw",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A workflow's call keeps the title it started with while it runs, its progress shown in its agents rather than
// the adapter's card, whether its run folder is found yet or not; its launch result and its end come through
// whole, as v2's adapter sends them (every update a tool_call_update, the first naming the tool).
func TestV2WorkflowProgressStaysInItsAgents(t *testing.T) {
	s := &session{watching: map[string]bool{}}
	same := func(kind, in string) {
		t.Helper()
		if got := string(s.quietWorkflow(json.RawMessage(in), kind)); got != in {
			t.Errorf("changed: %s", got)
		}
	}
	same("tool_call_update", `{"sessionUpdate":"tool_call_update","toolCallId":"w","name":"Workflow","title":"Workflow","kind":"other","status":"pending"}`)
	same("tool_call_update", `{"sessionUpdate":"tool_call_update","toolCallId":"w","status":"in_progress","content":[{"type":"content","content":{"type":"text","text":"Workflow launched in background."}}]}`)
	// A card alone, as each progress report is, is dropped whole; one with more keeps the more.
	for _, card := range []string{
		`{"sessionUpdate":"tool_call_update","toolCallId":"w","title":"Workflow: Echo: echo-a","content":[{"type":"content","content":{"type":"text","text":"Last activity: echo-a"}}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"w","title":"Workflow","content":[{"type":"content","content":{"type":"text","text":"card"}}]}`,
	} {
		if got := s.quietWorkflow(json.RawMessage(card), "tool_call_update"); got != nil {
			t.Errorf("card kept: %s", got)
		}
	}
	if got := string(s.quietWorkflow(json.RawMessage(`{"sessionUpdate":"tool_call_update","toolCallId":"w","title":"Workflow: done","status":"completed","rawOutput":"x"}`), "tool_call_update")); got != `{"sessionUpdate":"tool_call_update","status":"completed","toolCallId":"w"}` {
		t.Errorf("card with a status: %s", got)
	}
	same("tool_call_update", `{"sessionUpdate":"tool_call_update","toolCallId":"w","status":"completed"}`)
	same("tool_call_update", `{"sessionUpdate":"tool_call_update","toolCallId":"x","title":"Workflow: not one"}`)
	same("tool_call_update", `{"sessionUpdate":"tool_call_update","toolCallId":"x","title":"Bash"}`)
}

// A workflow's progress cards leave no event: each would be one that shows nothing, hundreds in a few minutes.
func TestV2WorkflowCardsLeaveNoEvents(t *testing.T) {
	var shown []*inabav1.Event
	s := bare2(func(e *inabav1.Event) { shown = append(shown, e) })
	for _, u := range []string{
		`{"sessionUpdate":"tool_call_update","toolCallId":"w","name":"Workflow","title":"Workflow","kind":"other","status":"pending"}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"w","title":"Workflow: Echo: echo-a","content":[{"type":"content","content":{"type":"text","text":"1s"}}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"w","title":"Workflow: Echo: echo-a","content":[{"type":"content","content":{"type":"text","text":"2s"}}]}`,
	} {
		s.onLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":` + u + `}}`))
	}
	if len(shown) != 1 || shown[0].GetToolCall().GetTitle() != "Workflow" {
		t.Fatalf("shown %v", shown)
	}
}

// A subagent's updates replayed with its parent's session are kept as its steps, and nothing of them is shown live;
// its tool calls are brought in with the rest of the replay, as v1's were.
func TestV2ReplayedSubagentIsKept(t *testing.T) {
	var shown []*inabav1.Event
	s := bare2(func(e *inabav1.Event) { shown = append(shown, e) })
	s.importing = true
	for _, line := range []string{
		`{"sessionId":"s","update":{"sessionUpdate":"subagent_update","sessionId":"c1","title":"Helper","state":{"state":"running"}}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"session_message","senderSessionId":"s","recipientSessionId":"c1","content":[{"type":"text","text":"task"}]}}`,
		`{"sessionId":"c1","update":{"sessionUpdate":"agent_message_chunk","messageId":"m","content":{"type":"text","text":"h"}}}`,
		`{"sessionId":"c1","update":{"sessionUpdate":"agent_message_chunk","messageId":"m","content":{"type":"text","text":"i"}}}`,
		`{"sessionId":"c1","update":{"sessionUpdate":"tool_call","toolCallId":"t1","name":"Read","title":"Read a.go","kind":"read","rawInput":{"file_path":"a.go"},"status":"pending"}}`,
		`{"sessionId":"c1","update":{"sessionUpdate":"tool_call_update","toolCallId":"t1","title":"Read a.go","status":"failed","content":[{"type":"content","content":{"type":"text","text":"no such file"}}]}}`,
		`{"sessionId":"c1","update":{"sessionUpdate":"tool_call","toolCallId":"t2","title":"sleep 45","_meta":{"claudeCode":{"toolName":"Bash"}},"rawInput":{"command":"sleep 45"}}}`,
		`{"sessionId":"s","update":{"sessionUpdate":"subagent_update","sessionId":"c1","state":{"state":"idle","stopReason":"end_turn"}}}`,
	} {
		s.onLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":` + line + `}`))
	}
	if len(shown) != 0 {
		t.Fatalf("shown %v, brought in %v", shown, s.replay)
	}
	steps, _ := s.AgentSteps(context.Background(), "c1", "c1")
	var got []string
	for _, st := range steps {
		got = append(got, fmt.Sprintf("%s:%s%s/%s:%s:%s:%v", st.Kind, st.Text, st.Tool, st.ToolKind, st.Input, st.Output, st.Failed))
	}
	// The kind the agent gave, or for a call it gave none, the one its tool's name says.
	if strings.Join(got, "|") != `prompt:task/:::false|text:hi/:::false|tool:Read/read:a.go:no such file:true|tool:Bash/execute:sleep 45::false` {
		t.Fatalf("steps %v", got)
	}
	if groups, _ := s.AgentGroups(context.Background()); len(groups) != 1 || !groups[0].Agents[0].Done || groups[0].Title != "Helper" {
		t.Fatalf("groups %v", groups)
	}
}

// A subagent whose turn ends while it waits on its own background command is not done while the agent still lists
// it as background work, and ends with its last turn; it goes by its title (its task), not its description (its role).
func TestV2SubagentIdleInBackgroundRuns(t *testing.T) {
	var shown []*inabav1.Event
	s := bare2(func(e *inabav1.Event) { shown = append(shown, e) })
	line := func(u string) {
		s.onLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":` + u + `}}`))
	}
	agent := func() *inabav1.WorkflowAgent {
		groups, _ := s.AgentGroups(context.Background())
		if len(groups) != 1 {
			t.Fatalf("groups %v", groups)
		}
		return groups[0].Agents[0]
	}
	line(`{"sessionUpdate":"subagent_update","sessionId":"c1","title":"Sleep then cat","description":"general-purpose","state":{"state":"running"}}`)
	line(`{"sessionUpdate":"state_update","state":"idle","background":[{"type":"subagent","sessionId":"c1"}]}`)
	line(`{"sessionUpdate":"subagent_update","sessionId":"c1","state":{"state":"idle","stopReason":"end_turn"}}`)
	if a := agent(); a.Done || a.EndedAt != nil || a.Label != "Sleep then cat" {
		t.Fatalf("idle in the background: %v", a)
	}
	var what string
	for _, e := range shown {
		if b := e.GetToolCall().Background; b != nil && *b != "" {
			what = *b
		}
	}
	if what != "Sleep then cat" {
		t.Fatalf("in the background as %q", what)
	}
	line(`{"sessionUpdate":"subagent_update","sessionId":"c1","state":{"state":"running"}}`)
	line(`{"sessionUpdate":"subagent_update","sessionId":"c1","state":{"state":"idle","stopReason":"end_turn"}}`)
	line(`{"sessionUpdate":"state_update","state":"idle","background":[]}`)
	if a := agent(); !a.Done || a.EndedAt == nil {
		t.Fatalf("done: %v", a)
	}
}

// A subagent's command shows in the thread, as v1's did, and its output, its terminal named after its tool call,
// is its step's too.
func TestV2SubagentTerminalIsInItsSteps(t *testing.T) {
	var shown []*inabav1.Event
	var mu sync.Mutex
	s := bare2(func(e *inabav1.Event) { mu.Lock(); shown = append(shown, e); mu.Unlock() })
	for _, line := range []string{
		`{"sessionId":"s","update":{"sessionUpdate":"subagent_update","sessionId":"c1","title":"Helper","state":{"state":"running"}}}`,
		`{"sessionId":"c1","update":{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Bash","status":"in_progress","content":[{"type":"terminal","terminalId":"t1"}]}}`,
		`{"sessionId":"c1","update":{"sessionUpdate":"terminal_output_chunk","terminalId":"t1","data":"` + base64.StdEncoding.EncodeToString([]byte("on")) + `"}}`,
		`{"sessionId":"c1","update":{"sessionUpdate":"terminal_update","terminalId":"t1","output":{"data":"` + base64.StdEncoding.EncodeToString([]byte("one\n")) + `"}}}`,
		`{"sessionId":"c1","update":{"sessionUpdate":"tool_call_content_chunk","toolCallId":"t1","content":{"type":"text","text":"x"}}}`,
	} {
		s.onLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":` + line + `}`))
	}
	mu.Lock()
	inThread := false
	for _, e := range shown {
		inThread = inThread || e.GetToolCall().GetId() == "t1"
		if e.GetRaw() != nil {
			t.Errorf("child's update raw in the thread: %v", e)
		}
	}
	mu.Unlock()
	if !inThread {
		t.Error("the child's call is not in the thread")
	}
	steps, _ := s.AgentSteps(context.Background(), "c1", "c1")
	if len(steps) != 1 || steps[0].Output != "one\n" {
		t.Fatalf("steps %v", steps)
	}
}

// The tokens of a turn's model calls add up to the turn's, with the cached ones apart from the input, and show no
// row; the next turn starts from none.
func TestV2TokensOfEachCallAddUp(t *testing.T) {
	sess, rec := open2(t, providerConfig(t, ""))
	for range 2 {
		if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: "calls"}); err != nil {
			t.Fatal(err)
		}
		u := sess.(provider.TurnUsageReporter).LastTurnUsage()
		if want := (&inabav1.TurnUsage{InputTokens: 20, CachedReadTokens: 120, CachedWriteTokens: 60, OutputTokens: 10, ThoughtTokens: 4, TotalTokens: 210}); !proto.Equal(u, want) {
			t.Fatalf("usage = %v, want %v", u, want)
		}
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, e := range rec.events {
		if e.GetRaw() != nil {
			t.Errorf("raw event: %v", e)
		}
	}
}
