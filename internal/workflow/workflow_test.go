package workflow

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAgents(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "journal.jsonl", `{"type":"launched"}
{"type":"started","agentId":"a1","label":"accuracy","phase":"Review"}
{"type":"started","agentId":"a2","label":"missing","phase":"Review"}
{"type":"started","agentId":"../x","label":"sneaky","phase":"Review"}
not json
{"type":"result","agentId":"a1","result":{"summary":"two\n  names differ"}}
`)
	write(t, dir, "agent-a2.jsonl", `{"type":"assistant","timestamp":"2026-11-26T14:37:05.5Z","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"README.md"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result"}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"hm"},{"type":"tool_use","name":"Bash","input":{"command":"go   test ./..."}}]}}
{"type":"user","message":{"content":"tool output"}}
`)
	agents := Agents(dir, time.Time{})
	if len(agents) != 3 {
		t.Fatalf("agents = %v", agents)
	}
	if a := agents[0]; a.Label != "accuracy" || a.Phase != "Review" || !a.Done || a.Result != "two names differ" || a.Activity != "" {
		t.Errorf("done agent = %v", a)
	}
	if a := agents[1]; a.Done || a.Activity != "Bash: go test ./..." {
		t.Errorf("running agent = %v", a)
	}
	if a := agents[2]; a.Activity != "" {
		t.Errorf("an agent id naming another folder was read: %v", a)
	}
	if got := agents[1].GetStartedAt().AsTime(); !got.Equal(time.Date(2026, 11, 26, 14, 37, 5, 5e8, time.UTC)) || agents[1].EndedAt != nil {
		t.Errorf("running agent's times = %v, %v", got, agents[1].EndedAt)
	}

	// Once nothing watches the workflow, the unfinished agent is stopped and the finished one left as it was.
	stopped := Stop(dir, agents)
	if a := stopped[1]; !a.Stopped || a.Activity != "" || a.EndedAt == nil {
		t.Errorf("stopped agent = %v", a)
	}
	if stopped[0] != agents[0] || agents[1].Stopped {
		t.Error("Stop changed a finished agent or the agents it was given")
	}
	if Agents(filepath.Join(dir, "missing"), time.Time{}) != nil {
		t.Error("a folder without a journal has agents")
	}
}

func TestTranscript(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "agent-a1.jsonl", `{"type":"user","message":{"role":"user","content":"[Workflow harness — user request] The harness relays the user request:\n  review it"}}
{"type":"user","message":{"role":"user","content":"[Workflow harness — computed task] Notice. The computed task text follows:\n  Read README.md.\n  Do not edit."}}
{"type":"attachment","message":{"content":"ignored"}}
{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hidden"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"cat README.md","description":"Read the README"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"# lepson"}]}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"/nope"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"no such file","is_error":true}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"Looks fine."},{"type":"tool_use","id":"t3","name":"StructuredOutput","input":{"summary":"README is accurate"}}]}}
`)
	steps, err := Transcript(dir, "a1")
	if err != nil {
		t.Fatal(err)
	}
	type step struct{ kind, text, tool, input, output string }
	want := []step{
		{"prompt", "Read README.md.\nDo not edit.", "", "", ""},
		{"tool", "", "Bash", "Read the README", "# lepson"},
		{"tool", "", "Read", "/nope", "no such file"},
		{"text", "Looks fine.", "", "", ""},
		{"text", "README is accurate", "", "", ""},
	}
	if len(steps) != len(want) {
		t.Fatalf("steps = %v", steps)
	}
	for i, s := range steps {
		if got := (step{s.Kind, s.Text, s.Tool, s.Input, s.Output}); got != want[i] {
			t.Errorf("step %d = %+v, want %+v", i, got, want[i])
		}
	}
	if !steps[2].Failed || steps[1].Failed {
		t.Error("only the failed tool call is marked failed")
	}
	if _, err := Transcript(dir, "../a1"); err == nil {
		t.Error("an agent id naming another folder was read")
	}
}

// A line past the limit is skipped, and the lines after it are still read.
func TestOverlongLinesAreSkipped(t *testing.T) {
	var got []string
	err := eachLine(strings.NewReader("ab\n"+strings.Repeat("x", 200<<10)+"\ncd\nlast"), 10, func(l []byte) { got = append(got, string(l)) })
	if err != nil || strings.Join(got, "|") != "ab\n|cd\n|last" {
		t.Fatalf("lines %q, %v", got, err)
	}

	dir := t.TempDir()
	long := `{"type":"result","agentId":"a1","result":"` + strings.Repeat("x", 5<<20) + `"}`
	write(t, dir, "journal.jsonl", `{"type":"started","agentId":"a1"}`+"\n"+long+"\n"+`{"type":"started","agentId":"a2"}`+"\n")
	if agents := Agents(dir, time.Time{}); len(agents) != 2 || agents[1].Id != "a2" {
		t.Fatalf("agents after a long line = %v", agents)
	}
	huge := `{"type":"user","message":{"content":"` + strings.Repeat("x", 17<<20) + `"}}`
	write(t, dir, "agent-a1.jsonl", huge+"\n"+`{"type":"assistant","message":{"content":[{"type":"text","text":"after"}]}}`+"\n")
	if steps, err := Transcript(dir, "a1"); err != nil || len(steps) != 1 || steps[0].Text != "after" {
		t.Fatalf("transcript after a long line = %v, %v", steps, err)
	}
}

