package host

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/pkg/provider"
)

// callStart is the seq of the event that first carried e's tool call, and that call's kind, from the
// log; e's own when it is the first. t.mu is held.
func (t *thread) callStart(e *inabav1.Event) (seq uint64, kind string) {
	id := e.GetToolCall().GetId()
	seq, kind = e.Seq, e.GetToolCall().GetKind()
	for _, old := range t.events {
		if c := old.GetToolCall(); c != nil && c.Id == id {
			if seq == e.Seq {
				seq = old.Seq
			}
			if c.Kind != "" {
				return seq, c.Kind
			}
		}
	}
	return seq, kind
}

// backgroundTasks is every piece of background work the thread's agent runs, one by one, oldest first, with
// how each is stopped, for Thread.background_tasks. t.mu is held.
func (t *thread) backgroundTasks() []*inabav1.BackgroundTask {
	_, asks := t.sess.(provider.BackgroundStopper)
	_, stops := t.sess.(provider.TaskStopper)
	alone := asks || stops
	stop := func(s inabav1.BackgroundTask_Stop) inabav1.BackgroundTask_Stop {
		if !alone {
			return inabav1.BackgroundTask_STOP_ALL_ONLY
		}
		return s
	}
	var out []*inabav1.BackgroundTask
	for _, w := range t.waiting {
		// Another kind of call (an ACP v2 agent's Monitor, a hook's task) is neither; clients show it as a command.
		var kind inabav1.BackgroundTask_Kind
		agent := ""
		switch w.kind {
		case "execute":
			kind = inabav1.BackgroundTask_KIND_COMMAND
		case "think":
			// A subagent's own conversation is read by its call (GetWorkflowAgent), whichever id its agent has.
			kind, agent = inabav1.BackgroundTask_KIND_SUBAGENT, w.call
		}
		out = append(out, &inabav1.BackgroundTask{ToolCallId: w.call, AgentId: agent, Kind: kind, What: w.what, StartedAt: w.at, CallSeq: w.seq,
			Stop: stop(inabav1.BackgroundTask_STOP_ALONE)})
	}
	for call, c := range t.background {
		for _, a := range c.agents {
			if a.Done || a.Stopped {
				continue
			}
			kind := inabav1.BackgroundTask_KIND_WORKFLOW_AGENT
			if a.Command {
				kind = inabav1.BackgroundTask_KIND_COMMAND
			}
			// Workflows are Claude Code's alone, and its adapter stops them with the turn for a client that
			// cannot stop one itself (see the ACP session's sessionMeta); one that can (TaskStopper, ACP v2)
			// keeps them past a stopped turn.
			at := a.StartedAt
			if at == nil {
				at = c.at
			}
			out = append(out, &inabav1.BackgroundTask{ToolCallId: call, AgentId: a.Id, Kind: kind, What: a.Label, Activity: a.Activity,
				StartedAt: at, CallSeq: c.seq, Stop: stop(inabav1.BackgroundTask_STOP_WORKFLOW), EndsWithTurn: !stops})
		}
	}
	// A stop asked of work that has ended is done with; its queued message, if any, is dropped as it comes up.
	maps.DeleteFunc(t.stopAsked, func(call, _ string) bool {
		return !slices.ContainsFunc(out, func(b *inabav1.BackgroundTask) bool { return b.ToolCallId == call })
	})
	for _, b := range out {
		_, b.StopAsked = t.stopAsked[b.ToolCallId]
	}
	slices.SortStableFunc(out, func(a, b *inabav1.BackgroundTask) int {
		if c := a.StartedAt.AsTime().Compare(b.StartedAt.AsTime()); c != 0 {
			return c
		}
		return cmp.Compare(a.CallSeq, b.CallSeq)
	})
	return out
}

// callTitle is the latest title the log gives the tool call. t.mu is held.
func (t *thread) callTitle(id string) string {
	for i := len(t.events) - 1; i >= 0; i-- {
		if c := t.events[i].GetToolCall(); c != nil && c.Id == id && c.Title != "" {
			return c.Title
		}
	}
	return ""
}

