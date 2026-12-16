package workflow

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// The config folder is as the agent's process has it: the last CLAUDE_CONFIG_DIR given, its name in any case on
// Windows; empty is unset; relative is from the agent's folder; ~ is a name like any other, as Node takes it.
func TestRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cwd := filepath.FromSlash("/work/proj")
	abs := func(p string) string { return filepath.Join(home, filepath.FromSlash(p)) }
	for _, tc := range []struct {
		env  []string
		want string
	}{
		{nil, abs(".claude")},
		{[]string{"CLAUDE_CONFIG_DIR=" + abs("host"), "CLAUDE_CONFIG_DIR=" + abs("provider")}, abs("provider")},
		{[]string{"CLAUDE_CONFIG_DIR=" + abs("host"), "CLAUDE_CONFIG_DIR= "}, abs(".claude")},
		{[]string{"CLAUDE_CONFIG_DIR=cfg"}, filepath.Join(cwd, "cfg")},
		{[]string{"CLAUDE_CONFIG_DIR=~"}, filepath.Join(cwd, "~")},
	} {
		if got := Root(tc.env, cwd); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.env, got, tc.want)
		}
	}
	env := []string{"CLAUDE_CONFIG_DIR=a", "Claude_Config_Dir=b", "=C:=C:\\"}
	if got := envValue(env, "CLAUDE_CONFIG_DIR", true); got != "b" {
		t.Errorf("folded: %q", got)
	}
	if got := envValue(env, "CLAUDE_CONFIG_DIR", false); got != "a" {
		t.Errorf("exact: %q", got)
	}
}

