package acp

import (
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/workflow"
)

// Claude Code runs a workflow (ultracode) in the background: the tool call returns at once,
// and ACP says nothing more until the agent reports the result. The session reads the
// workflow's files, found from its transcript (background.go), and shows its agents as
// updates of the call that started it.

// A duration a test shortens while a watch the test before it started may still read it.
type tunable struct{ atomic.Int64 }

func tuned(d time.Duration) *tunable {
	t := &tunable{}
	t.Store(int64(d))
	return t
}

func (t *tunable) get() time.Duration { return time.Duration(t.Load()) }

// How often a watched workflow's files are read.
var workflowPoll = tuned(2 * time.Second)

var (
	// The journal has no end marker: once every agent has a result and none has started
	// for this long, the workflow is taken to be over.
	workflowSettle = tuned(time.Minute)
	// A workflow none of whose files is written for this long is left alone, in case the transcript never says it
	// ended. Its agents can wait long on one call (a build, a Monitor) writing nothing, so this is long; the watch
	// ends at the task's notification instead.
	workflowIdle = tuned(2 * time.Hour)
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
	tick := time.NewTicker(workflowPoll.get())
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
		// Quiet is a while with nothing written, not a while with the same agents and latest calls: an agent
		// rerunning a test, or waiting on its batch, looks the same for long while it works.
		if w := workflow.Written(dir); w.After(changed) {
			changed = w
		}
		s.mu.Lock()
		over := s.over[id]
		s.mu.Unlock()
		if !until.IsZero() || over {
			return
		}
		// Only results settle it: one stopped by an error entry may be run again by the harness, and the
		// task's notification ends the watch of one that is over.
		allDone := len(agents) > 0
		for _, a := range agents {
			allDone = allDone && a.Done
		}
		switch {
		case !allDone:
			settled = time.Time{}
		case settled.IsZero():
			settled = time.Now()
		case time.Since(settled) > workflowSettle.get():
			return
		}
		if time.Since(changed) > workflowIdle.get() {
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
