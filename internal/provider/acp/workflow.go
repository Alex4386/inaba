package acp

import (
	"time"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/workflow"
)

// Claude Code runs a workflow (ultracode) in the background: the tool call returns at once,
// and ACP says nothing more until the agent reports the result. The session reads the
// workflow's files, found from its transcript (background.go), and shows its agents as
// updates of the call that started it.

// How often a watched workflow's files are read.
var workflowPoll = 2 * time.Second

const (
	// The journal has no end marker: once every agent has a result and none has started
	// for this long, the workflow is taken to be over.
	workflowSettle = time.Minute
	// A workflow that writes nothing for this long is left alone.
	workflowIdle = 30 * time.Minute
)

// startWorkflow watches the agents of the workflow the launch started, once.
func (s *session) startWorkflow(l workflow.Launch) {
	s.mu.Lock()
	start := !s.watching[l.CallID]
	s.watching[l.CallID] = true
	s.mu.Unlock()
	if start {
		go s.watchWorkflow(l)
	}
}

// showAgents sends the workflow's agents as an update of its call, and keeps them for AgentGroups.
func (s *session) showAgents(id string, agents []*inabav1.WorkflowAgent) {
	s.mu.Lock()
	if s.workflows == nil {
		s.workflows = map[string][]*inabav1.WorkflowAgent{}
	}
	s.workflows[id] = agents
	s.mu.Unlock()
	s.emit(&inabav1.Event{Payload: &inabav1.Event_ToolCall{ToolCall: &inabav1.ToolCall{Id: id, Agents: agents}}})
}

// watchWorkflow sends the workflow's agents as updates of the call that launched it until it is
// over, idle, or the session closes. Its folder is looked for at each read, as in a transcript that
// continues another session it is found only once the run writes it.
func (s *session) watchWorkflow(l workflow.Launch) {
	id, dir := l.CallID, l.RunDir()
	tick := time.NewTicker(workflowPoll)
	defer tick.Stop()
	var last []*inabav1.WorkflowAgent
	changed, settled := time.Now(), time.Time{}
	// Agents still running when the watch ends are not going to finish: the session that ran
	// them closed, or they went quiet. Said once, so they do not show as running for good.
	defer func() {
		if stopped := workflow.Stop(dir, last); !agentsEqual(stopped, last) {
			s.showAgents(id, stopped)
		}
	}()
	for {
		select {
		case <-s.closed:
			return
		case <-tick.C:
		}
		dir = l.RunDir()
		s.mu.Lock()
		x := s.files
		s.mu.Unlock()
		// A later call that resumed the run writes on in its folder: what it starts is that call's, and what this
		// call's run left unfinished is not going to finish under it.
		var until time.Time
		if x != nil {
			until = x.Resumed(id)
		}
		agents := workflow.AgentsUntil(dir, s.began, until)
		if !until.IsZero() {
			agents = workflow.Stop(dir, agents)
		}
		if !agentsEqual(agents, last) {
			last, changed = agents, time.Now()
			s.showAgents(id, agents)
		}
		if !until.IsZero() {
			return
		}
		// Stopped ones (a usage limit, an interrupt) are over too, or the watch would wait out the idle limit.
		allDone := len(agents) > 0
		for _, a := range agents {
			allDone = allDone && (a.Done || a.Stopped)
		}
		switch {
		case !allDone:
			settled = time.Time{}
		case settled.IsZero():
			settled = time.Now()
		case time.Since(settled) > workflowSettle:
			return
		}
		if time.Since(changed) > workflowIdle {
			return
		}
	}
}

func agentsEqual(a, b []*inabav1.WorkflowAgent) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !proto.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}
