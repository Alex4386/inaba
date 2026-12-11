package host

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/pkg/provider"
)

func (h *Host) ForkThread(ctx context.Context, req *inabav1.ForkThreadRequest) (*inabav1.Thread, error) {
	src, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	meta := src.snapshot()
	src.mu.Lock()
	carried, err := forkEvents(current(src.events), req.Seq)
	src.mu.Unlock()
	if err != nil {
		return nil, err
	}
	create := &inabav1.CreateThreadRequest{Provider: meta.Provider, ProjectId: meta.ProjectId, Cwd: meta.Cwd, Title: cmpOr(req.Title, meta.Title), Options: map[string]string{}, Language: meta.Language}
	for _, o := range meta.Options {
		create.Options[o.Id] = o.Value
	}
	if meta.Worktree {
		head, err := git(ctx, meta.Cwd, "rev-parse", "HEAD")
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "git could not read the worktree's commit: "+err.Error())
		}
		create.Worktree = &inabav1.Worktree{Base: strings.TrimSpace(head)}
	}
	fork, err := h.CreateThread(ctx, create)
	if err != nil {
		return nil, err
	}
	if meta.Worktree {
		// The new worktree starts at the commit; put the files as they were when the last
		// carried turn ended, uncommitted ones included, so they match the conversation.
		var asked uint64
		for _, e := range carried {
			if e.GetUserMessage() != nil {
				asked = e.Seq
			}
		}
		if after, err := git(ctx, meta.Cwd, "rev-parse", "--verify", "-q", turnRef(meta.Id, asked)+"-after"); asked > 0 && err == nil {
			if _, err := restoreFiles(ctx, fork, strings.TrimSpace(after)); err != nil {
				slog.Warn("the fork's worktree keeps the commit's files", "thread", fork.Id, "reason", err)
			}
		}
	}
	t, err := h.thread(fork.Id)
	if err != nil {
		return nil, err
	}
	// What already happened in the original is history to the modules, not news.
	t.mu.Lock()
	t.copying = true
	t.mu.Unlock()
	for _, e := range carried {
		c := proto.Clone(e).(*inabav1.Event)
		// The original thread already counts the turn and what it used.
		if ended := c.GetTurnEnded(); ended != nil {
			ended.Usage, ended.Copied = nil, true
		}
		copied := &inabav1.Event{Payload: c.Payload, Time: c.Time}
		t.emit(copied)
		// The turn's snapshots go along under the fork's own number, so rewinding or forking the fork finds them.
		if c.GetUserMessage() != nil {
			for _, side := range []string{"-before", "-after"} {
				if commit, err := git(ctx, meta.Cwd, "rev-parse", "--verify", "-q", turnRef(meta.Id, e.Seq)+side); err == nil {
					_, _ = git(ctx, meta.Cwd, "update-ref", turnRef(fork.Id, copied.Seq)+side, strings.TrimSpace(commit))
				}
			}
		}
	}
	t.mu.Lock()
	t.copying = false
	// The copied events carry their old times; the fork itself is new.
	t.meta.UpdatedAt = timestamppb.Now()
	t.meta.Rewound = true
	t.save.meta(t.meta)
	t.mu.Unlock()
	return t.snapshot(), nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// forkEvents returns the conversation through the end of the turn holding seq, less
// what describes the agent session rather than the conversation: a fork has its own.
func forkEvents(events []*inabav1.Event, seq uint64) ([]*inabav1.Event, error) {
	at := slices.IndexFunc(events, func(e *inabav1.Event) bool { return e.Seq == seq })
	if at < 0 {
		return nil, connect.NewError(connect.CodeNotFound, "no event at that seq in the conversation")
	}
	end := len(events)
	if next := slices.IndexFunc(events[at+1:], func(e *inabav1.Event) bool { return e.GetUserMessage() != nil }); next >= 0 {
		end = at + 1 + next
	}
	var out []*inabav1.Event
	open := false
	for _, e := range events[:end] {
		switch e.Payload.(type) {
		case *inabav1.Event_OptionsChanged, *inabav1.Event_CommandsChanged, *inabav1.Event_UsageChanged, *inabav1.Event_ModeChanged, *inabav1.Event_Raw, *inabav1.Event_LayoutChanged:
			continue
		case *inabav1.Event_TurnStarted:
			open = true
		case *inabav1.Event_TurnEnded:
			open = false
		}
		out = append(out, e)
	}
	if open {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "that turn is still running; fork once it has ended")
	}
	return out, nil
}

// agentReader reads the thread's background agents: its open session, else its provider's records of the
// session it had, kept for the thread so what was read is not read again; nil for neither.
func (h *Host) agentReader(threadID string) (*thread, provider.AgentReader, error) {
	t, err := h.thread(threadID)
	if err != nil {
		return nil, nil, err
	}
	meta := t.snapshot()
	t.mu.Lock()
	r, live := t.sess.(provider.AgentReader)
	if !live && t.recordsOf == meta.NativeSessionId {
		r = t.records
	}
	records, ok := t.prov.(provider.AgentRecords)
	t.mu.Unlock()
	if live || r != nil || !ok || meta.NativeSessionId == "" {
		return t, r, nil
	}
	cfg := provider.Config{Cwd: meta.Cwd, NativeSessionID: meta.NativeSessionId}
	if t.env != nil {
		cfg.Env = t.env(meta)
	}
	r = records.AgentRecords(cfg)
	t.mu.Lock()
	t.records, t.recordsOf = r, meta.NativeSessionId
	t.mu.Unlock()
	return t, r, nil
}

