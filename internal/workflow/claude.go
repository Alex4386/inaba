package workflow

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A Claude Code session keeps its files under its config folder: projects/<P>/<session>.jsonl is the
// transcript, and projects/<P>/<session>/ the session's folder, with subagents/agent-<id>.jsonl (and .meta.json)
// for each Agent-tool subagent and subagents/workflows/<runId>/ for each workflow. The transcript says what a
// tool call launched (its toolUseResult) and when a background task ended (a task-notification). No path is
// taken from what a file says: each is built from the config folder and ids checked against an allowlist.
//
// Files are opened, read and closed at each read, never held across polls, so Claude Code's own renames and
// deletes are not blocked. shortcut: on Windows os.Open does not share delete, so a rename Claude makes while a
// read is in flight can fail for that moment; use os.Root (which shares it) if that shows up.

// Root is the Claude Code config folder for an agent process run with env, as NAME=value, the last of a name
// winning, as exec takes it; cwd is the process's folder, which a relative CLAUDE_CONFIG_DIR is from. An empty
// value is unset, as Claude Code takes it; ~ is not expanded, as Node does not. "" when there is no home.
func Root(env []string, cwd string) string {
	dir := envValue(env, "CLAUDE_CONFIG_DIR", runtime.GOOS == "windows")
	if strings.TrimSpace(dir) == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		return filepath.Join(home, ".claude")
	}
	if !filepath.IsAbs(dir) && cwd != "" {
		dir = filepath.Join(cwd, dir)
	}
	return dir
}

// envValue is the last value env gives name; fold compares names regardless of case, as Windows does.
func envValue(env []string, name string, fold bool) string {
	value := ""
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok && (k == name || fold && strings.EqualFold(k, name)) {
			value = v
		}
	}
	return value
}

var (
	idPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	runPattern = regexp.MustCompile(`^wf_[A-Za-z0-9_-]{1,64}$`)
)

// validID keeps an id that names a file to letters, digits, _ and -: no separator, no dot, no ':' (an NTFS
// stream), and not too long.
func validID(id string) bool { return idPattern.MatchString(id) }

// Transcript is where Claude Code keeps the session's transcript under root, or "" while there is none: in
// whichever project folder holds it, so the session's folder (cwd) need not be spelt as Claude Code spells it.
// The folders are listed rather than globbed, as a root such as C:\Users\kim[dev] is not a pattern.
func transcriptOf(root, sid string) string {
	if root == "" || !validID(sid) {
		return ""
	}
	projects := filepath.Join(root, "projects")
	entries, err := os.ReadDir(projects)
	if err != nil {
		// Not there (another machine's agent, as through WSL, or none yet): nothing to read.
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		path := filepath.Join(projects, e.Name(), sid+".jsonl")
		if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

// Launch is what one tool call sent to the background, as the session's transcript records it.
type Launch struct {
	// CallID is the tool call, Folder the session folder of the transcript that records it.
	CallID, Folder string
	// From is the folders of the sessions that transcript continues, as a resume or a compaction does: the
	// process may write on in the one it came from.
	From []string
	// TaskID is Claude Code's id for the task, to stop it by (TaskStop).
	TaskID string
	// A workflow's run and name; an async subagent's id; a command's is TaskID alone.
	RunID, Name, AgentID string
	Workflow             bool
	// At is when the launch was recorded: a later launch of the same run resumed it then.
	At time.Time
}

// Index is what a Claude session's transcript says of the work it launched, read as the transcript grows,
// with what else is kept to read the session's agents cheaply. One per session, shared by whatever reads it.
type Index struct {
	root, sid string

	mu sync.Mutex
	// files are the transcripts read: the session's own first, then others of its project folder written since
	// it began, as a /clear moves the conversation to a new session id the adapter does not say.
	files  []*tailed
	since  time.Time
	looked time.Time
	// launches are in the order read, byCall their place.
	launches []Launch
	byCall   map[string]int
	steps    map[string]stepsAt
	runs     map[string]agentsAt
	metas    map[string]subagent
}

type tailed struct {
	path, folder string
	at           int64
	// from is the folders of the sessions it continues; began is when it started, by its first entry with a
	// time (zero: not read yet), as a continued one starts with entries that have none.
	from  []string
	began time.Time
}

// newTailed is a transcript to read from its start.
func newTailed(path string) *tailed {
	return &tailed{path: path, folder: strings.TrimSuffix(path, ".jsonl")}
}

type stepsAt struct {
	size  int64
	mod   time.Time
	steps []*inabav1.WorkflowStep
}

type agentsAt struct {
	size   int64
	mod    time.Time
	agents []*inabav1.WorkflowAgent
}

// subagent is one Agent-tool subagent as its meta file says, kept once it finished.
type subagent struct {
	call, title string
	finished    bool
}

// NewIndex is the index of the Claude session sid whose config folder is root; nil for an id that is not one.
func NewIndex(root, sid string) *Index {
	if root == "" || !validID(sid) {
		return nil
	}
	return &Index{root: root, sid: sid, byCall: map[string]int{}, steps: map[string]stepsAt{}, runs: map[string]agentsAt{}, metas: map[string]subagent{}}
}

// How often the project folder is listed again for transcripts a /clear started.
var othersEvery = 20 * time.Second

// Found is whether the session's transcript has been found.
func (x *Index) Found() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return len(x.files) > 0
}

// Read reads what the transcripts added since the last Read: the launches they record, and the tool calls whose
// background tasks they say ended. find looks for the session's transcript if it is not found yet.
func (x *Index) Read(find bool) (launched []Launch, ended []string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.files) == 0 {
		if !find {
			return nil, nil
		}
		path := transcriptOf(x.root, x.sid)
		if path == "" {
			return nil, nil
		}
		x.files = []*tailed{newTailed(path)}
		x.since = time.Now()
		if t := startedAt(path); t != nil {
			x.since = t.AsTime()
		}
	}
	if time.Since(x.looked) > othersEvery {
		x.looked = time.Now()
		x.lookForOthers()
	}
	for _, f := range x.files {
		l, e := f.read()
		for _, launch := range l {
			if _, dup := x.byCall[launch.CallID]; !dup {
				x.byCall[launch.CallID] = len(x.launches)
				x.launches = append(x.launches, launch)
				launched = append(launched, launch)
			}
		}
		ended = append(ended, e...)
	}
	return launched, ended
}

