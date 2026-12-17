package host

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/workflow"
	"github.com/Alex4386/inaba/pkg/provider"
)

func TestForkCarriesTheConversationThroughATurn(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir(), Title: "orig"})
	turn := func(id, text string) {
		t.Helper()
		if _, err := h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: id, Text: text}); err != nil {
			t.Fatal(err)
		}
		for range 300 {
			if got, _ := h.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: id}); got.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("turn did not end")
	}
	turn(th.Id, "first")
	turn(th.Id, "second")
	evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	var answer uint64 // the reply to "first"
	for _, e := range evs.Events {
		if e.GetTextDelta() != nil && answer == 0 {
			answer = e.Seq
		}
	}

	fork, err := h.ForkThread(ctx, &inabav1.ForkThreadRequest{ThreadId: th.Id, Seq: answer})
	if err != nil || fork.Id == th.Id || fork.Title != "orig" || !fork.Rewound || fork.Status != inabav1.ThreadStatus_THREAD_STATUS_IDLE {
		t.Fatalf("fork: %v %v", fork, err)
	}
	if got := logLine(t, h, fork.Id); got != "user:first ended:end_turn" {
		t.Fatalf("the fork holds %q", got)
	}
	// Copied events keep their times, so a turn shows how long it took in the original.
	copied, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: fork.Id})
	timeOf := func(events []*inabav1.Event, match func(*inabav1.Event) bool) *timestamppb.Timestamp {
		i := slices.IndexFunc(events, match)
		if i < 0 {
			t.Fatal("no such event")
		}
		return events[i].Time
	}
	for _, match := range []func(*inabav1.Event) bool{
		func(e *inabav1.Event) bool { return e.GetUserMessage().GetText() == "first" },
		func(e *inabav1.Event) bool { return e.GetTurnEnded() != nil },
	} {
		if was, now := timeOf(evs.Events, match), timeOf(copied.Events, match); !proto.Equal(was, now) {
			t.Fatalf("copied event at %v, the original at %v", now.AsTime(), was.AsTime())
		}
	}
	turn(fork.Id, "third")
	evs, _ = h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: fork.Id})
	if reply := evs.Events[len(evs.Events)-2].GetTextDelta().GetText(); !strings.Contains(reply, "<user>\nfirst") || strings.Contains(reply, "second") {
		t.Fatalf("the fork's agent was sent %q", reply)
	}
	if got := logLine(t, h, th.Id); got != "user:first ended:end_turn user:second ended:end_turn" {
		t.Fatalf("the original changed: %q", got)
	}
	if _, err := h.ForkThread(ctx, &inabav1.ForkThreadRequest{ThreadId: th.Id, Seq: 999}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("fork at no event: %v", err)
	}
}

func TestForkRefusesARunningTurn(t *testing.T) {
	events := []*inabav1.Event{
		{Seq: 1, Payload: &inabav1.Event_UserMessage{UserMessage: &inabav1.UserMessage{Text: "a"}}},
		{Seq: 2, Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}},
		{Seq: 3, Payload: &inabav1.Event_TextDelta{TextDelta: &inabav1.TextDelta{Text: "…"}}},
	}
	if _, err := forkEvents(events, 3); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("fork of a running turn: %v", err)
	}
}

// claudeProvider is the fake agent with Claude Code's records of its sessions under root, as the ACP provider
// reads them for a session no longer open.
type claudeProvider struct {
	fakeProvider
	root string
}

func (p claudeProvider) AgentRecords(cfg provider.Config) provider.AgentReader {
	if x := workflow.NewIndex(p.root, cfg.NativeSessionID); x != nil {
		return x
	}
	return nil
}

