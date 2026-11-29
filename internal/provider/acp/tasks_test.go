package acp

import (
	"io"
	"strings"
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A background command's messages are taken out of the agent's output and shown on the call
// that started it; the rest passes as it was, and a workflow's task is left to its watcher.
func TestBackgroundTasks(t *testing.T) {
	var got []*inabav1.ToolCall
	s := &session{emit: func(e *inabav1.Event) { got = append(got, e.GetToolCall()) }}
	other := `{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk"}}}` + "\n"
	in := other +
		`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"async_task_spawned","asyncTaskId":"b1","taskType":"local_bash","description":"Install the SDK","toolCallId":"call1"}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"async_task_spawned","asyncTaskId":"w1","taskType":"workflow","toolCallId":"call2"}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"async_task_state_update","asyncTaskId":"w1","state":"completed"}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"async_task_state_update","asyncTaskId":"b1","state":"completed","summary":"done"}}}` + "\n"
	out, err := io.ReadAll(s.tasksOut(strings.NewReader(in)))
	if err != nil || string(out) != other {
		t.Fatalf("passed on %q, %v", out, err)
	}
	if len(got) != 2 || got[0].Id != "call1" || len(got[0].Agents) != 1 || got[0].Agents[0].Done || !got[0].Agents[0].Command || got[0].Agents[0].Label != "Install the SDK" {
		t.Fatalf("started: %v", got)
	}
	if a := got[1].Agents[0]; got[1].Id != "call1" || !a.Done || a.Result != "done" || a.EndedAt == nil {
		t.Fatalf("finished: %v", got[1])
	}
}