// lookForOthers adds the transcripts of the session's project folder written since it began. x.mu is held.
func (x *Index) lookForOthers() {
	project := filepath.Dir(x.files[0].path)
	entries, err := os.ReadDir(project)
	if err != nil {
		return
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".jsonl")
		if !ok || e.IsDir() || !validID(id) || slices.ContainsFunc(x.files, func(f *tailed) bool { return filepath.Base(f.path) == e.Name() }) {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(x.since) {
			x.files = append(x.files, newTailed(filepath.Join(project, e.Name())))
		}
	}
}

// Launch is the launch the transcripts record for the call, as far as they were read.
func (x *Index) Launch(callID string) (Launch, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	i, ok := x.byCall[callID]
	if !ok {
		return Launch{}, false
	}
	return x.launches[i], true
}

// RunDir is a workflow's folder, from the parts checked: "" for a launch that is no workflow. In a transcript that
// continues another session, the run is where it is found: the process that wrote it may keep the folder of the
// session it came from.
func (l Launch) RunDir() string {
	if !l.Workflow || !runPattern.MatchString(l.RunID) {
		return ""
	}
	own := filepath.Join(l.Folder, "subagents", "workflows", l.RunID)
	if len(l.From) == 0 || exists(own) {
		return own
	}
	for _, folder := range l.From {
		if dir := filepath.Join(folder, "subagents", "workflows", l.RunID); exists(dir) {
			return dir
		}
	}
	return own
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// notified is a task's end as the transcript tells the agent of it: the tool call that started it.
var notified = regexp.MustCompile(`<task-notification>[\s\S]*?<tool-use-id>([^<]+)</tool-use-id>`)

// readChunk is the most read of a transcript at once; a line longer than that is skipped.
const readChunk = 16 << 20

// read reads the transcript's whole lines past where it got to: the launches they record, the tool calls whose
// tasks they say ended, and the sessions it continues. A line still being written is read next time, whole.
func (t *tailed) read() ([]Launch, []string) {
	f, err := os.Open(t.path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	if _, err := f.Seek(t.at, io.SeekStart); err != nil {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, readChunk))
	if err != nil {
		return nil, nil
	}
	end := bytes.LastIndexByte(data, '\n') + 1
	if end == 0 && len(data) == readChunk {
		// One line longer than a chunk: passed over, to read on from where it ends.
		t.at += int64(len(data))
		return nil, nil
	}
	t.at += int64(end)
	var launches []Launch
	var ended []string
	for line := range bytes.SplitSeq(data[:end], []byte("\n")) {
		if t.began.IsZero() && bytes.Contains(line, []byte(`"timestamp"`)) {
			var e struct {
				Timestamp time.Time `json:"timestamp"`
			}
			if json.Unmarshal(line, &e) == nil {
				t.began = e.Timestamp
			}
		}
		if bytes.Contains(line, []byte(`"derived-from"`)) {
			for _, id := range derivedFrom(line) {
				if folder := filepath.Join(filepath.Dir(t.path), id); folder != t.folder && !slices.Contains(t.from, folder) {
					t.from = append(t.from, folder)
				}
			}
		}
		if bytes.Contains(line, []byte(`"toolUseResult"`)) {
			if l, ok := launchOf(line); ok {
				l.Folder, l.From = t.folder, t.from
				launches = append(launches, l)
			}
		}
		if bytes.Contains(line, []byte("task-notification")) {
			ended = append(ended, endedBy(line)...)
		}
	}
	return launches, ended
}

// derivedFrom is the sessions a transcript's derived-from entry says it continues (a resume, a fork), by id.
// shortcut: only the same project folder is looked in, as a session resumed from another folder's is not seen.
func derivedFrom(line []byte) []string {
	var e struct {
		Type     string `json:"type"`
		Sessions []struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		} `json:"sessions"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "derived-from" {
		return nil
	}
	var ids []string
	for _, s := range e.Sessions {
		if s.Type == "claude_code_session" && validID(s.ID) {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

// launchOf reads a tool result entry for what its call sent to the background, if anything.
func launchOf(line []byte) (Launch, bool) {
	var e struct {
		Type    string `json:"type"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		Result    json.RawMessage `json:"toolUseResult"`
		Timestamp string          `json:"timestamp"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "user" {
		return Launch{}, false
	}
	var r struct {
		Status           string `json:"status"`
		TaskID           string `json:"taskId"`
		TaskType         string `json:"taskType"`
		RunID            string `json:"runId"`
		WorkflowName     string `json:"workflowName"`
		BackgroundTaskID string `json:"backgroundTaskId"`
		AgentID          string `json:"agentId"`
	}
	// A result that is not an object (a string, a list) launched nothing.
	if json.Unmarshal(e.Result, &r) != nil {
		return Launch{}, false
	}
	var blocks []block
	_ = json.Unmarshal(e.Message.Content, &blocks)
	i := slices.IndexFunc(blocks, func(b block) bool { return b.Type == "tool_result" && b.ToolUseID != "" })
	if i < 0 {
		return Launch{}, false
	}
	// Read apart, so a time in another form loses only the time.
	at, _ := time.Parse(time.RFC3339Nano, e.Timestamp)
	l := Launch{CallID: blocks[i].ToolUseID, At: at}
	switch {
	case r.BackgroundTaskID != "":
		l.TaskID = r.BackgroundTaskID
	case r.Status == "async_launched":
		l.TaskID, l.AgentID = cmp.Or(r.TaskID, r.AgentID), r.AgentID
		if r.TaskType == "local_workflow" {
			l.Workflow, l.RunID, l.Name = true, r.RunID, r.WorkflowName
		}
	default:
		return Launch{}, false
	}
	return l, true
}

// endedBy is the tool calls a task notification says the tasks of ended: a queue operation's, a queued command's
// attachment, as Claude Code records some (a task the app stopped) with no queue operation, or the user message it
// is put in as, alone, when it comes while the session is idle (as after the turn ended on a usage limit).
func endedBy(line []byte) []string {
	var entry struct {
		Type       string `json:"type"`
		Content    string `json:"content"`
		Attachment struct {
			Type   string `json:"type"`
			Prompt string `json:"prompt"`
		} `json:"attachment"`
		Origin struct {
			Kind string `json:"kind"`
		} `json:"origin"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &entry) != nil {
		return nil
	}
	text := entry.Content
	switch {
	case entry.Type == "attachment" && entry.Attachment.Type == "queued_command":
		text = entry.Attachment.Prompt
	// Only Claude Code's own, by its origin: a person's message quoting a notification ends nothing.
	case entry.Type == "user" && entry.Origin.Kind == "task-notification":
		if json.Unmarshal(entry.Message.Content, &text) != nil {
			return nil
		}
	case entry.Type != "queue-operation":
		return nil
	}
	var ids []string
	for _, m := range notified.FindAllStringSubmatch(text, -1) {
		ids = append(ids, strings.TrimSpace(m[1]))
	}
	return ids
}