// claudeThread is a thread of a session whose Claude Code files are under the provider's root, with a workflow
// launched by its call "w" in run, whose agent a1 said "looking". The session is not open.
func claudeThread(t *testing.T) (h *Host, th *inabav1.Thread, tr *thread, run string) {
	t.Helper()
	root := t.TempDir()
	h = New(claudeProvider{root: root})
	t.Cleanup(h.Close)
	th, _ = h.CreateThread(Trusted(context.Background()), &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	project := filepath.Join(root, "projects", "-p")
	run = filepath.Join(project, "s1", "subagents", "workflows", "wf_1")
	os.MkdirAll(run, 0o700)
	os.WriteFile(filepath.Join(project, "s1.jsonl"), []byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"w"}]},"toolUseResult":{"status":"async_launched","taskType":"local_workflow","runId":"wf_1"}}`+"\n"), 0o600)
	os.WriteFile(filepath.Join(run, "agent-a1.jsonl"), []byte(`{"type":"assistant","message":{"content":[{"type":"text","text":"looking"}]}}`+"\n"), 0o600)
	os.WriteFile(filepath.Join(run, "journal.jsonl"), []byte(`{"type":"started","agentId":"a1","label":"x"}`+"\n"), 0o600)
	tr, _ = h.thread(th.Id)
	tr.mu.Lock()
	tr.meta.NativeSessionId = "s1"
	tr.mu.Unlock()
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "w", Title: "Workflow"}}})
	return h, th, tr, run
}

// A workflow agent's transcript is read from the agent's own records of the thread's session, found by the
// session's id, and only for an agent of a call of the thread's: never from a path a request or event gives.
func TestGetWorkflowAgent(t *testing.T) {
	h, th, tr, _ := claudeThread(t)
	ctx := Trusted(context.Background())
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "plain", Title: "Bash"}}})

	res, err := h.GetWorkflowAgent(ctx, &inabav1.GetWorkflowAgentRequest{ThreadId: th.Id, ToolCallId: "w", AgentId: "a1"})
	if err != nil || len(res.Steps) != 1 || res.Steps[0].Text != "looking" {
		t.Fatalf("transcript: %v %v", res, err)
	}
	for _, req := range []*inabav1.GetWorkflowAgentRequest{
		{ThreadId: th.Id, ToolCallId: "plain", AgentId: "a1"},
		{ThreadId: th.Id, ToolCallId: "w", AgentId: "../a1"},
		{ThreadId: th.Id, ToolCallId: "w", AgentId: "a1:x"},
		{ThreadId: th.Id, ToolCallId: "w", AgentId: "a2"},
	} {
		if _, err := h.GetWorkflowAgent(ctx, req); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("%v: %v", req, err)
		}
	}
}

// A closed thread's groups come from its agent's records, each by the row it shows as: a subagent by its call, or
// by its own id where the thread shows it so (ACP v2); one of no row of the thread's is left out, and the
// subagent is read by its row alone, as a running panel's row has it. A fork, with a session of its own, lists
// none of the original's.
func TestListAgentGroups(t *testing.T) {
	h, th, tr, run := claudeThread(t)
	ctx := Trusted(context.Background())
	folder := filepath.Dir(filepath.Dir(filepath.Dir(run)))
	for id, call := range map[string]string{"a9": "toolu_v1", "b7": "toolu_v2", "c5": "toolu_none"} {
		os.WriteFile(filepath.Join(folder, "subagents", "agent-"+id+".meta.json"), []byte(`{"toolUseId":"`+call+`","description":"sub `+id+`","finished":true}`), 0o600)
		os.WriteFile(filepath.Join(folder, "subagents", "agent-"+id+".jsonl"), []byte(`{"type":"user","message":{"content":"task `+id+`"}}`+"\n"), 0o600)
	}
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "toolu_v1", Kind: "think"}}})
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "b7", Kind: "think"}}})

	res, err := h.ListAgentGroups(ctx, &inabav1.ListAgentGroupsRequest{ThreadId: th.Id})
	var got []string
	for _, g := range res.GetGroups() {
		got = append(got, g.ToolCallId+":"+g.Agents[0].Id)
	}
	slices.Sort(got)
	if err != nil || strings.Join(got, ",") != "b7:b7,toolu_v1:a9,w:a1" {
		t.Fatalf("groups %v %v", got, err)
	}
	for _, req := range []*inabav1.GetWorkflowAgentRequest{
		{ThreadId: th.Id, ToolCallId: "toolu_v1", AgentId: "a9"},
		{ThreadId: th.Id, ToolCallId: "toolu_v1", AgentId: "toolu_v1"},
		{ThreadId: th.Id, ToolCallId: "b7", AgentId: "b7"},
	} {
		if res, err := h.GetWorkflowAgent(ctx, req); err != nil || len(res.Steps) != 1 || !strings.HasPrefix(res.Steps[0].Text, "task ") {
			t.Errorf("%v: %v %v", req, res, err)
		}
	}

	fork, err := h.ForkThread(ctx, &inabav1.ForkThreadRequest{ThreadId: th.Id, Seq: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := h.ListAgentGroups(ctx, &inabav1.ListAgentGroupsRequest{ThreadId: fork.Id}); err != nil || len(res.Groups) != 0 {
		t.Fatalf("the fork lists %v %v", res, err)
	}
}

// An open session that reads its own background agents is asked rather than the files.
func TestListAgentGroupsOfAnOpenSession(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	tr, _ := h.thread(th.Id)
	tr.mu.Lock()
	tr.sess = readerSession{}
	tr.mu.Unlock()
	tr.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: "c1", Kind: "think"}}})
	res, err := h.ListAgentGroups(ctx, &inabav1.ListAgentGroupsRequest{ThreadId: th.Id})
	if err != nil || len(res.Groups) != 1 || res.Groups[0].Title != "live" {
		t.Fatalf("groups %v %v", res, err)
	}
}

// readerSession is a session that reads its background agents itself.
type readerSession struct{ provider.Session }

func (readerSession) AgentGroups(context.Context) ([]*inabav1.AgentGroup, error) {
	return []*inabav1.AgentGroup{{ToolCallId: "c1", Kind: inabav1.AgentGroup_KIND_SUBAGENT, Title: "live", Agents: []*inabav1.WorkflowAgent{{Id: "c1"}}}}, nil
}

func (readerSession) Close() error { return nil }

// runningSession is an open session running the workflow in run, of call "w".
type runningSession struct {
	readerSession
	x   *workflow.Index
	run string
}

func (s runningSession) AgentGroups(context.Context) ([]*inabav1.AgentGroup, error) {
	s.x.Read(true)
	return s.x.Groups(map[string][]*inabav1.WorkflowAgent{"w": workflow.Agents(s.run, time.Time{})}, nil, time.Time{}), nil
}

func (s runningSession) AgentSteps(ctx context.Context, call, agent string) ([]*inabav1.WorkflowStep, error) {
	return s.x.AgentSteps(ctx, call, agent)
}

func (readerSession) AgentSteps(context.Context, string, string) ([]*inabav1.WorkflowStep, error) {
	return nil, nil
}

// Server streams come out over REST as JSON messages one after another, and as server-sent
// events to a client that asks for them.
func TestStreamsOverRESTAndSSE(t *testing.T) {
	srv, threads, _ := setup(t)
	ctx := context.Background()
	th, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, threads, th.Id)
	get := func(path, accept string) (*http.Response, *bufio.Reader) {
		t.Helper()
		reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		t.Cleanup(cancel)
		req, _ := http.NewRequestWithContext(reqCtx, "GET", srv.URL+path, nil)
		req.Header.Set("Accept", accept)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res, bufio.NewReader(res.Body)
	}

	// Plain REST streaming: the first event as a JSON object.
	res, body := get("/v1/threads/"+th.Id+"/events/watch", "application/json")
	var first struct {
		Seq string `json:"seq"`
	}
	if err := json.NewDecoder(body).Decode(&first); err != nil || res.StatusCode != 200 || first.Seq != "1" {
		t.Fatalf("REST stream: %d %v %+v", res.StatusCode, err, first)
	}

	// SSE: one event per message, each a data line of JSON.
	res, body = get("/v1/threads/"+th.Id+"/events/watch?afterSeq=1", "text/event-stream")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("SSE response: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	line, _ := body.ReadString('\n')
	blank, _ := body.ReadString('\n')
	var ev struct {
		Seq string `json:"seq"`
	}
	if !strings.HasPrefix(line, "data: ") || blank != "\n" || json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) != nil || ev.Seq != "2" {
		t.Fatalf("SSE event: %q %q", line, blank)
	}

	// An error before the stream starts keeps its status, not an event stream.
	if res, _ := get("/v1/threads/nope/events/watch", "text/event-stream"); res.StatusCode != http.StatusNotFound || res.Header.Get("Content-Type") == "text/event-stream" {
		t.Fatalf("missing thread over SSE: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
}

// Watching a workflow agent sends its transcript as it grows and ends once it is done,
// which SSE reports with an end event.
func TestWatchWorkflowAgentOverSSE(t *testing.T) {
	workflowPoll = 20 * time.Millisecond
	t.Cleanup(func() { workflowPoll = 2 * time.Second })
	h, th, tr, dir := claudeThread(t)
	agentFile := filepath.Join(dir, "agent-a1.jsonl")
	// The session runs the workflow, its agents as they are now.
	tr.mu.Lock()
	tr.sess = runningSession{x: tr.prov.(provider.AgentRecords).AgentRecords(provider.Config{NativeSessionID: "s1"}).(*workflow.Index), run: dir}
	tr.mu.Unlock()
	handler, err := h.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(asServer(handler))
	t.Cleanup(srv.Close)

	reqCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// The thread's groups, once and as a stream, over REST.
	for _, path := range []string{"/agents", "/agents/watch"} {
		req, _ := http.NewRequestWithContext(reqCtx, "GET", srv.URL+"/v1/threads/"+th.Id+path, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var list struct {
			Groups []struct {
				ToolCallID string `json:"toolCallId"`
			} `json:"groups"`
		}
		err = json.NewDecoder(res.Body).Decode(&list)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || len(list.Groups) != 1 || list.Groups[0].ToolCallID != "w" {
			t.Fatalf("%s: %d %v %+v", path, res.StatusCode, err, list)
		}
	}
	req, _ := http.NewRequestWithContext(reqCtx, "GET", srv.URL+"/v1/threads/"+th.Id+"/tools/w/agents/a1/watch", nil)
	req.Header.Set("Accept", "text/event-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body := bufio.NewReader(res.Body)
	next := func() string {
		t.Helper()
		var ev strings.Builder
		for {
			line, err := body.ReadString('\n')
			if err != nil {
				t.Fatalf("stream ended early: %v (%q)", err, ev.String())
			}
			if line == "\n" {
				return ev.String()
			}
			ev.WriteString(line)
		}
	}
	if ev := next(); !strings.Contains(ev, "looking") {
		t.Fatalf("first event: %q", ev)
	}
	// The agent says more and finishes.
	f, _ := os.OpenFile(agentFile, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"type":"assistant","message":{"content":[{"type":"text","text":"found it"}]}}` + "\n")
	f.Close()
	os.WriteFile(filepath.Join(dir, "journal.jsonl"), []byte(`{"type":"started","agentId":"a1","label":"x"}`+"\n"+`{"type":"result","agentId":"a1","result":"ok"}`+"\n"), 0o600)
	if ev := next(); !strings.Contains(ev, "found it") {
		t.Fatalf("second event: %q", ev)
	}
	if ev := next(); !strings.HasPrefix(ev, "event: end\n") {
		t.Fatalf("last event: %q", ev)
	}
}