// Only ids that cannot name another file are taken: no separator, dot, NTFS stream or overlong one.
func TestValidID(t *testing.T) {
	for id, want := range map[string]bool{
		"a19b740a6127f387e":                    true,
		"fc4dd561-241e-4ba3-87f3-cd7f3a90bc31": true,
		"s1":                                   true,
		"":                                     false,
		"..":                                   false,
		"x:y":                                  false,
		`a\b`:                                  false,
		"a/b":                                  false,
		"a.b":                                  false,
		strings.Repeat("a", 65):                false,
	} {
		if validID(id) != want {
			t.Errorf("%q: %v", id, !want)
		}
	}
	for run, want := range map[string]bool{"wf_354f6dab-8d2": true, "wf_": false, "x_1": false, "wf_../x": false, "wf_a:b": false} {
		if got := (Launch{Workflow: true, RunID: run, Folder: "f"}).RunDir() != ""; got != want {
			t.Errorf("run %q: %v", run, got)
		}
	}
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func appendTo(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(text)
	f.Close()
}

func result(call, launch string) string {
	return `{"type":"user","timestamp":"2026-12-01T10:00:00Z","message":{"content":[{"type":"tool_result","tool_use_id":"` + call + `"}]},"toolUseResult":` + launch + "}\n"
}

const sid = "fc4dd561-241e-4ba3-87f3-cd7f3a90bc31"

// A session's transcript is found whatever its project folder is called, under a root that would be a glob
// pattern; what it launched is read as it grows, a line still being written (CRLF or not) left for later; its
// workflows and subagents read as groups with their steps; and one whose files are gone (a fork's) left out.
func TestIndex(t *testing.T) {
	root := filepath.Join(t.TempDir(), "kim[dev]", ".claude")
	project := filepath.Join(root, "projects", "C--Users-me-proj")
	folder := filepath.Join(project, sid)
	main := filepath.Join(project, sid+".jsonl")
	put(t, filepath.Join(root, "projects", "other", "x.jsonl"), "")
	put(t, main, result("toolu_wf", `{"status":"async_launched","taskId":"wq1","taskType":"local_workflow","runId":"wf_1","workflowName":"review"}`)+
		result("toolu_bash", `{"stdout":"","backgroundTaskId":"b2"}`)+
		result("toolu_plain", `"just text"`)+
		result("toolu_gone", `{"status":"async_launched","taskId":"wq2","taskType":"local_workflow","runId":"wf_gone"}`)+
		`{"type":"queue-operation","content":"<task-notification><tool-use-id>toolu_bash</tool-use-id></task-notification>"}`+"\r\n"+
		`{"type":"attachment","attachment":{"type":"queued_command","commandMode":"task-notification","prompt":"<task-notification>\n<tool-use-id>toolu_gone</tool-use-id>\n<status>killed</status>\n</task-notification>"}}`+"\n"+
		`{"type":"attachment","attachment":{"type":"edited_text_file","prompt":"<task-notification><tool-use-id>toolu_wf</tool-use-id></task-notification>"}}`+"\n"+
		`{"type":"user","origin":{"kind":"task-notification"},"message":{"role":"user","content":"<task-notification>\n<tool-use-id>toolu_plain</tool-use-id>\n<status>failed</status>\n</task-notification>"}}`+"\n"+
		`{"type":"user","message":{"role":"user","content":"look: <task-notification><tool-use-id>toolu_wf</tool-use-id></task-notification>"}}`+"\n"+
		result("toolu_agent", `{"isAsync":true,"status":"async_launched","agentId":"a9"}`)[:40])
	run := filepath.Join(folder, "subagents", "workflows", "wf_1")
	put(t, filepath.Join(run, "journal.jsonl"), `{"type":"started","agentId":"a1","label":"look"}`+"\n"+`{"type":"result","agentId":"a1","result":"fine"}`+"\n")
	put(t, filepath.Join(run, "agent-a1.jsonl"), `{"type":"assistant","message":{"content":[{"type":"text","text":"looking"}]}}`+"\n")
	subagents := filepath.Join(folder, "subagents")
	put(t, filepath.Join(subagents, "agent-a9.meta.json"), `{"toolUseId":"toolu_agent","description":"Find callers","finished":false}`)
	put(t, filepath.Join(subagents, "agent-a9.jsonl"), `{"type":"user","message":{"content":"find them"}}`+"\n"+`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Grep","input":{"pattern":"f("}}]}}`+"\n")
	put(t, filepath.Join(subagents, "agent-nofile.meta.json"), `{"toolUseId":"toolu_x","finished":true}`)

	x := NewIndex(root, sid)
	if NewIndex(root, "../x") != nil || NewIndex("", sid) != nil {
		t.Fatal("an index of no session")
	}
	if l, _ := x.Read(false); l != nil || x.Found() {
		t.Fatal("found without looking")
	}
	launched, ended := x.Read(true)
	var calls []string
	for _, l := range launched {
		calls = append(calls, l.CallID+"="+l.TaskID)
	}
	if strings.Join(calls, ",") != "toolu_wf=wq1,toolu_bash=b2,toolu_gone=wq2" || !slices.Equal(ended, []string{"toolu_bash", "toolu_gone", "toolu_plain"}) {
		t.Fatalf("launched %v, ended %v", calls, ended)
	}
	if l, ok := x.Launch("toolu_wf"); !ok || l.RunDir() != run || l.Name != "review" {
		t.Fatalf("workflow %+v", l)
	}
	appendTo(t, main, result("toolu_agent", `{"isAsync":true,"status":"async_launched","agentId":"a9"}`)[40:])
	if launched, _ = x.Read(true); len(launched) != 1 || launched[0].AgentID != "a9" || launched[0].TaskID != "a9" || launched[0].Folder != folder {
		t.Fatalf("the rest of the line: %+v", launched)
	}

	runs := func(call string) bool { return call == "toolu_agent" }
	groups := x.Groups(nil, runs, time.Time{})
	var got []string
	for _, g := range groups {
		line := g.ToolCallId + ":" + g.Kind.String() + ":" + g.Title
		for _, a := range g.Agents {
			line += ":" + a.Id + "/" + a.Label + "/" + a.Activity
			if a.Done {
				line += "/done"
			}
			if a.Stopped {
				line += "/stopped"
			}
		}
		got = append(got, line)
	}
	want := []string{"toolu_wf:KIND_WORKFLOW:review:a1/look//done", "toolu_agent:KIND_SUBAGENT:Find callers:a9/Find callers/Grep: f("}
	if !slices.Equal(got, want) {
		t.Fatalf("groups\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if g := x.Groups(nil, nil, time.Time{}); !g[1].Agents[0].Stopped || !g[1].Done {
		t.Errorf("a closed session's subagent runs: %v", g[1])
	}
	live := []*inabav1.WorkflowAgent{{Id: "a1", Label: "live"}}
	if g := x.Groups(map[string][]*inabav1.WorkflowAgent{"toolu_wf": live}, nil, time.Time{}); g[0].Agents[0].Label != "live" || g[0].Done {
		t.Errorf("a watched workflow's agents are not as watched: %v", g[0])
	}
	// Just launched, its watch not yet read it: an agent that started runs, not stopped.
	appendTo(t, filepath.Join(run, "journal.jsonl"), `{"type":"started","agentId":"a3","label":"new"}`+"\n")
	put(t, filepath.Join(run, "agent-a3.jsonl"), `{"type":"user","message":{"content":"go"}}`+"\n")
	if g := x.Groups(nil, func(call string) bool { return call == "toolu_wf" }, time.Time{}); g[0].Done || g[0].Agents[1].Stopped || g[0].Agents[1].EndedAt != nil {
		t.Errorf("a just-launched workflow shows done: %v", g[0])
	}
	if g := x.Groups(nil, nil, time.Time{}); !g[0].Done || !g[0].Agents[1].Stopped {
		t.Errorf("a closed session's workflow runs: %v", g[0])
	}

	if steps, err := x.Steps("toolu_wf", "a1"); err != nil || len(steps) != 1 || steps[0].Text != "looking" {
		t.Fatalf("workflow agent steps %v %v", steps, err)
	}
	for _, call := range []string{"toolu_agent", "a9"} {
		if steps, err := x.Steps(call, "a9"); err != nil || len(steps) != 2 || steps[0].Text != "find them" || steps[1].Tool != "Grep" || steps[1].ToolKind != "search" {
			t.Fatalf("subagent steps by %s: %v %v", call, steps, err)
		}
	}
	for _, bad := range [][2]string{{"toolu_wf", "a2"}, {"toolu_wf", "../a1"}, {"toolu_wf", "a1:x"}, {"toolu_bash", "a1"}, {"toolu_x", "a9"}} {
		if _, err := x.Steps(bad[0], bad[1]); err == nil {
			t.Errorf("%v read", bad)
		}
	}
	if groups, err := x.AgentGroups(context.Background()); err != nil || len(groups) != 2 {
		t.Errorf("as a reader: %v %v", groups, err)
	}
}

// After /clear the conversation goes on under a new session id the adapter does not say: what it launches is
// found in the other transcripts of the project folder written since the session began, and read from that
// session's folder; older ones are not read.
func TestIndexFollowsAClear(t *testing.T) {
	othersEvery = 0
	t.Cleanup(func() { othersEvery = 20 * time.Second })
	root := t.TempDir()
	project := filepath.Join(root, "projects", "-p")
	put(t, filepath.Join(project, sid+".jsonl"), `{"type":"user","timestamp":"2026-12-01T10:00:00Z","message":{"content":"hi"}}`+"\n")
	old := filepath.Join(project, "old.jsonl")
	put(t, old, result("toolu_old", `{"status":"async_launched","taskType":"local_workflow","runId":"wf_old"}`))
	past := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	os.Chtimes(old, past, past)
	put(t, filepath.Join(project, "next.jsonl"), result("toolu_after", `{"status":"async_launched","taskId":"w2","taskType":"local_workflow","runId":"wf_2"}`))
	run := filepath.Join(project, "next", "subagents", "workflows", "wf_2")
	put(t, filepath.Join(run, "journal.jsonl"), `{"type":"started","agentId":"b1","label":"after"}`+"\n")
	put(t, filepath.Join(run, "agent-b1.jsonl"), `{"type":"assistant","message":{"content":[{"type":"text","text":"later"}]}}`+"\n")
	put(t, filepath.Join(project, "old", "subagents", "workflows", "wf_old", "journal.jsonl"), `{"type":"started","agentId":"c1"}`+"\n")

	x := NewIndex(root, sid)
	launched, _ := x.Read(true)
	if len(launched) != 1 || launched[0].CallID != "toolu_after" || launched[0].RunDir() != run {
		t.Fatalf("launched %+v", launched)
	}
	if g := x.Groups(nil, nil, time.Time{}); len(g) != 1 || g[0].ToolCallId != "toolu_after" || g[0].Agents[0].Id != "b1" {
		t.Fatalf("groups %v", g)
	}
	if steps, err := x.Steps("toolu_after", "b1"); err != nil || steps[0].Text != "later" {
		t.Fatalf("steps %v %v", steps, err)
	}
}

// A config folder that is not there, as a Windows host's whose agent runs in WSL, gives nothing, and no error.
func TestIndexWithoutRoot(t *testing.T) {
	x := NewIndex(filepath.Join(t.TempDir(), "none"), sid)
	if l, e := x.Read(true); l != nil || e != nil || x.Found() {
		t.Fatal("read from nothing")
	}
	if g, err := x.AgentGroups(context.Background()); g != nil || err != nil {
		t.Fatalf("groups %v %v", g, err)
	}
}

// A workflow resumed by a later call writes on in the same run folder: each call has the run as it stood until the
// next launched, its unfinished agents stopped, running or not; the last has the rest.
func TestEachCallOfAResumedRunHasItsOwnAgents(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "projects", "-p")
	main := filepath.Join(project, sid+".jsonl")
	launch := `{"status":"async_launched","taskType":"local_workflow","runId":"wf_r"}`
	put(t, main, result("toolu_1", launch)+strings.Replace(result("toolu_2", launch), "10:00:00Z", "10:30:00Z", 1))
	run := filepath.Join(project, sid, "subagents", "workflows", "wf_r")
	put(t, filepath.Join(run, "journal.jsonl"), `{"type":"started","key":"v2:a","agentId":"a1","label":"fix:2"}`+"\n"+
		`{"type":"started","key":"v2:b","agentId":"a2","label":"fix:3"}`+"\n")
	put(t, filepath.Join(run, "agent-a1.jsonl"), `{"type":"user","timestamp":"2026-12-01T10:05:00Z","message":{"content":"go"}}`+"\n")
	put(t, filepath.Join(run, "agent-a2.jsonl"), `{"type":"user","timestamp":"2026-12-01T10:40:00Z","message":{"content":"go"}}`+"\n")

	x := NewIndex(root, sid)
	x.Read(true)
	if at := x.Resumed("toolu_1"); !at.Equal(time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)) || !x.Resumed("toolu_2").IsZero() {
		t.Fatalf("resumed at %v, %v", at, x.Resumed("toolu_2"))
	}
	g := x.Groups(nil, func(string) bool { return true }, time.Time{})
	if len(g) != 2 || len(g[0].Agents) != 1 || g[0].Agents[0].Id != "a1" || !g[0].Agents[0].Stopped || !g[0].Done {
		t.Fatalf("the earlier call's = %v", g)
	}
	if a := g[1].Agents; len(a) != 2 || a[0].Stopped || a[1].Id != "a2" || a[1].Stopped {
		t.Fatalf("the later call's = %v", a)
	}
}