// Groups is every group of background agents the session's files show, as each stands: its workflows, by the
// call that launched each, and its Agent-tool subagents, by their call. live has the agents of the workflows
// being watched, by call; any other's are read from its files, and stopped if they never finished, as no session
// runs them any more, unless runs says so of the call that launched it (its watch has not read it yet). A run a
// later call resumed is, for each call before, as it stood when the next resumed it, its unfinished agents stopped. A subagent
// not finished runs if runs says so of its call (nil: none runs), and is stopped otherwise. A group whose files are gone is left out.
// runs is called with the index locked: it must not call the index. began is when the running session's process
// started (zero: none runs).
func (x *Index) Groups(live map[string][]*inabav1.WorkflowAgent, runs func(callID string) bool, began time.Time) []*inabav1.AgentGroup {
	x.mu.Lock()
	defer x.mu.Unlock()
	var out []*inabav1.AgentGroup
	for _, l := range x.launches {
		dir := l.RunDir()
		if dir == "" {
			continue
		}
		until := x.resumedAt(l)
		agents, ok := live[l.CallID]
		switch {
		case ok:
		case runs != nil && runs(l.CallID) && until.IsZero():
			// Launched by a call of the running session, not yet read by its watch: as its files stand, not stopped.
			agents = Agents(dir, began)
		default:
			agents = x.runAgents(dir, until)
		}
		if agents == nil {
			continue
		}
		out = append(out, &inabav1.AgentGroup{ToolCallId: l.CallID, Kind: inabav1.AgentGroup_KIND_WORKFLOW, Title: cmp.Or(l.Name, "Workflow"), Agents: agents, Done: allDone(agents)})
	}
	for _, f := range x.folders() {
		out = append(out, x.subagents(f.folder, f.since, runs)...)
	}
	return out
}