// agentGroups is the thread's groups of background agents, each by the row it shows as, with the id its reader
// knows it by. A subagent is matched to its row by its call or, as ACP v2 shows one by its own session's id, by
// the agent's; a group of no row of the thread's, such as another session's, is left out.
func agentGroups(ctx context.Context, t *thread, r provider.AgentReader) (groups []*inabav1.AgentGroup, known []string, err error) {
	if r == nil {
		return nil, nil, nil
	}
	all, err := r.AgentGroups(ctx)
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeUnavailable, "the agent's background agents could not be read: "+err.Error())
	}
	rows := map[string]bool{}
	t.mu.Lock()
	for _, e := range t.events {
		if c := e.GetToolCall(); c != nil {
			rows[c.Id] = true
		}
	}
	t.mu.Unlock()
	for _, g := range all {
		id := g.ToolCallId
		if !rows[id] {
			if g.Kind != inabav1.AgentGroup_KIND_SUBAGENT || len(g.Agents) != 1 || !rows[g.Agents[0].Id] {
				continue
			}
			g = proto.Clone(g).(*inabav1.AgentGroup)
			g.ToolCallId = g.Agents[0].Id
		}
		if slices.ContainsFunc(groups, func(o *inabav1.AgentGroup) bool { return o.ToolCallId == g.ToolCallId }) {
			continue
		}
		groups, known = append(groups, g), append(known, id)
	}
	return groups, known, nil
}

func (h *Host) ListAgentGroups(ctx context.Context, req *inabav1.ListAgentGroupsRequest) (*inabav1.ListAgentGroupsResponse, error) {
	t, r, err := h.agentReader(req.ThreadId)
	if err != nil {
		return nil, err
	}
	groups, _, err := agentGroups(ctx, t, r)
	if err != nil {
		return nil, err
	}
	return &inabav1.ListAgentGroupsResponse{Groups: groups}, nil
}

// workflowPoll is how often a watched agent, or a thread's groups, is read again.
var workflowPoll = 2 * time.Second

func (h *Host) WatchAgentGroups(ctx context.Context, req *inabav1.ListAgentGroupsRequest, stream inabav1connect.ThreadServiceWatchAgentGroupsServerStream) error {
	var last *inabav1.ListAgentGroupsResponse
	for {
		// The session may open or close between reads: the reader is found again each time.
		t, r, err := h.agentReader(req.ThreadId)
		if err != nil {
			return err
		}
		groups, _, err := agentGroups(ctx, t, r)
		if err != nil {
			return err
		}
		if res := (&inabav1.ListAgentGroupsResponse{Groups: groups}); last == nil || !proto.Equal(res, last) {
			if err := stream.Send(res); err != nil {
				return err
			}
			last = res
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(workflowPoll):
		}
	}
}

// agentSteps is one background agent's conversation so far, by its group's row and its id (for a subagent, the
// row's id too), and whether the agent is done, read before the steps so they hold everything it did.
func (h *Host) agentSteps(ctx context.Context, req *inabav1.GetWorkflowAgentRequest) (*inabav1.GetWorkflowAgentResponse, bool, error) {
	t, r, err := h.agentReader(req.ThreadId)
	if err != nil {
		return nil, false, err
	}
	groups, known, err := agentGroups(ctx, t, r)
	if err != nil {
		return nil, false, err
	}
	for i, g := range groups {
		if g.ToolCallId != req.ToolCallId {
			continue
		}
		for _, a := range g.Agents {
			if a.Id != req.AgentId && !(g.Kind == inabav1.AgentGroup_KIND_SUBAGENT && req.AgentId == g.ToolCallId) {
				continue
			}
			steps, err := r.AgentSteps(ctx, known[i], a.Id)
			if err != nil {
				return nil, false, connect.NewError(connect.CodeNotFound, "no transcript for that agent: "+err.Error())
			}
			return &inabav1.GetWorkflowAgentResponse{Steps: steps}, a.Done || a.Stopped, nil
		}
	}
	return nil, false, connect.NewError(connect.CodeNotFound, "that call has no such background agent")
}

func (h *Host) GetWorkflowAgent(ctx context.Context, req *inabav1.GetWorkflowAgentRequest) (*inabav1.GetWorkflowAgentResponse, error) {
	res, _, err := h.agentSteps(ctx, req)
	return res, err
}

func (h *Host) WatchWorkflowAgent(ctx context.Context, req *inabav1.GetWorkflowAgentRequest, stream inabav1connect.ThreadServiceWatchWorkflowAgentServerStream) error {
	var last *inabav1.GetWorkflowAgentResponse
	for {
		// One stopped without a result (a usage limit, an interrupt) writes no more either.
		res, done, err := h.agentSteps(ctx, req)
		if err != nil {
			return err
		}
		if !proto.Equal(res, last) {
			if err := stream.Send(res); err != nil {
				return err
			}
			last = res
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(workflowPoll):
		}
	}
}