// A transcript that continues another session (a compaction or a resume, which say so in a derived-from entry) may
// be written by a process that keeps that session's folder: a run, and a subagent started since the transcript
// began, are found there, a run even when its folder comes only after its launch is read; the other session's
// older subagents are not this one's, and an id that is not one is not followed.
func TestIndexFollowsTheSessionItContinues(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "projects", "-p")
	put(t, filepath.Join(project, sid+".jsonl"), `{"type":"ai-title","aiTitle":"t"}`+"\n"+
		`{"type":"derived-from","v":1,"sessions":[{"type":"claude_code_session","id":"orig","via":"resume"},{"type":"claude_code_session","id":"../x","via":"fork"}]}`+"\n"+
		`{"type":"system","subtype":"compact_boundary","timestamp":"2026-12-01T09:00:00Z"}`+"\n"+
		result("toolu_wf", `{"status":"async_launched","taskType":"local_workflow","runId":"wf_c"}`))
	orig := filepath.Join(project, "orig")
	subagents := filepath.Join(orig, "subagents")
	for id, at := range map[string]string{"old": "08:00", "new": "09:30"} {
		put(t, filepath.Join(subagents, "agent-"+id+".meta.json"), `{"toolUseId":"toolu_`+id+`","description":"`+id+`","finished":true}`)
		put(t, filepath.Join(subagents, "agent-"+id+".jsonl"), `{"type":"user","timestamp":"2026-12-01T`+at+`:00Z","message":{"content":"go"}}`+"\n")
	}

	x := NewIndex(root, sid)
	launched, _ := x.Read(true)
	own := filepath.Join(project, sid, "subagents", "workflows", "wf_c")
	if len(launched) != 1 || launched[0].RunDir() != own || !slices.Equal(launched[0].From, []string{orig}) {
		t.Fatalf("before its run is written: %+v", launched)
	}
	run := filepath.Join(subagents, "workflows", "wf_c")
	put(t, filepath.Join(run, "journal.jsonl"), `{"type":"started","agentId":"c1","label":"fix"}`+"\n")
	put(t, filepath.Join(run, "agent-c1.jsonl"), `{"type":"assistant","message":{"content":[{"type":"text","text":"on it"}]}}`+"\n")
	if l, _ := x.Launch("toolu_wf"); l.RunDir() != run {
		t.Fatalf("run in %s", l.RunDir())
	}
	var got []string
	for _, g := range x.Groups(nil, nil, time.Time{}) {
		got = append(got, g.ToolCallId+":"+g.Agents[0].Id)
	}
	if !slices.Equal(got, []string{"toolu_wf:c1", "toolu_new:new"}) {
		t.Fatalf("groups %v", got)
	}
	if steps, err := x.Steps("toolu_wf", "c1"); err != nil || steps[0].Text != "on it" {
		t.Fatalf("workflow steps %v %v", steps, err)
	}
	if _, err := x.Steps("toolu_new", "new"); err != nil {
		t.Fatalf("subagent steps: %v", err)
	}
}