// place is a session folder whose Agent-tool subagents are the session's, those started from since (zero: all).
type place struct {
	folder string
	since  time.Time
}

// folders is where the session's subagents are: its transcript's folder, those its launches were recorded in, and
// those of the sessions the transcripts continue, from when each transcript began. x.mu is held.
func (x *Index) folders() []place {
	var out []place
	add := func(folder string, since time.Time) {
		if i := slices.IndexFunc(out, func(p place) bool { return p.folder == folder }); i < 0 {
			out = append(out, place{folder, since})
		} else if since.IsZero() || out[i].since.After(since) {
			out[i].since = since
		}
	}
	if len(x.files) > 0 {
		add(x.files[0].folder, time.Time{})
	}
	for _, l := range x.launches {
		add(l.Folder, time.Time{})
	}
	for _, f := range x.files {
		for _, from := range f.from {
			// Not known when it began: its subagents are told from the others' by nothing, so none is taken.
			if !f.began.IsZero() {
				add(from, f.began)
			}
		}
	}
	return out
}

func allDone(agents []*inabav1.WorkflowAgent) bool {
	for _, a := range agents {
		if !a.Done && !a.Stopped {
			return false
		}
	}
	return len(agents) > 0
}

// runAgents is a workflow's agents no session runs, as its run stood until a later call resumed it (zero: none
// did): as its files say, those that never finished stopped; nil for one with no folder. Read again only when its
// journal changed. x.mu is held.
func (x *Index) runAgents(dir string, until time.Time) []*inabav1.WorkflowAgent {
	st, err := os.Stat(filepath.Join(dir, "journal.jsonl"))
	if err != nil {
		return nil
	}
	key := dir + "@" + until.String()
	if c, ok := x.runs[key]; ok && c.size == st.Size() && c.mod.Equal(st.ModTime()) {
		return c.agents
	}
	agents := Stop(dir, AgentsUntil(dir, time.Time{}, until))
	x.runs[key] = agentsAt{size: st.Size(), mod: st.ModTime(), agents: agents}
	return agents
}

// Resumed is when a later call resumed the run the call launched, writing on in its folder; zero if none has.
func (x *Index) Resumed(callID string) time.Time {
	x.mu.Lock()
	defer x.mu.Unlock()
	i, ok := x.byCall[callID]
	if !ok {
		return time.Time{}
	}
	return x.resumedAt(x.launches[i])
}

// resumedAt is when the first later launch of l's run was recorded; zero if none. x.mu is held.
func (x *Index) resumedAt(l Launch) time.Time {
	var at time.Time
	if !l.Workflow || l.RunID == "" || l.At.IsZero() {
		return at
	}
	// By its id, which no other run has: its folder is looked for on disk (RunDir), not to be done n² times a poll.
	for _, o := range x.launches {
		if o.Workflow && o.RunID == l.RunID && o.At.After(l.At) && (at.IsZero() || o.At.Before(at)) {
			at = o.At
		}
	}
	return at
}