// An agent the model's API refused, or one interrupted, is not running, though the journal has no
// result for it: what its transcript ends with says so, and why.
func TestAnAgentThatEndedWithoutAResultIsStopped(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "journal.jsonl", strings.Join([]string{
		`{"type":"started","agentId":"a1","label":"review","phase":"Review"}`,
		`{"type":"started","agentId":"a2","label":"unify","phase":"Unify"}`,
		`{"type":"started","agentId":"a3","label":"translate","phase":"Translate"}`,
	}, "\n"))
	write(t, dir, "agent-a1.jsonl", strings.Join([]string{
		`{"type":"user","timestamp":"2026-12-01T05:00:00Z","message":{"content":"Review it"}}`,
		`{"type":"assistant","isApiErrorMessage":true,"error":"rate_limit","message":{"content":[{"type":"text","text":"You've hit your 5-hour limit · resets 2:30pm"}]}}`,
	}, "\n"))
	write(t, dir, "agent-a2.jsonl", strings.Join([]string{
		`{"type":"user","timestamp":"2026-12-01T05:00:00Z","message":{"content":"Unify it"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		`{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`,
	}, "\n"))
	write(t, dir, "agent-a3.jsonl", strings.Join([]string{
		`{"type":"user","timestamp":"2026-12-01T05:00:00Z","message":{"content":"Translate it"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/a.swift"}}]}}`,
	}, "\n"))
	got := Agents(dir, time.Time{})
	if len(got) != 3 {
		t.Fatalf("%d agents", len(got))
	}
	if a := got[0]; !a.Stopped || a.Done || a.Error != "You've hit your 5-hour limit · resets 2:30pm" || a.EndedAt == nil || a.Activity != "" {
		t.Fatalf("refused: %+v", a)
	}
	if a := got[1]; !a.Stopped || a.Error != "Interrupted" || a.EndedAt == nil {
		t.Fatalf("interrupted: %+v", a)
	}
	// Still at work: running, with what it does now.
	if a := got[2]; a.Stopped || a.Error != "" || a.Activity != "Read: /a.swift" {
		t.Fatalf("running: %+v", a)
	}
}

// A run resumed after its session ended starts again, under the same key, a step whose agent died unfinished: the
// two are one agent, the later one, timed by what both ran and not the time between, when nothing ran it.
func TestAnAgentStartedAgainOnResumeIsOne(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "journal.jsonl", `{"type":"launched"}
{"type":"started","key":"v2:a","agentId":"a1","label":"impl:7","phase":"Implement"}
{"type":"started","key":"v2:b","agentId":"a2","label":"impl:8","phase":"Implement"}
{"type":"result","key":"v2:b","agentId":"a2","result":"ok"}
{"type":"started","key":"v2:a","agentId":"a3","label":"impl:7","phase":"Implement"}
{"type":"started","key":"v2:b","agentId":"a4","label":"impl:8","phase":"Implement"}
`)
	entry := func(at string) string {
		return `{"type":"assistant","timestamp":"` + at + `","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"make"}}]}}` + "\n"
	}
	write(t, dir, "agent-a1.jsonl", entry("2026-12-11T10:00:00Z"))
	write(t, dir, "agent-a2.jsonl", entry("2026-12-11T10:00:00Z"))
	write(t, dir, "agent-a3.jsonl", entry("2026-12-11T13:00:00Z"))
	write(t, dir, "agent-a4.jsonl", entry("2026-12-11T13:00:00Z"))
	// The first try ran two hours; then nothing ran it for an hour.
	died := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(dir, "agent-a1.jsonl"), died, died); err != nil {
		t.Fatal(err)
	}
	agents := Agents(dir, time.Time{})
	if len(agents) != 3 {
		t.Fatalf("agents = %v", agents)
	}
	a := agents[0]
	if a.Id != "a3" || a.Label != "impl:7" || a.Done || a.Stopped || a.Activity != "Bash: make" {
		t.Errorf("taken over = %v", a)
	}
	if got := a.StartedAt.AsTime(); !got.Equal(time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("started %v, want two hours before 13:00", got)
	}
	// Its conversation is both tries', the first first.
	steps, err := Transcript(dir, "a3")
	if err != nil || len(steps) != 2 {
		t.Errorf("steps = %v, %v", steps, err)
	}
	// A finished step started again is not one: its agents stay apart.
	if agents[1].Id != "a2" || !agents[1].Done || agents[2].Id != "a4" {
		t.Errorf("a finished step's = %v, %v", agents[1], agents[2])
	}
}

