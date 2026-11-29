package acp

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"strings"

	sdk "github.com/coder/acp-go-sdk"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A command Claude Code sends to the background (run_in_background) goes on after its turn
// ends. Its adapter tells of such tasks to a client that asks, under the JetBrains AIR
// extension's asyncTasks, in session/update kinds the SDK does not know and would refuse.
// They are taken out of the agent's output here and shown like a workflow's agents, on the
// call that started them, so the thread shows as working while they run.

// airCapabilities asks the adapter for its background tasks; the rest of AIR it sends only adds _meta.
var airCapabilities = sdk.Meta{"jetbrains": json.RawMessage(`{"air":{"version":1,"capabilities":["asyncTasks"]}}`)}

var asyncTaskMark = []byte(`"sessionUpdate":"async_task_`)

type asyncTask struct {
	toolCallID string
	agent      *inabav1.WorkflowAgent
	// A workflow, whose agents watchWorkflow shows already.
	workflow bool
}

// tasksOut passes the agent's output on to the SDK, but for its updates, which it hands to onUpdate
// itself, one at a time and in order, before reading on. The SDK would queue them, at most 1024, and
// cut the agent off past that: a long session's replay, read from a file, comes faster than it
// decodes. Here a slow update holds the agent's writing back instead, and every update before an
// answer is handled before the SDK sees the answer, as it would have done.
func (s *session) tasksOut(r io.Reader) io.Reader {
	pr, pw := io.Pipe()
	go func() {
		br := bufio.NewReader(r)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 && !(bytes.Contains(line, asyncTaskMark) && s.onTask(line)) && !(bytes.Contains(line, suggestionsMark) && s.onSuggestions(line)) && !s.onUpdateLine(line) {
				if _, werr := pw.Write(line); werr != nil {
					return
				}
			}
			if err != nil {
				pw.CloseWithError(err)
				return
			}
		}
	}()
	return pr
}

var updateMark = []byte(`"session/update"`)

// The SDK has no type for prompt suggestions yet, so they are read here.
var suggestionsMark = []byte(`"sessionUpdate":"prompt_suggestions_update"`)

// onSuggestions passes on the prompts the agent suggests the person send next, and reports whether
// the line was those.
func (s *session) onSuggestions(line []byte) bool {
	var n struct {
		Method string `json:"method"`
		Params struct {
			Update struct {
				Kind        string `json:"sessionUpdate"`
				Suggestions []struct {
					Prompt []sdk.ContentBlock `json:"prompt"`
				} `json:"suggestions"`
			} `json:"update"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &n) != nil || n.Method != "session/update" || n.Params.Update.Kind != "prompt_suggestions_update" {
		return false
	}
	s.mu.Lock()
	replaying := s.replaying
	s.mu.Unlock()
	// What was suggested once, read back with an old session, is no suggestion now.
	if replaying {
		return true
	}
	ev := &inabav1.PromptSuggestions{}
	for _, sg := range n.Params.Update.Suggestions {
		var text strings.Builder
		for _, b := range sg.Prompt {
			if b.Text != nil {
				text.WriteString(b.Text.Text)
			}
		}
		if t := strings.TrimSpace(text.String()); t != "" {
			ev.Suggestions = append(ev.Suggestions, t)
		}
	}
	s.emit(&inabav1.Event{Payload: &inabav1.Event_PromptSuggestions{PromptSuggestions: ev}})
	return true
}

// onUpdateLine handles a line of the agent's that is a session update, and reports whether it was one.
// One the SDK does not know is left to it, as before.
func (s *session) onUpdateLine(line []byte) bool {
	if !bytes.Contains(line, updateMark) {
		return false
	}
	var n struct {
		ID     json.RawMessage         `json:"id"`
		Method string                  `json:"method"`
		Params sdk.SessionNotification `json:"params"`
	}
	if json.Unmarshal(line, &n) != nil || n.ID != nil || n.Method != "session/update" || n.Params.Validate() != nil {
		return false
	}
	s.onUpdate(n.Params.Update)
	return true
}

// onTask notes one message about a background task, and reports whether it was one.
func (s *session) onTask(line []byte) bool {
	var n struct {
		Method string `json:"method"`
		Params struct {
			Update struct {
				Kind        string `json:"sessionUpdate"`
				Type        string `json:"taskType"`
				ID          string `json:"asyncTaskId"`
				Name        string `json:"name"`
				Description string `json:"description"`
				ToolCallID  string `json:"toolCallId"`
				State       string `json:"state"`
				Summary     string `json:"summary"`
			} `json:"update"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &n) != nil || n.Method != "session/update" || n.Params.Update.ID == "" {
		return false
	}
	u := n.Params.Update
	s.mu.Lock()
	if s.replaying {
		s.mu.Unlock()
		return true
	}
	var t *asyncTask
	for _, have := range s.tasks {
		if have.agent.Id == u.ID {
			t = have
		}
	}
	if t == nil {
		t = &asyncTask{agent: &inabav1.WorkflowAgent{Id: u.ID, StartedAt: timestamppb.Now(), Command: true}, workflow: u.Type == "workflow"}
		s.tasks = append(s.tasks, t)
	}
	if t.workflow {
		s.mu.Unlock()
		return true
	}
	if u.ToolCallID != "" {
		t.toolCallID = u.ToolCallID
	}
	if label := cmp.Or(u.Description, u.Name); label != "" {
		t.agent.Label = label
	}
	switch u.State {
	case "completed", "failed":
		t.agent.Done, t.agent.Result, t.agent.EndedAt = true, u.Summary, timestamppb.Now()
	case "stopped":
		t.agent.Stopped, t.agent.EndedAt = true, timestamppb.Now()
	}
	ev := s.taskEvent(t.toolCallID)
	s.mu.Unlock()
	if ev != nil {
		s.emit(ev)
	}
	return true
}

// taskEvent is the call's background tasks as they stand, or nil without a call to show them on. s.mu is held.
func (s *session) taskEvent(toolCallID string) *inabav1.Event {
	if toolCallID == "" {
		return nil
	}
	var agents []*inabav1.WorkflowAgent
	for _, t := range s.tasks {
		if t.toolCallID == toolCallID && !t.workflow {
			agents = append(agents, proto.CloneOf(t.agent))
		}
	}
	return &inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: toolCallID, Agents: agents}}}
}

// stopTasks says the tasks still running stopped: closing the session ends them.
func (s *session) stopTasks() {
	s.mu.Lock()
	calls := map[string]bool{}
	for _, t := range s.tasks {
		if !t.workflow && !t.agent.Done && !t.agent.Stopped {
			t.agent.Stopped, t.agent.EndedAt = true, timestamppb.Now()
			calls[t.toolCallID] = true
		}
	}
	var evs []*inabav1.Event
	for id := range calls {
		if ev := s.taskEvent(id); ev != nil {
			evs = append(evs, ev)
		}
	}
	s.mu.Unlock()
	for _, ev := range evs {
		s.emit(ev)
	}
}