// subagents is the Agent-tool subagents of a session folder started from since (zero: all), each a group by the
// call that started it, with itself as its one agent. x.mu is held.
func (x *Index) subagents(folder string, since time.Time, runs func(string) bool) []*inabav1.AgentGroup {
	dir := filepath.Join(folder, "subagents")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []*inabav1.AgentGroup
	for _, e := range entries {
		id, ok := strings.CutPrefix(e.Name(), "agent-")
		if id, ok = strings.CutSuffix(id, ".meta.json"); !ok || !validID(id) {
			continue
		}
		meta, ok := x.meta(dir, id)
		path := filepath.Join(dir, "agent-"+id+".jsonl")
		if !ok || meta.call == "" {
			continue
		}
		if _, err := os.Stat(path); err != nil {
			continue
		}
		a := &inabav1.WorkflowAgent{Id: id, Label: meta.title, StartedAt: startedAt(path)}
		if !since.IsZero() && (a.StartedAt == nil || a.StartedAt.AsTime().Before(since)) {
			continue
		}
		switch why := ending(path); {
		case meta.finished:
			a.Done, a.EndedAt = true, lastWrite(path)
		case why != "" || runs == nil || !runs(meta.call):
			a.Stopped, a.Error, a.EndedAt = true, why, lastWrite(path)
		default:
			a.Activity = latestActivity(path)
		}
		out = append(out, &inabav1.AgentGroup{ToolCallId: meta.call, Kind: inabav1.AgentGroup_KIND_SUBAGENT, Title: meta.title, Agents: []*inabav1.WorkflowAgent{a}, Done: a.Done || a.Stopped})
	}
	return out
}

// meta is what a subagent's meta file says, read again until it says the subagent finished. x.mu is held.
func (x *Index) meta(dir, id string) (subagent, bool) {
	path := filepath.Join(dir, "agent-"+id+".meta.json")
	if m, ok := x.metas[path]; ok && m.finished {
		return m, true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return subagent{}, false
	}
	var m struct {
		ToolUseID   string `json:"toolUseId"`
		Description string `json:"description"`
		AgentType   string `json:"agentType"`
		Finished    bool   `json:"finished"`
	}
	if json.Unmarshal(data, &m) != nil {
		return subagent{}, false
	}
	s := subagent{call: m.ToolUseID, title: cmp.Or(m.Description, m.AgentType, "Subagent"), finished: m.Finished}
	x.metas[path] = s
	return s, true
}

// ErrNoAgent is an agent the session's files have no conversation of.
var ErrNoAgent = errors.New("no such agent")

// Steps is one agent's conversation, by its group's call and its id: an agent of the workflow the call launched,
// or the subagent the call started. Read again only when its transcript changed.
func (x *Index) Steps(callID, agentID string) ([]*inabav1.WorkflowStep, error) {
	if !validID(agentID) {
		return nil, ErrNoAgent
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	path := ""
	if i, ok := x.byCall[callID]; ok && x.launches[i].RunDir() != "" {
		path = filepath.Join(x.launches[i].RunDir(), "agent-"+agentID+".jsonl")
	} else {
		for _, f := range x.folders() {
			dir := filepath.Join(f.folder, "subagents")
			if m, ok := x.meta(dir, agentID); ok && (m.call == callID || agentID == callID) {
				path = filepath.Join(dir, "agent-"+agentID+".jsonl")
				break
			}
		}
	}
	if path == "" {
		return nil, ErrNoAgent
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, ErrNoAgent
	}
	if c, ok := x.steps[path]; ok && c.size == st.Size() && c.mod.Equal(st.ModTime()) {
		return c.steps, nil
	}
	steps, err := Transcript(filepath.Dir(path), agentID)
	if err != nil {
		return nil, err
	}
	x.steps[path] = stepsAt{size: st.Size(), mod: st.ModTime(), steps: steps}
	return steps, nil
}

// AgentGroups reads the session's groups for a session no longer open (provider.AgentReader).
func (x *Index) AgentGroups(context.Context) ([]*inabav1.AgentGroup, error) {
	x.Read(true)
	return x.Groups(nil, nil, time.Time{}), nil
}

// AgentSteps reads one agent's steps for a session no longer open (provider.AgentReader).
func (x *Index) AgentSteps(_ context.Context, callID, agentID string) ([]*inabav1.WorkflowStep, error) {
	x.Read(true)
	return x.Steps(callID, agentID)
}