// An agent the model's API refused writes no more and has no result: watching it ends all the same.
func TestWatchingAStoppedWorkflowAgentEnds(t *testing.T) {
	workflowPoll = 20 * time.Millisecond
	t.Cleanup(func() { workflowPoll = 2 * time.Second })
	h, th, _, dir := claudeThread(t)
	os.WriteFile(filepath.Join(dir, "agent-a1.jsonl"), []byte(`{"type":"assistant","message":{"content":[{"type":"text","text":"looking"}]}}`+"\n"+
		`{"type":"assistant","isApiErrorMessage":true,"error":"rate_limit","message":{"content":[{"type":"text","text":"You've hit your limit"}]}}`+"\n"), 0o600)

	handler, err := h.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(asServer(handler))
	t.Cleanup(srv.Close)
	reqCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(reqCtx, "GET", srv.URL+"/v1/threads/"+th.Id+"/tools/w/agents/a1/watch", nil)
	req.Header.Set("Accept", "text/event-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	// The whole stream, which ends on its own with the end event; a stream still open runs into the deadline.
	all, err := io.ReadAll(res.Body)
	if err != nil || !strings.Contains(string(all), "event: end") {
		t.Fatalf("stream: %v %q", err, all)
	}
}

// A fork's agent session is forked off the original's as the fork is made: at the agent's point before the
// message that follows the turn, or at its end after the last; the points copied along are the fork's messages'.
func TestForkForksTheAgentsSession(t *testing.T) {
	p := fakeProvider{cursors: true, opened: make(chan provider.Config, 16)}
	h := New(p)
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	for _, text := range []string{"first", "second"} {
		h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: text})
		settle(t, h, th.Id)
	}
	evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	first := evs.Events[slices.IndexFunc(evs.Events, func(e *inabav1.Event) bool { return e.GetUserMessage().GetText() == "first" })].Seq
	last := evs.Events[len(evs.Events)-1].Seq
	// forkAt forks th at seq and returns the fork and the cursor its agent session was last started at.
	forkAt := func(seq uint64) (*inabav1.Thread, provider.Config) {
		t.Helper()
		for len(p.opened) > 0 {
			<-p.opened
		}
		fork, err := h.ForkThread(ctx, &inabav1.ForkThreadRequest{ThreadId: th.Id, Seq: seq})
		if err != nil {
			t.Fatal(err)
		}
		var cfg provider.Config
		for len(p.opened) > 0 {
			cfg = <-p.opened
		}
		if fork.Rewound || fork.ForkFrom != nil || fork.NativeSessionId != "native-1" {
			t.Fatalf("the fork at %d: rewound %v, forks from %v, session %q", seq, fork.Rewound, fork.ForkFrom, fork.NativeSessionId)
		}
		return fork, cfg
	}

	middle, cfg := forkAt(first)
	if cfg.ForkSessionID != "native-1" || cfg.ForkCursorID != "before:second" {
		t.Fatalf("the fork of the first turn started with %+v", cfg)
	}
	copied, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: middle.Id})
	var asked, marked uint64
	for _, e := range copied.Events {
		if e.GetUserMessage() != nil {
			asked = e.Seq
		}
		if c := e.GetSessionCursor(); c != nil {
			marked = c.Seq
		}
	}
	if asked == 0 || marked != asked {
		t.Fatalf("the copied point lies before %d, the copied message is %d", marked, asked)
	}
	if _, cfg := forkAt(last); cfg.ForkSessionID != "native-1" || cfg.ForkCursorID != "" {
		t.Fatalf("the fork of the last turn started with %+v", cfg)
	}

	h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: middle.Id, Text: "third"})
	settle(t, h, middle.Id)
	evs, _ = h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: middle.Id})
	if reply := evs.Events[len(evs.Events)-2].GetTextDelta().GetText(); reply != "echo third resumed=" {
		t.Fatalf("the fork's agent was sent %q", reply)
	}
	// A fork of the fork has a session of its own, not the one this was forked from.
	out, err := forkEvents(evs.Events, evs.Events[len(evs.Events)-1].Seq)
	if err != nil || slices.ContainsFunc(out, func(e *inabav1.Event) bool { return e.GetForked() != nil }) {
		t.Fatalf("forkEvents kept the fork's mark: %v", err)
	}
}

// An agent that marks no fork points keeps the session the fork started with, as before there were any.
func TestForkOfAnAgentWithoutCursorsKeepsItsSession(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	ctx := Trusted(context.Background())
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	h.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "first"})
	settle(t, h, th.Id)
	evs, _ := h.ListEvents(ctx, &inabav1.ListEventsRequest{ThreadId: th.Id})
	fork, err := h.ForkThread(ctx, &inabav1.ForkThreadRequest{ThreadId: th.Id, Seq: evs.Events[len(evs.Events)-1].Seq})
	if err != nil || fork.ForkFrom != nil || fork.NativeSessionId != "native-1" || !fork.Rewound {
		t.Fatalf("fork: %v forks from %v, session %q, rewound %v", err, fork.GetForkFrom(), fork.GetNativeSessionId(), fork.GetRewound())
	}
}