// An agent's transcript may open with messages of the conversation that started it, hours older: the agent began at
// its own task, not at those.
func TestAnAgentBeganAtItsTask(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "journal.jsonl", `{"type":"started","key":"v2:a","agentId":"a1","label":"speed:code"}`+"\n")
	older := `{"type":"attachment","timestamp":"2026-12-23T00:39:01Z"}
{"type":"user","timestamp":"2026-12-23T05:28:50Z","message":{"content":"earlier"}}
`
	write(t, dir, "agent-a1.jsonl", older+`{"type":"user","timestamp":"2026-12-23T05:29:56Z","message":{"content":"the task"}}
{"type":"attachment","timestamp":"2026-12-23T05:29:57Z"}
{"type":"assistant","timestamp":"2026-12-23T05:30:05Z","message":{"content":[]}}
{"type":"user","timestamp":"2026-12-23T05:40:00Z","message":{"content":"a tool's result"}}
`)
	if got, want := Agents(dir, time.Time{})[0].StartedAt.AsTime(), time.Date(2026, 12, 23, 5, 29, 56, 0, time.UTC); !got.Equal(want) {
		t.Errorf("began %v, want %v", got, want)
	}
	write(t, dir, "agent-a1.jsonl", `{"type":"attachment","timestamp":"2026-12-23T00:39:01Z"}`+"\n")
	if got := Agents(dir, time.Time{})[0].StartedAt; got != nil {
		t.Errorf("began %v before it had a task", got.AsTime())
	}
}

// Right after a resume, before the resumed run starts a step again, the agent that died with the process before is
// stopped: it wrote nothing since this one began. One that wrote since runs.
func TestAnAgentQuietSinceTheProcessBeganIsStopped(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "journal.jsonl", `{"type":"launched"}
{"type":"started","key":"v2:a","agentId":"a1","label":"impl:7"}
{"type":"started","key":"v2:b","agentId":"a2","label":"impl:8"}
`)
	entry := `{"type":"assistant","timestamp":"2026-12-11T10:00:00Z","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"make"}}]}}` + "\n"
	write(t, dir, "agent-a1.jsonl", entry)
	write(t, dir, "agent-a2.jsonl", entry)
	began := time.Now().Add(-time.Minute)
	died := began.Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "agent-a1.jsonl"), died, died); err != nil {
		t.Fatal(err)
	}
	agents := Agents(dir, began)
	if a := agents[0]; !a.Stopped || a.Activity != "" || !a.EndedAt.AsTime().Equal(died) {
		t.Errorf("quiet since = %v", a)
	}
	if a := agents[1]; a.Stopped || a.Activity != "Bash: make" {
		t.Errorf("wrote since = %v", a)
	}
	if Agents(dir, time.Time{})[0].Stopped {
		t.Error("stopped with no process known")
	}
}

// A run resumed by a later call writes on in the same folder: the earlier call has the agents started before the
// later one launched, its unfinished step not taken over by the one started again after.
func TestAnEarlierCallOfAResumedRunHasItsOwnAgents(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "journal.jsonl", `{"type":"started","key":"v2:a","agentId":"a1","label":"find"}
{"type":"result","agentId":"a1","result":"found"}
{"type":"started","key":"v2:b","agentId":"a2","label":"fix:1"}
{"type":"started","key":"v2:b","agentId":"a3","label":"fix:1"}
{"type":"started","key":"v2:c","agentId":"a4","label":"fix:2"}
{"type":"started","key":"v2:d","agentId":"a5","label":"fix:3"}
`)
	for id, at := range map[string]string{"a1": "10:00", "a2": "10:10", "a3": "10:31", "a4": "10:40"} {
		write(t, dir, "agent-"+id+".jsonl", `{"type":"user","timestamp":"2026-12-12T`+at+`:00Z","message":{"content":"go"}}`+"\n")
	}
	ids := func(agents []*inabav1.WorkflowAgent) (out []string) {
		for _, a := range agents {
			out = append(out, a.Id)
		}
		return out
	}
	resumed := time.Date(2026, 12, 12, 10, 30, 0, 0, time.UTC)
	if got := AgentsUntil(dir, time.Time{}, resumed); !slices.Equal(ids(got), []string{"a1", "a2"}) || !got[0].Done || got[1].Done {
		t.Errorf("until the resume = %v", got)
	}
	if got := Agents(dir, time.Time{}); !slices.Equal(ids(got), []string{"a1", "a3", "a4", "a5"}) {
		t.Errorf("the last call's = %v", ids(got))
	}
}