// StopBackground stops one piece of the thread's agent's background work: through the agent at once when it
// stops a task itself (TaskStopper), else asking it to, as a message of inaba's own: at once when the thread is
// idle, next in line when a turn runs, a paused queue or not.
func (h *Host) StopBackground(ctx context.Context, req *inabav1.StopBackgroundRequest) (*inabav1.StopBackgroundResponse, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	t.op.Lock()
	defer t.op.Unlock()
	sess, err := t.structured()
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	i := slices.IndexFunc(t.meta.BackgroundTasks, func(b *inabav1.BackgroundTask) bool { return b.ToolCallId == req.ToolCallId })
	var what string
	if i >= 0 {
		what = t.meta.BackgroundTasks[i].What
		if t.meta.BackgroundTasks[i].Kind == inabav1.BackgroundTask_KIND_WORKFLOW_AGENT {
			// A workflow stops whole; it is named by its call, not by one of its agents.
			what = cmp.Or(t.callTitle(req.ToolCallId), "workflow")
		}
	}
	_, asked := t.stopAsked[req.ToolCallId]
	t.mu.Unlock()
	if i < 0 || t.deleted {
		return nil, connect.NewError(connect.CodeNotFound, "no background task of tool call "+req.ToolCallId+" is running")
	}
	if stopper, ok := sess.(provider.TaskStopper); ok {
		// Asked again all the same: a stop is cheap, and the agent may have let the last one go unheard (ACP v2's
		// session/cancel has no answer), which would leave the task stopping for good.
		t.mu.Lock()
		t.askStop(req.ToolCallId, "")
		t.mu.Unlock()
		if err := stopper.StopTask(ctx, req.ToolCallId); err != nil {
			t.mu.Lock()
			delete(t.stopAsked, req.ToolCallId)
			t.mu.Unlock()
			return nil, connect.NewError(connect.CodeFailedPrecondition, "the agent could not stop it: "+err.Error())
		}
		return &inabav1.StopBackgroundResponse{Asked: true}, nil
	}
	stopper, ok := sess.(provider.BackgroundStopper)
	ask := ""
	if ok {
		ask = stopper.StopTaskPrompt(req.ToolCallId, what)
	}
	if ask == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "this agent cannot stop one background task alone; stop all background work instead")
	}
	if asked {
		// Asked already, by this person or another, and not yet done: one turn to stop it is enough.
		return &inabav1.StopBackgroundResponse{Asked: true}, nil
	}
	msg := &inabav1.UserMessage{Text: ask, StopTask: what}
	asker := askedBy(ctx)
	if meta := t.snapshot(); meta.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE && len(meta.Queue) == 0 {
		t.mu.Lock()
		t.asker = asker
		t.askStop(req.ToolCallId, "")
		t.mu.Unlock()
		if err := t.runTurn(ctx, msg); err != nil {
			t.mu.Lock()
			delete(t.stopAsked, req.ToolCallId)
			t.mu.Unlock()
			return nil, err
		}
		return &inabav1.StopBackgroundResponse{Asked: true}, nil
	}
	queued := &inabav1.QueuedMessage{Id: randomID(), Text: ask, StopTask: what}
	t.mu.Lock()
	t.meta.Queue = append([]*inabav1.QueuedMessage{queued}, t.meta.Queue...)
	if t.askers == nil {
		t.askers = map[string]func(string) bool{}
	}
	t.askers[queued.Id] = asker
	t.askStop(req.ToolCallId, queued.Id)
	t.save.meta(t.meta)
	t.mu.Unlock()
	t.queueChanged()
	t.runNext()
	return &inabav1.StopBackgroundResponse{Asked: true}, nil
}

// askStop notes a stop asked of the tool call's background work: queued, or running when queued is "", and
// shows it asked on its tasks. t.mu is held.
func (t *thread) askStop(call, queued string) {
	if t.stopAsked == nil {
		t.stopAsked = map[string]string{}
	}
	t.stopAsked[call] = queued
	for _, b := range t.meta.BackgroundTasks {
		if b.ToolCallId == call {
			b.StopAsked = true
		}
	}
}

// stopRuns marks the queued stop as running, if its work still runs to be stopped. t.mu is held.
func (t *thread) stopRuns(queued string) bool {
	for call, q := range t.stopAsked {
		if q == queued {
			t.stopAsked[call] = ""
			return true
		}
	}
	return false
}

// forgetStop takes back the queued stop, cancelled or edited into the person's own message, so it can be
// asked again. t.mu is held.
func (t *thread) forgetStop(queued string) {
	maps.DeleteFunc(t.stopAsked, func(_, q string) bool { return q == queued })
	for _, b := range t.meta.BackgroundTasks {
		_, b.StopAsked = t.stopAsked[b.ToolCallId]
	}
}
