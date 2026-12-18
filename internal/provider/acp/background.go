package acp

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/workflow"
)

// Claude Code runs a command, a subagent or a workflow in the background when asked: the tool call ends at once,
// and the agent is told when the task does, by a notification that starts a turn of its own. ACP v1 says nothing
// of either, so the thread looked done while its agent waited on the task, and neither v1 nor v2 says what a
// workflow's agents do. The session's transcript says what each call launched and when a task ended: it is read
// for the session's whole life (workflow.Index), from its start, whatever agent it is, as only Claude Code's
// session has one where the index looks.
//
// shortcut: Claude Code's own transcript, read as it is today; a change there leaves a task shown as waited on
// until the session closes, and a workflow without agents, rather than failing anything.

// How often the transcript is read for what is new.
var backgroundPoll = tuned(2 * time.Second)

// How often the transcript is looked for while it is not found and nothing hints it is there now: an agent other
// than Claude Code has none.
var findEvery = 30 * time.Second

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

// seeCall notes a tool call of this session's, with its latest title, and takes up what the transcript says it
// launched, if it was read first.
func (s *session) seeCall(id, title string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	if s.calls == nil {
		s.calls = map[string]string{}
	}
	if title != "" || s.calls[id] == "" {
		s.calls[id] = cmp.Or(title, s.calls[id])
	}
	x := s.files
	s.mu.Unlock()
	s.nudge()
	if x == nil {
		return
	}
	if l, ok := x.Launch(id); ok {
		s.launched(l)
	}
}

// nudge has the transcript read now rather than at the next poll: a call came that may have launched something.
func (s *session) nudge() {
	select {
	case s.nudged <- struct{}{}:
	default:
	}
}

// launched takes up what one of this session's calls launched, once: a task to stop it by, a workflow's agents to
// watch, and in v1 a task to wait on (v2 lists its background work itself). A launch of a call the session has not
// seen, from before it opened or another session's, is left to the index.
func (s *session) launched(l workflow.Launch) {
	s.mu.Lock()
	title, seen := s.calls[l.CallID]
	if !seen || s.acted[l.CallID] {
		s.mu.Unlock()
		return
	}
	if s.acted == nil {
		s.acted = map[string]bool{}
	}
	s.acted[l.CallID] = true
	if s.tasks == nil {
		s.tasks = map[string]string{}
	}
	s.tasks[l.CallID] = l.TaskID
	what := cmp.Or(s.described[l.CallID], title)
	v1 := s.v2 == nil
	s.mu.Unlock()
	switch {
	case l.Workflow:
		if l.RunDir() != "" {
			s.startWorkflow(l)
		}
	case v1:
		s.startBackground(l.CallID, what)
	}
}

// startBackground marks the call as waited on, with what it is for, until the transcript says it ended.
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
	s.mu.Unlock()
	s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: callID, Background: &what}}})
}

// watchTranscript reads what the session's transcript adds until the session closes: what calls launched, and
// the tasks that ended. root is Claude Code's config folder as the agent's process has it.
func (s *session) watchTranscript(root string) {
	s.mu.Lock()
	x := workflow.NewIndex(root, string(s.id))
	s.files = x
	s.mu.Unlock()
	tick := time.NewTicker(backgroundPoll.get())
	defer tick.Stop()
	var looked time.Time
	// want is a nudge not yet followed by a look for the transcript: a call that came within backgroundPoll of the
	// last look (a workflow's launch right after its call) is looked for at the next tick, not findEvery later.
	want := false
	for {
		nudged := false
		select {
		case <-s.closed:
			// The tasks ran in the session's process, which is gone: none is waited on any more.
			s.mu.Lock()
			left := s.background
			s.background = nil
			s.mu.Unlock()
			for _, id := range sortedIDs(left) {
				none := ""
				s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Background: &none}}})
			}
			return
		case <-tick.C:
		case <-s.nudged:
			nudged = true
		}
		if x == nil {
			continue
		}
		find := false
		if !x.Found() {
			want = want || nudged
			wait := findEvery
			if want {
				wait = backgroundPoll.get()
			}
			if find = time.Since(looked) >= wait; find {
				looked, want = time.Now(), false
			}
		}
		launches, ended := x.Read(find)
		for _, l := range launches {
			s.launched(l)
		}
		s.mu.Lock()
		var done []string
		for _, id := range ended {
			if s.over == nil {
				s.over = map[string]bool{}
			}
			s.over[id] = true
			if s.background[id] {
				delete(s.background, id)
				done = append(done, id)
			}
		}
		s.mu.Unlock()
		for _, id := range done {
			none := ""
			s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Background: &none}}})
		}
	}
}

// AgentGroups is the session's background agents (provider.AgentReader): its subagents' child sessions in ACP
// v2, as they came, then what Claude Code's files show, a subagent of both shown once, as its child session.
func (s *session) AgentGroups(context.Context) ([]*inabav1.AgentGroup, error) {
	s.mu.Lock()
	x := s.files
	live := map[string][]*inabav1.WorkflowAgent{}
	for id, agents := range s.workflows {
		live[id] = agents
	}
	var out []*inabav1.AgentGroup
	children := map[string]bool{}
	if s.v2 != nil {
		for _, id := range sortedIDs(s.v2.children) {
			c := s.v2.children[id]
			_, bg := s.v2.background[id]
			out = append(out, c.group(id, cmp.Or(c.title, s.described[id], "Subagent"), bg))
			children[id] = true
		}
	}
	s.mu.Unlock()
	if x == nil {
		return out, nil
	}
	// A subagent not finished runs only if it is one of this session's calls; one from before it opened does not.
	runs := func(call string) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, seen := s.calls[call]
		return seen
	}
	for _, g := range x.Groups(live, runs, s.began) {
		if g.Kind == inabav1.AgentGroup_KIND_SUBAGENT && slices.ContainsFunc(g.Agents, func(a *inabav1.WorkflowAgent) bool { return children[a.Id] }) {
			continue
		}
		out = append(out, g)
	}
	return out, nil
}

// AgentSteps is one background agent's conversation (provider.AgentReader): a child session's as it came, else
// as Claude Code's files have it.
func (s *session) AgentSteps(_ context.Context, callID, agentID string) ([]*inabav1.WorkflowStep, error) {
	s.mu.Lock()
	if s.v2 != nil && callID == agentID {
		if c := s.v2.children[agentID]; c != nil {
			steps := cloneSteps(c.steps)
			s.mu.Unlock()
			return steps, nil
		}
	}
	x := s.files
	s.mu.Unlock()
	if x == nil {
		return nil, workflow.ErrNoAgent
	}
	return x.Steps(callID, agentID)
}
