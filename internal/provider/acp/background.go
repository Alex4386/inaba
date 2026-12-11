package acp

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// Claude Code runs a command or a subagent in the background when asked: the tool call ends at once,
// and the agent is told when the task does, by a notification that starts a turn of its own. ACP says
// nothing of either, so the thread looked done while its agent waited on the task. The tool call says
// it started one; the session's transcript says when it ended.
//
// shortcut: Claude Code's own transcript, read as it is today; a change there leaves a task shown as
// waited on until the session closes, rather than failing anything.

// How often the transcript is read for tasks that ended, while any are waited on.
var backgroundPoll = 2 * time.Second

// claudeTask is the id Claude Code gave the task a tool call started in the background, from its _meta,
// and whether that is a workflow; "" for any other call.
func claudeTask(meta map[string]json.RawMessage) (id string, workflow bool) {
	var cc struct {
		ToolResponse struct {
			BackgroundTaskID string `json:"backgroundTaskId"`
			Status           string `json:"status"`
			TaskID           string `json:"taskId"`
			TaskType         string `json:"taskType"`
		} `json:"toolResponse"`
	}
	if raw, ok := meta["claudeCode"]; !ok || json.Unmarshal(raw, &cc) != nil {
		return "", false
	}
	r := cc.ToolResponse
	switch {
	case r.BackgroundTaskID != "":
		return r.BackgroundTaskID, false
	case r.Status == "async_launched":
		return r.TaskID, r.TaskType == "local_workflow"
	}
	return "", false
}

// backgroundTask is the id of the task a Claude Code tool call started in the background, from its
// _meta, or "" for any other call. A workflow's is left out: its agents are shown instead.
func backgroundTask(meta map[string]json.RawMessage) string {
	if id, workflow := claudeTask(meta); !workflow {
		return id
	}
	return ""
}

// StopTaskPrompt asks the agent to stop a task with its own tool, TaskStop, by the id Claude Code gave it.
//
// shortcut: the agent stops it in a turn, behind the one running, and not at all when it cannot run (a usage
// limit). Claude Code's own stop_task reaches a task at once, but the adapter offers it only to a JetBrains AIR
// client (_session/async_task/stop, commands and workflows), or to one on the subagents RFD
// (session/cancel on a subagent's child session); both change how the adapter talks to inaba elsewhere. Over
// ACP v2, which is on that RFD, a session stops tasks itself (session2.StopTask); this is for v1.
func (s *session) StopTaskPrompt(callID, what string) string {
	s.mu.Lock()
	task := s.tasks[callID]
	s.mu.Unlock()
	if task == "" {
		return ""
	}
	return "inaba: the person asked to stop the background task " + task + " (" + what + "). Stop it now with TaskStop (task_id " + task + "), and do nothing else."
}

// describe is what a tool call is for, as its input's description says, for what a task waits on.
func describe(raw json.RawMessage) string {
	var in struct {
		Description string `json:"description"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return ""
	}
	return strings.TrimSpace(in.Description)
}

// startBackground marks the call as waited on, with what it is for, and watches the transcript for its end.
func (s *session) startBackground(callID, what string) {
	s.mu.Lock()
	if s.background == nil {
		s.background = map[string]bool{}
	}
	if s.background[callID] {
		s.mu.Unlock()
		return
	}
	s.background[callID] = true
	watch := !s.watchingTranscript
	s.watchingTranscript = true
	s.mu.Unlock()
	s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: callID, Background: &what}}})
	if watch {
		go s.watchTranscript()
	}
}

// notified is a task's end as the transcript tells the agent of it: the tool call that started it.
var notified = regexp.MustCompile(`<task-notification>[\s\S]*?<tool-use-id>([^<]+)</tool-use-id>`)

// watchTranscript reads what the session's transcript adds, ending the tasks it says ended, until none
// is waited on or the session closes.
func (s *session) watchTranscript() {
	path := transcriptOf(string(s.id))
	// From where it is now: a task just started ends after this.
	var at int64
	if fi, err := os.Stat(path); err == nil {
		at = fi.Size()
	}
	tick := time.NewTicker(backgroundPoll)
	defer tick.Stop()
	for {
		select {
		case <-s.closed:
			// The tasks ran in the session's process, which is gone: none is waited on any more.
			s.mu.Lock()
			left := s.background
			s.background, s.watchingTranscript = nil, false
			s.mu.Unlock()
			for id := range left {
				none := ""
				s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Background: &none}}})
			}
			return
		case <-tick.C:
		}
		if path == "" {
			path = transcriptOf(string(s.id))
		}
		var ended []string
		at, ended = readNotified(path, at)
		s.mu.Lock()
		var done []string
		for _, id := range ended {
			if s.background[id] {
				delete(s.background, id)
				done = append(done, id)
			}
		}
		// Given up under the same lock a new task looks at, so one started now is not left unwatched.
		over := len(s.background) == 0
		if over {
			s.watchingTranscript = false
		}
		s.mu.Unlock()
		for _, id := range done {
			none := ""
			s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Background: &none}}})
		}
		if over {
			return
		}
	}
}

// readNotified reads the transcript's whole lines past at, returning where it got to and the tool calls
// whose tasks they say ended.
func readNotified(path string, at int64) (int64, []string) {
	f, err := os.Open(path)
	if err != nil {
		return at, nil
	}
	defer f.Close()
	if _, err := f.Seek(at, io.SeekStart); err != nil {
		return at, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil {
		return at, nil
	}
	// A line still being written is read next time, whole.
	end := strings.LastIndexByte(string(data), '\n') + 1
	var ids []string
	for _, line := range strings.Split(string(data[:end]), "\n") {
		if !strings.Contains(line, "task-notification") {
			continue
		}
		var entry struct {
			Type    string `json:"type"`
			Content string `json:"content"`
		}
		if json.Unmarshal([]byte(line), &entry) != nil || entry.Type != "queue-operation" {
			continue
		}
		for _, m := range notified.FindAllStringSubmatch(entry.Content, -1) {
			ids = append(ids, strings.TrimSpace(m[1]))
		}
	}
	return at + int64(end), ids
}

// transcriptOf is where Claude Code keeps the session's transcript, or "" while there is none: under its
// projects folder, in the one for the session's folder, which the session's id alone finds.
func transcriptOf(sessionID string) string {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\*?[`) {
		return ""
	}
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	found, _ := filepath.Glob(filepath.Join(dir, "projects", "*", sessionID+".jsonl"))
	if len(found) == 0 {
		return ""
	}
	return found[0]
}
