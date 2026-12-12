package acp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A workflow is found from the session's transcript alone, with no word of it in ACP: its agents are sent as
// updates of the call that launched it, and read on request with their steps. A launch of a call the session
// never made (another session's, or one from before it opened) is left alone.
func TestWorkflowIsFoundFromTheTranscript(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "projects", "-w")
	run := filepath.Join(project, "s", "subagents", "workflows", "wf_1")
	if err := os.MkdirAll(run, 0o700); err != nil {
		t.Fatal(err)
	}
	launch := func(call, runID string) string {
		return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + call + `"}]},"toolUseResult":{"status":"async_launched","taskId":"t-` + call + `","taskType":"local_workflow","runId":"` + runID + `","workflowName":"review"}}` + "\n"
	}
	os.WriteFile(filepath.Join(project, "s.jsonl"), []byte(launch("other", "wf_1")+launch("w", "wf_1")), 0o600)
	os.WriteFile(filepath.Join(run, "journal.jsonl"), []byte(`{"type":"started","agentId":"a1","label":"look"}`+"\n"), 0o600)
	os.WriteFile(filepath.Join(run, "agent-a1.jsonl"), []byte(`{"type":"assistant","message":{"content":[{"type":"text","text":"looking"}]}}`+"\n"), 0o600)

	rec := &recorder{notify: make(chan struct{}, 1)}
	s := &session{id: "s", emit: rec.emit, watching: map[string]bool{}, closed: make(chan struct{}), nudged: make(chan struct{}, 1)}
	t.Cleanup(func() { close(s.closed) })
	go s.watchTranscript(root)
	s.seeCall("w", "Workflow")

	rec.waitFor(t, func(e *inabav1.Event) bool {
		c := e.GetToolCall()
		return c.GetId() == "w" && len(c.Agents) == 1 && c.Agents[0].Label == "look"
	})
	if ask := s.StopTaskPrompt("w", "review"); ask == "" {
		t.Error("the workflow cannot be stopped by its task")
	}
	groups, _ := s.AgentGroups(context.Background())
	if len(groups) != 2 || groups[0].ToolCallId != "other" || groups[1].ToolCallId != "w" || groups[1].Title != "review" || groups[1].Kind != inabav1.AgentGroup_KIND_WORKFLOW {
		t.Fatalf("groups %v", groups)
	}
	if steps, err := s.AgentSteps(context.Background(), "w", "a1"); err != nil || len(steps) != 1 || steps[0].Text != "looking" {
		t.Fatalf("steps %v %v", steps, err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for _, e := range rec.events {
		if e.GetToolCall().GetId() == "other" {
			t.Fatalf("another call's launch was taken up: %v", e)
		}
	}
}

// A call that resumes a workflow writes on in the run folder of the call before: the earlier call's watch ends with
// the agents its run had, stopped, so what the later run starts is listed running once, under the later call.
func TestAResumedWorkflowRunsUnderItsLastCall(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "projects", "-w")
	run := filepath.Join(project, "s", "subagents", "workflows", "wf_1")
	if err := os.MkdirAll(run, 0o700); err != nil {
		t.Fatal(err)
	}
	launch := func(call, at string) string {
		return `{"type":"user","timestamp":"2026-12-12T` + at + `:00Z","message":{"content":[{"type":"tool_result","tool_use_id":"` + call + `"}]},"toolUseResult":{"status":"async_launched","taskId":"t-` + call + `","taskType":"local_workflow","runId":"wf_1"}}` + "\n"
	}
	os.WriteFile(filepath.Join(project, "s.jsonl"), []byte(launch("w1", "10:00")+launch("w2", "10:30")), 0o600)
	os.WriteFile(filepath.Join(run, "journal.jsonl"), []byte(`{"type":"started","key":"v2:a","agentId":"a1","label":"fix:2"}`+"\n"+
		`{"type":"started","key":"v2:b","agentId":"a2","label":"fix:3"}`+"\n"), 0o600)
	os.WriteFile(filepath.Join(run, "agent-a1.jsonl"), []byte(`{"type":"user","timestamp":"2026-12-12T10:05:00Z","message":{"content":"go"}}`+"\n"), 0o600)
	os.WriteFile(filepath.Join(run, "agent-a2.jsonl"), []byte(`{"type":"user","timestamp":"2026-12-12T10:40:00Z","message":{"content":"go"}}`+"\n"), 0o600)

	rec := &recorder{notify: make(chan struct{}, 1)}
	s := &session{id: "s", emit: rec.emit, watching: map[string]bool{}, closed: make(chan struct{}), nudged: make(chan struct{}, 1)}
	t.Cleanup(func() { close(s.closed) })
	go s.watchTranscript(root)
	s.seeCall("w1", "Workflow")
	s.seeCall("w2", "Workflow")

	rec.waitFor(t, func(e *inabav1.Event) bool {
		c := e.GetToolCall()
		return c.GetId() == "w1" && len(c.Agents) == 1 && c.Agents[0].Id == "a1" && c.Agents[0].Stopped
	})
	rec.waitFor(t, func(e *inabav1.Event) bool {
		c := e.GetToolCall()
		return c.GetId() == "w2" && len(c.Agents) == 2 && c.Agents[1].Id == "a2" && !c.Agents[1].Stopped
	})
	groups, _ := s.AgentGroups(context.Background())
	running := 0
	for _, g := range groups {
		for _, a := range g.Agents {
			if a.Id == "a2" && !a.Stopped {
				running++
			}
		}
	}
	if running != 1 {
		t.Fatalf("fix:3 runs %d times: %v", running, groups)
	}
}
