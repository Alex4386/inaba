package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A command or a subagent run in the background is a task to wait on; a workflow or a plain call is not.
func TestBackgroundTaskIsReadFromTheCall(t *testing.T) {
	for raw, want := range map[string]string{
		`{"toolResponse":{"backgroundTaskId":"bi7nkogpn","stdout":""}}`:                          "bi7nkogpn",
		`{"toolResponse":{"status":"async_launched","taskId":"a1","taskType":"local_agent"}}`:    "a1",
		`{"toolResponse":{"status":"async_launched","taskId":"w1","taskType":"local_workflow"}}`: "",
		`{"toolResponse":{"stdout":"done"}}`:                                                     "",
	} {
		if got := backgroundTask(map[string]json.RawMessage{"claudeCode": json.RawMessage(raw)}); got != want {
			t.Errorf("%s: task %q, want %q", raw, got, want)
		}
	}
}

// A workflow's task id is kept all the same, to stop the workflow by.
func TestWorkflowTaskIsKnown(t *testing.T) {
	meta := map[string]json.RawMessage{"claudeCode": json.RawMessage(`{"toolResponse":{"status":"async_launched","taskId":"w1","taskType":"local_workflow"}}`)}
	if id, workflow := claudeTask(meta); id != "w1" || !workflow {
		t.Fatalf("workflow task %q, %v", id, workflow)
	}
}

// The transcript's notifications of ended tasks are read once each, a line still being written left for later.
func TestEndedTasksAreReadFromTheTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	note := func(call string) string {
		b, _ := json.Marshal(map[string]string{"type": "queue-operation", "operation": "enqueue",
			"content": "<task-notification>\n<task-id>x</task-id>\n<tool-use-id>" + call + "</tool-use-id>\n<status>completed</status>\n</task-notification>"})
		return string(b) + "\n"
	}
	user, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]string{"content": "<task-notification><tool-use-id>quoted</tool-use-id>"}})
	if err := os.WriteFile(path, []byte(note("toolu_1")+string(user)+"\n"+note("toolu_2")[:20]), 0o600); err != nil {
		t.Fatal(err)
	}
	at, ended := readNotified(path, 0)
	if !slices.Equal(ended, []string{"toolu_1"}) {
		t.Fatalf("ended %q", ended)
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(note("toolu_2")[20:])
	f.Close()
	if _, ended = readNotified(path, at); !slices.Equal(ended, []string{"toolu_2"}) {
		t.Fatalf("then ended %q", ended)
	}
}
