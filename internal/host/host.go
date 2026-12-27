// Package host runs agent threads on this machine and serves the host API.
package host

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect/v2"
	"golang.org/x/sync/singleflight"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/ptyterm"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/threadlog"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

const openTimeout = 2 * time.Minute

// Host implements ThreadService and TerminalService.
type Host struct {
	inabav1connect.UnimplementedThreadServiceHandler
	inabav1connect.UnimplementedTerminalServiceHandler
	inabav1connect.UnimplementedProjectServiceHandler
	inabav1connect.UnimplementedGitServiceHandler
	inabav1connect.UnimplementedHousekeepingServiceHandler
	inabav1connect.UnimplementedModuleServiceHandler
	inabav1connect.UnimplementedSystemServiceHandler
	inabav1connect.UnimplementedUsageServiceHandler

	// providers is what threads can be started with, and providerInfo how each is
	// presented; SetProviders replaces them and their in-flight discovery group.
	pmu          sync.RWMutex
	providers    map[string]provider.Provider
	providerInfo map[string]ProviderInfo
	discovery    *singleflight.Group
	// Discovery is shared by callers, so its lifetime is the host's.
	discoveryCtx  context.Context
	stopDiscovery context.CancelFunc

	// projects is nil when the host runs without a project database.
	projects *Projects
	// save is nil when the host runs without a database; threads then live in memory.
	save *saver
	// stopArchive ends the sweep that archives quiet threads; nil until the data is open.
	stopArchive chan struct{}
	// dataDir is the folder beside the database, where thread worktrees are made.
	dataDir string
	dbPath  string
	// server is the inaba-server the host is signed in to (SetServer), set before modules start.
	server module.Server
	// offered is what each provider's agent last said a thread can be set to.
	offered map[string][]*inabav1.SessionOption

	bus    *bus
	served served
	// seats is who drives each thread, which the API holds its changes to.
	seats     seats
	moduleCtl atomic.Pointer[ModuleController]

	mu      sync.Mutex
	threads map[string]*thread
	// searchMu keeps two searches from indexing the same events twice.
	searchMu sync.Mutex

	// restart is closed once a restart has been asked for; see Restarts.
	restart    chan struct{}
	restarting sync.Once
	// upgrading is held while UpgradeHost replaces the binary.
	upgrading sync.Mutex
	// found is what the last check for an update found; under mu.
	found foundUpdate
	// checking is held through an automatic check, so two never both decide it is time.
	checking sync.Mutex
	// asks are the questions inaba itself has open in threads (Ask), by thread and request id, each taking its answer.
	asksMu sync.Mutex
	asks   map[askKey]chan [2]string
}

// ProviderInfo is how a provider is presented, from the host's config.
type ProviderInfo struct {
	DisplayName string
	// Disabled leaves the provider out of new threads; its threads keep running.
	Disabled bool
	// HiddenModels are model choices left out of what threads offer, by value.
	HiddenModels []string
	// Icon is an image URL to show for it.
	Icon string
}

// shown is what a provider's threads offer of what its agent does: the models the
// config hides are left out, unless one is what the thread is on.
func (h *Host) shown(providerID string, options []*inabav1.SessionOption) []*inabav1.SessionOption {
	_, info := h.provider(providerID)
	if len(info.HiddenModels) == 0 {
		return options
	}
	out := make([]*inabav1.SessionOption, len(options))
	for i, o := range options {
		out[i] = o
		if o.Category != "model" {
			continue
		}
		c := proto.Clone(o).(*inabav1.SessionOption)
		c.Choices = slices.DeleteFunc(c.Choices, func(ch *inabav1.SessionOption_Choice) bool {
			return ch.Value != o.Value && slices.Contains(info.HiddenModels, ch.Value)
		})
		out[i] = c
	}
	return out
}

// Offered is what the provider's agent last offered for its sessions, models the
// config hides included.
func (h *Host) Offered(providerID string) []*inabav1.SessionOption {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.offered[providerID]
}

// SetProviders replaces what threads can be started with. Threads already made keep
// the provider they started with.
func (h *Host) SetProviders(providers []provider.Provider, info map[string]ProviderInfo) {
	m := map[string]provider.Provider{}
	for _, p := range providers {
		m[p.ID()] = p
	}
	h.pmu.Lock()
	h.providers, h.providerInfo = m, info
	h.discovery = new(singleflight.Group)
	h.pmu.Unlock()
}

// provider returns the provider with the id, nil when there is none.
func (h *Host) provider(id string) (provider.Provider, ProviderInfo) {
	h.pmu.RLock()
	defer h.pmu.RUnlock()
	return h.providers[id], h.providerInfo[id]
}

func New(providers ...provider.Provider) *Host {
	h := &Host{restart: make(chan struct{}), threads: map[string]*thread{}, offered: map[string][]*inabav1.SessionOption{}, bus: &bus{subs: map[*subscriber]struct{}{}, deleted: map[*int]func(string){}}}
	h.discoveryCtx, h.stopDiscovery = context.WithCancel(context.Background())
	h.SetProviders(providers, nil)
	return h
}

type thread struct {
	prov provider.Provider
	// save is nil for a host running without a database.
	save *saver
	// learned is told what the agent offers, each time that changes.
	learned func([]*inabav1.SessionOption)
	// show trims what the agent offers to what the thread shows.
	show func([]*inabav1.SessionOption) []*inabav1.SessionOption
	// bus takes the thread's events to the modules that follow them.
	bus *bus
	// fromModules is what modules give the thread's agent sessions: MCP servers and instructions.
	fromModules func(*inabav1.Thread) ([]provider.MCPServer, string)
	// env is the environment modules give the thread's processes, its agent sessions and CLI.
	env func(*inabav1.Thread) []string
	// autoResume is whether a turn of the thread its agent's usage limit stopped goes on by itself (Host.autoResumes).
	autoResume func(*inabav1.Thread) bool
	// resumeTimer fires the resume planned at meta.resume_at; under mu.
	resumeTimer *time.Timer
	// autoContinue is whether the thread sends its agent's first suggestion by itself, and after how long (Host.autoContinues).
	autoContinue func(*inabav1.Thread) (bool, time.Duration)
	// continueTimer fires the send planned at meta.continue_at; under mu.
	continueTimer *time.Timer
	// suggested is what the agent last offered the person to say next, until they say something; under mu.
	suggested []string
	// copying is set while a fork copies events in: history, not news.
	copying bool
	// background is how many of each background workflow's agents run, and it has in all, by the tool
	// call that started it.
	background map[string]agentCount
	// waiting is the background tasks its agent waits on (commands, subagents), by the tool call that
	// started each, in the order they started.
	waiting []waitingTask
	// op serializes whatever starts or stops the thread's process.
	op sync.Mutex
	// deleted is set, under op, once the thread is deleted; a turn ending after that leaves no trace.
	deleted bool
	// closing is set, under mu, as the host closes: a turn its agent's end cuts short stays
	// open in the log, for the next start to resume.
	closing bool
	// importing is a thread made to take up a session from elsewhere, until that session first opens:
	// only then is its conversation brought in.
	// shortcut: kept in memory, as CreateThread opens it at once; persist it if imports may start in the terminal.
	importing bool
	// catchUp is set as the thread comes back from its agent's CLI, until the session opens: what was said
	// there, past the turns the thread already has, is brought in.
	catchUp bool
	// holds is whether the session being brought in is the one the thread has turns of, rather than one
	// taken up anew: only then are they passed over.
	holds bool
	// termStarted is when the agent's CLI last started, to tell the session it went on with.
	termStarted time.Time
	// closed is set once the host has closed: what its agents still say after that is not
	// saved, as the data may already be another host's, which a late save would set back.
	closed bool
	// asker is what the sender of the message the running turn is on may do (askedBy); under mu. Not the latest
	// sender's: one person's message must not run with the permissions of another who sent after it.
	// shortcut: kept in memory, so after a restart no one has asked until someone sends again.
	asker func(permission string) bool
	// askers are the senders' permissions of queued messages, by the message's id, taken up as each one runs; under mu.
	askers map[string]func(permission string) bool
	// stopAsked is, by tool call, the queued message that asks the agent to stop that background work
	// (StopBackground), or "" while its turn runs; under mu. A queued stop not in it is stale and is dropped.
	stopAsked map[string]string
	// reload is set, under mu, while the session waits for its turn to end to be started again (ReloadTools).
	reload bool
	// from is where the message the running turn is on came from, when another thread's agent sent it (SentFrom); under mu.
	from *inabav1.AgentFrom
	// inTurn is whether a turn, the host's or the agent's own, is open in the log, and turnAt when it started; under mu.
	inTurn bool
	turnAt *timestamppb.Timestamp

	// turnMu keeps the starts and ends of the host's turns (runTurn) and the agent's own (agentEmit) in order.
	turnMu sync.Mutex
	// prompting is set from runTurn's message to its TurnEnded; own while a turn the agent started itself is
	// open; heldOwn is one it started before runTurn's TurnEnded went out, started right after it. Under turnMu.
	prompting, own, heldOwn bool

	mu      sync.Mutex
	meta    *inabav1.Thread
	events  []*inabav1.Event
	changed chan struct{}
	sess    provider.Session
	term    *ptyterm.Terminal
	// records reads the background agents of the session recordsOf names, once it is closed (provider.AgentRecords).
	records   provider.AgentReader
	recordsOf string
}

func (t *thread) snapshot() *inabav1.Thread {
	t.mu.Lock()
	defer t.mu.Unlock()
	return proto.Clone(t.meta).(*inabav1.Thread)
}

// queueChanged tells everyone watching that the queue changed, which they read again: a message queued from
// a notification's reply, or another tab, showed nowhere else until something else had the thread read.
func (t *thread) queueChanged() {
	t.emit(&inabav1.Event{Payload: &inabav1.Event_QueueChanged{QueueChanged: &inabav1.QueueChanged{}}})
}

// emit appends an event, stamping its sequence number, and wakes subscribers.
func (t *thread) emit(e *inabav1.Event) {
	t.mu.Lock()
	defer t.mu.Unlock()
	validStrings(e.ProtoReflect())
	// An agent reports its options, commands and usage whenever it likes; only a real change is news.
	switch p := e.Payload.(type) {
	case *inabav1.Event_OptionsChanged:
		full := p.OptionsChanged.Options
		if t.show != nil {
			p.OptionsChanged.Options = t.show(full)
		}
		if proto.Equal(&inabav1.OptionsChanged{Options: t.meta.Options}, p.OptionsChanged) {
			return
		}
		t.meta.Options = p.OptionsChanged.Options
		if t.learned != nil {
			t.learned(full)
		}
	case *inabav1.Event_CommandsChanged:
		if proto.Equal(&inabav1.CommandsChanged{Commands: t.meta.Commands}, p.CommandsChanged) {
			return
		}
		t.meta.Commands = p.CommandsChanged.Commands
	case *inabav1.Event_UsageChanged:
		if proto.Equal(t.meta.Usage, p.UsageChanged.Usage) {
			return
		}
		t.meta.Usage = p.UsageChanged.Usage
	case *inabav1.Event_LayoutChanged:
		if t.meta.Layout == p.LayoutChanged.Layout {
			return
		}
		t.meta.Layout = p.LayoutChanged.Layout
	case *inabav1.Event_ThreadTitle:
		// Someone's own name for the thread stays; the agent's replaces only the first message's.
		title := threadlog.TitleFrom(p.ThreadTitle.Title)
		if t.meta.Named || title == "" || title == t.meta.Title {
			return
		}
		t.meta.Title = title
	}
	t.meta.LastSeq++
	e.Seq = t.meta.LastSeq
	e.ThreadId = t.meta.Id
	// A fork's copied events keep when they happened, so the copy reads like the original.
	if !t.copying || e.Time == nil {
		e.Time = timestamppb.Now()
	}
	if activity(e) {
		t.meta.ActivitySeq = e.Seq
		t.meta.UpdatedAt = e.Time
	}
	switch p := e.Payload.(type) {
	case *inabav1.Event_UserMessage:
		if t.meta.Title == "" {
			t.meta.Title = threadlog.TitleFrom(p.UserMessage.Text)
		}
		t.clearResume()
		t.clearContinue()
		t.suggested = nil
	case *inabav1.Event_ToolCall:
		if p.ToolCall.Title != "" {
			t.meta.Activity = p.ToolCall.Title
		}
		// A fork's copied workflows ran in another thread's session; they are not running here.
		if len(p.ToolCall.Agents) > 0 && !t.copying {
			t.meta.BackgroundAgents, t.meta.BackgroundAgentsTotal = t.countBackground(e, p.ToolCall.Agents)
			t.meta.BackgroundTasks = t.backgroundTasks()
		}
		if p.ToolCall.Background != nil && !t.copying {
			t.meta.WaitingFor = t.waitFor(e, p.ToolCall.GetBackground())
			t.meta.BackgroundTasks = t.backgroundTasks()
		}
	case *inabav1.Event_PermissionRequest, *inabav1.Event_FormRequest:
		t.meta.Status = inabav1.ThreadStatus_THREAD_STATUS_WAITING
	case *inabav1.Event_PermissionResolved:
		if t.meta.Status == inabav1.ThreadStatus_THREAD_STATUS_WAITING {
			t.meta.Status = inabav1.ThreadStatus_THREAD_STATUS_RUNNING
			if !t.inTurn {
				// Asked with no turn open, as an ACP v2 agent's background subagent asks: no TurnEnded comes.
				t.meta.Status = inabav1.ThreadStatus_THREAD_STATUS_IDLE
			}
		}
	case *inabav1.Event_TurnStarted:
		t.inTurn, t.turnAt = true, e.Time
		t.meta.Status = inabav1.ThreadStatus_THREAD_STATUS_RUNNING
		t.meta.Activity = ""
		t.meta.LastTurnFailed = false
		t.clearResume()
		t.clearContinue()
		t.suggested = nil
	case *inabav1.Event_TurnEnded:
		t.inTurn = false
		t.meta.Status = inabav1.ThreadStatus_THREAD_STATUS_IDLE
		t.meta.Activity = ""
		t.meta.LastTurnFailed = p.TurnEnded.Error != ""
		t.planResume(p.TurnEnded.Error, e.Time.AsTime())
		t.planContinue(e.Time.AsTime())
	case *inabav1.Event_PromptSuggestions:
		// Offered after its turn ended, as Claude Code does, or before: planned once both are so.
		t.suggested = p.PromptSuggestions.Suggestions
		if len(t.suggested) == 0 {
			t.clearContinue()
		} else if t.meta.ContinueAt == nil && !t.inTurn {
			t.planContinue(e.Time.AsTime())
		}
	case *inabav1.Event_ModeChanged:
		t.meta.Mode = p.ModeChanged.Mode
	case *inabav1.Event_Rewound:
		t.meta.Rewound = true
		// The failed turn, if any, was taken back with the rest.
		t.meta.LastTurnFailed = false
		t.clearResume()
		t.clearContinue()
		t.suggested = nil
	}
	t.setPhase(e)
	if t.bus != nil {
		t.bus.publish(t.meta, e, t.copying)
	}
	t.events = append(t.events, e)
	if !t.closed {
		t.save.event(e)
		// Streamed text changes nothing about the thread but its length, which the log gives.
		if _, text := e.Payload.(*inabav1.Event_TextDelta); !text {
			t.save.meta(t.meta)
		}
	}
	close(t.changed)
	t.changed = make(chan struct{})
}

// agentEmit takes what the agent's session says. A turn it starts and ends itself is the agent's own, with no
// message: the thread is at work while it runs, what is sent meanwhile queues, and the queue goes on once it ends.
// It takes no snapshot of the folder, so it shows no changes of its own. One started before the host's turn has
// ended in the log starts right after it; one ending while the host's turn is open was taken up by it (runTurn).
func (t *thread) agentEmit(e *inabav1.Event) {
	switch {
	case e.GetTurnStarted() != nil:
		t.turnMu.Lock()
		defer t.turnMu.Unlock()
		switch {
		case t.prompting:
			t.heldOwn = true
		case !t.own:
			t.own = true
			t.emit(e)
		}
	case e.GetTurnEnded() != nil:
		t.mu.Lock()
		closing := t.closing
		t.mu.Unlock()
		// The host closing ends the agent; the turn stays open in the log, as a turn of the host's does.
		if closing {
			return
		}
		t.turnMu.Lock()
		ends := t.own && !t.prompting
		t.heldOwn = false
		if ends {
			t.own = false
			t.emit(e)
		}
		t.turnMu.Unlock()
		if ends {
			t.runNextLater()
		}
	case e.GetPermissionResolved() != nil:
		t.emit(e)
		// Answered with no turn open, the thread is idle again: what queued meanwhile goes on.
		t.runNextLater()
	case e.GetSessionCursor() != nil:
		// The provider gives it with the answer that its prompt went in, which is the message runTurn emitted
		// just before sending it.
		t.mu.Lock()
		for _, was := range slices.Backward(t.events) {
			if was.GetUserMessage() != nil {
				e.GetSessionCursor().Seq = was.Seq
				break
			}
		}
		t.mu.Unlock()
		t.emit(e)
	default:
		t.emit(e)
	}
}

// runNextLater runs the queue's next message if the thread is free, once it can take t.op.
func (t *thread) runNextLater() {
	go func() {
		t.op.Lock()
		defer t.op.Unlock()
		if !t.deleted {
			t.runNext()
		}
	}()
}

// activity reports whether an event moves the conversation, as opposed to bookkeeping (layout,
// options, usage, commands, mode, provider, the agent's title, raw provider output) that someone
// opening the thread or the agent starting up produces. A new event type counts as bookkeeping
// until it is listed here.
func activity(e *inabav1.Event) bool {
	// Where a thread's conversation was sent is said in it, but nothing moved in it: it stays as read and as old as it was.
	if e.GetNotice().GetSentTo() != nil {
		return false
	}
	switch e.Payload.(type) {
	case *inabav1.Event_UserMessage, *inabav1.Event_TextDelta, *inabav1.Event_ToolCall, *inabav1.Event_Plan,
		*inabav1.Event_PermissionRequest, *inabav1.Event_PermissionResolved, *inabav1.Event_FormRequest, *inabav1.Event_Notice, *inabav1.Event_Compaction,
		*inabav1.Event_TurnStarted, *inabav1.Event_TurnEnded, *inabav1.Event_TurnChanges, *inabav1.Event_Rewound:
		return true
	}
	return false
}

// agentCount is a background workflow's agents: how many run, how many it has in all, and they themselves
// while any runs; seq is the event that first carried the call that started it, and at when the host first
// heard of its agents.
type agentCount struct {
	running, total uint32
	agents         []*inabav1.WorkflowAgent
	seq            uint64
	at             *timestamppb.Timestamp
}

// countBackground notes how many of a workflow's agents still run, and answers how many run across
// all the thread's workflows, and how many those still running have in all. t.mu is held.
func (t *thread) countBackground(e *inabav1.Event, agents []*inabav1.WorkflowAgent) (running, total uint32) {
	toolCallID := e.GetToolCall().GetId()
	was := t.background[toolCallID]
	c := agentCount{seq: was.seq, at: was.at}
	if c.seq == 0 {
		c.seq, _ = t.callStart(e)
		c.at = e.Time
	}
	for _, a := range agents {
		if !a.Done && !a.Stopped {
			c.running++
		}
	}
	// A workflow that has ended is no longer counted, its finished agents with it.
	if c.running > 0 {
		c.total, c.agents = uint32(len(agents)), agents
	}
	if t.background == nil {
		t.background = map[string]agentCount{}
	}
	t.background[toolCallID] = c
	for _, n := range t.background {
		running += n.running
		total += n.total
	}
	return running, total
}

// waitingTask is a background task the agent waits on: the call that started it, what it is for, the event
// that first carried that call and its kind, and when it started.
type waitingTask struct {
	call, what string
	seq        uint64
	kind       string
	at         *timestamppb.Timestamp
}

// waitFor notes the background task the tool call of e started, by what it is for, or its end with ""; it
// returns what all of them still running are for, oldest first. t.mu is held.
func (t *thread) waitFor(e *inabav1.Event, what string) []string {
	toolCallID := e.GetToolCall().GetId()
	t.waiting = slices.DeleteFunc(t.waiting, func(w waitingTask) bool { return w.call == toolCallID })
	if what != "" {
		seq, kind := t.callStart(e)
		t.waiting = append(t.waiting, waitingTask{toolCallID, what, seq, kind, e.Time})
	}
	whats := make([]string, len(t.waiting))
	for i, w := range t.waiting {
		whats[i] = w.what
	}
	return whats
}

// inBackground says the thread's agent still has work going on after its turn: a workflow's agents, or
// tasks it waits on. Its session must not be closed under them.
func inBackground(meta *inabav1.Thread) bool {
	return meta.BackgroundAgents > 0 || len(meta.WaitingFor) > 0
}

// after returns the events past seq and a channel closed when more arrive.
func (t *thread) after(seq uint64, limit int) ([]*inabav1.Event, <-chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	evs := t.events[t.index(seq):]
	if limit > 0 && len(evs) > limit {
		evs = evs[:limit]
	}
	return evs, t.changed
}

// index is where the first event past seq is in the log, found by number: a save that
// failed leaves a gap, so seq is not the slice offset. Called with t.mu held.
func (t *thread) index(seq uint64) int {
	return sort.Search(len(t.events), func(i int) bool { return t.events[i].Seq > seq })
}

// turnStart is where reading n events back from before (0: the end) starts, as the seq to read
// after: moved back to the user's message that began that turn, so a viewer starts at a turn,
// unless that is more than n further back, as one long turn can be tens of thousands of events.
// Even then it starts where a message does, never partway into one's text.
func (t *thread) turnStart(before uint64, n int) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	// Worked out as an offset in the log, answered as the seq of the event before it.
	seqBefore := func(i uint64) uint64 {
		if i == 0 {
			return 0
		}
		return t.events[i-1].Seq
	}
	end := uint64(len(t.events))
	if before > 0 {
		end = uint64(t.index(before - 1))
	}
	if end <= uint64(n) {
		return 0
	}
	start := end - uint64(n)
	for i := start; i+uint64(n) >= start; i-- {
		if t.events[i].GetUserMessage() != nil {
			return seqBefore(i)
		}
		if i == 0 {
			return 0
		}
	}
	return seqBefore(t.messageStart(start))
}

// logStart is where a log read from its last n events before a seq (0: the end) begins: turnStart, taken further
// back while what it reads shows nothing, as when a long workflow's updates to a tool called above fill the n.
func (t *thread) logStart(before uint64, n int) uint64 {
	seq := t.turnStart(before, n)
	for seq > 0 {
		evs, _ := t.after(seq, 0)
		l := threadlog.New()
		l.Apply(evs)
		if len(l.Items()) > 0 {
			break
		}
		seq = t.turnStart(seq+1, n)
	}
	return seq
}

// validLanguage is whether a thread's language is empty or looks like a BCP 47 tag: what a
// person picks goes into the agent's instructions, so nothing else may.
func validLanguage(tag string) bool {
	if len(tag) > 35 {
		return false
	}
	for i, part := range strings.Split(tag, "-") {
		if tag == "" {
			return true
		}
		if part == "" || len(part) > 8 || (i == 0 && len(part) < 2) {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				return false
			}
		}
	}
	return true
}

// messages is the thread's user messages and rewinds, light and with each message's text cut
// to what a map of the conversation shows of it.
func (t *thread) messages() []*inabav1.Event {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []*inabav1.Event
	for _, e := range t.events {
		switch m := e.Payload.(type) {
		case *inabav1.Event_Rewound:
			out = append(out, e)
		case *inabav1.Event_UserMessage:
			c := light(e)
			if r := []rune(m.UserMessage.Text); len(r) > mapText {
				if c == e {
					c = proto.Clone(e).(*inabav1.Event)
				}
				c.GetUserMessage().Text = string(r[:mapText])
			}
			out = append(out, c)
		}
	}
	return out
}

// How much of a message's text the map of a conversation gets: its first line, and some.
const mapText = 300

// messageStart moves i back to the first event of the message the event at i is a piece of:
// a viewer joins a run of text pieces of one kind into one message, and markdown read from
// partway through it, as from inside a code block, shows wrong. Called with t.mu held.
func (t *thread) messageStart(i uint64) uint64 {
	for i > 0 && quiet(t.events[i]) {
		i--
	}
	for d := t.events[i].GetTextDelta(); d != nil && i > 0; {
		j := i - 1
		// What adds nothing to the conversation does not end a message.
		for j > 0 && quiet(t.events[j]) {
			j--
		}
		prev := t.events[j].GetTextDelta()
		if prev == nil || prev.Kind != d.Kind {
			break
		}
		i = j
	}
	return i
}

// quiet is whether an event leaves the conversation as it reads, so text either side of it is one message.
func quiet(e *inabav1.Event) bool {
	switch e.Payload.(type) {
	case *inabav1.Event_OptionsChanged, *inabav1.Event_CommandsChanged, *inabav1.Event_UsageChanged, *inabav1.Event_LayoutChanged, *inabav1.Event_ThreadTitle, *inabav1.Event_QueueChanged,
		*inabav1.Event_SessionCursor, *inabav1.Event_Forked:
		return true
	}
	return false
}

func (t *thread) openSession(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	meta := t.snapshot()
	cfg := provider.Config{Cwd: meta.Cwd, NativeSessionID: meta.NativeSessionId, Language: meta.Language}
	// A thread taking up a session from elsewhere has none of its conversation yet: it is brought in.
	t.mu.Lock()
	cfg.Replay, cfg.CatchUp = t.importing, t.catchUp
	from := meta.ForkFrom
	if from != nil && !cfg.Replay && !cfg.CatchUp {
		cfg.ForkSessionID, cfg.ForkCursorID = from.SessionId, from.CursorId
	}
	if (cfg.Replay || cfg.CatchUp) && t.holds {
		var seqs []uint64
		cfg.Held, seqs = heldTurns(t.events)
		// Taken back elsewhere: so it reads here too, the session going on as it is.
		cfg.Rewind = func(held int) {
			t.emit(&inabav1.Event{Payload: &inabav1.Event_Rewound{Rewound: &inabav1.Rewound{ToSeq: seqs[held], Elsewhere: true}}})
		}
	}
	t.mu.Unlock()
	if t.fromModules != nil {
		cfg.MCPServers, cfg.Instructions = t.fromModules(meta)
	}
	if t.env != nil {
		cfg.Env = t.env(meta)
	}
	sess, err := t.prov.Open(ctx, cfg, t.agentEmit)
	if err != nil {
		if cfg.ForkSessionID != "" {
			// The fork may be what failed (the agent died on it, or ran out of time): not tried again, the
			// conversation going over as text in the session the next turn starts.
			t.mu.Lock()
			t.meta.ForkFrom = nil
			t.save.meta(t.meta)
			t.mu.Unlock()
		}
		return connect.NewError(connect.CodeUnavailable, "could not start "+meta.Provider+": "+err.Error()).WithCause(err)
	}
	// A fresh agent process starts from its defaults. Put back what the user had chosen.
	chosen := map[string]string{}
	for _, was := range meta.Options {
		chosen[was.Id] = was.Value
	}
	t.applyOptions(ctx, sess, chosen)
	f, _ := sess.(provider.Forker)
	forked := cfg.ForkSessionID != "" && f != nil && f.Forked()
	t.mu.Lock()
	closing := t.closing
	if !closing {
		t.sess = sess
		t.importing, t.catchUp = false, false
		t.meta.NativeSessionId = sess.NativeSessionID()
		if t.meta.ForkFrom != nil {
			// Tried once: a fork refused is not tried again, the conversation going over as text instead.
			t.meta.ForkFrom = nil
			if forked {
				// The fork holds the conversation as it stands, so none is handed over.
				t.meta.Rewound = false
			}
		}
		t.save.meta(t.meta)
	}
	t.mu.Unlock()
	if closing {
		// The host closed while it started; nothing would end it otherwise.
		_ = sess.Close()
		return connect.NewError(connect.CodeUnavailable, "the host is closing")
	}
	if forked {
		t.emit(&inabav1.Event{Payload: &inabav1.Event_Forked{Forked: &inabav1.SessionCursor{SessionId: from.SessionId, CursorId: from.CursorId}}})
	}
	return nil
}

func (t *thread) closeSession() {
	t.mu.Lock()
	sess := t.sess
	t.sess = nil
	t.mu.Unlock()
	if sess != nil {
		_ = sess.Close()
	}
}

func (t *thread) closeTerminal() {
	t.mu.Lock()
	term := t.term
	t.term = nil
	t.mu.Unlock()
	if term != nil {
		term.Close()
	}
}

// structured returns the live session, or why structured calls cannot run.
func (t *thread) structured() (provider.Session, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.meta.Mode != inabav1.ThreadMode_THREAD_MODE_STRUCTURED {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			"thread is in terminal mode, where structured calls are not supported; switch it to structured mode first")
	}
	return t.sess, nil
}

func (h *Host) thread(id string) (*thread, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t := h.threads[id]
	if t == nil {
		return nil, connect.NewError(connect.CodeNotFound, "no thread "+id)
	}
	return t, nil
}

// checkDir reports why a path cannot be a working directory on this host.
func checkDir(path string) error {
	if !filepath.IsAbs(path) {
		return connect.NewError(connect.CodeInvalidArgument, "the folder must be an absolute path")
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return connect.NewError(connect.CodeInvalidArgument, "the folder does not exist on this host")
	}
	return nil
}

func (h *Host) ListProviders(ctx context.Context, _ *inabav1.ListProvidersRequest) (*inabav1.ListProvidersResponse, error) {
	res := &inabav1.ListProvidersResponse{}
	h.pmu.RLock()
	providers, info, discovery := h.providers, h.providerInfo, h.discovery
	h.pmu.RUnlock()
	var wg sync.WaitGroup
	for id, p := range providers {
		if info[id].Disabled {
			continue
		}
		tr, ok := p.(provider.TerminalResumer)
		_, terminalOnly := p.(provider.TerminalOnly)
		h.mu.Lock()
		offered, known := h.offered[id]
		h.mu.Unlock()
		entry := &inabav1.Provider{
			Id:         id,
			Terminal:   ok && len(tr.TerminalCommand("")) > 0,
			Structured: !terminalOnly,
			// shortcut: every structured provider so far has raw threads; ask the provider once one does not.
			Raw:         !terminalOnly,
			DisplayName: cmp.Or(info[id].DisplayName, id),
			Icon:        info[id].Icon,
		}
		res.Providers = append(res.Providers, entry)
		if d, ok := p.(provider.OptionDiscoverer); ok && !terminalOnly && !known {
			wg.Go(func() { entry.Options = h.shown(id, h.discoverOptions(ctx, discovery, id, d)) })
		} else {
			entry.Options = h.shown(id, offered)
		}
	}
	wg.Wait()
	sort.Slice(res.Providers, func(i, j int) bool { return res.Providers[i].Id < res.Providers[j].Id })
	return res, nil
}

// discoverOptions fills a cold cache before any of the provider's threads exist.
func (h *Host) discoverOptions(ctx context.Context, discovery *singleflight.Group, id string, d provider.OptionDiscoverer) []*inabav1.SessionOption {
	if ctx.Err() != nil {
		return h.Offered(id)
	}
	done := discovery.DoChan(id, func() (any, error) {
		h.mu.Lock()
		cached, known := h.offered[id]
		h.mu.Unlock()
		if known {
			return cached, nil
		}
		// A caller closing its picker must not cancel another caller's discovery.
		ctx, cancel := context.WithTimeout(h.discoveryCtx, openTimeout)
		defer cancel()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		options, err := d.DiscoverOptions(ctx)
		if err != nil {
			// The provider can still be listed, and a later read can try again.
			return nil, err
		}
		h.pmu.RLock()
		defer h.pmu.RUnlock()
		h.mu.Lock()
		defer h.mu.Unlock()
		// A real session may have reported its options while discovery was running.
		if cached, known := h.offered[id]; known {
			return cached, nil
		}
		if h.discovery == discovery {
			h.offered[id] = options
		}
		return options, nil
	})
	select {
	case result := <-done:
		if options, ok := result.Val.([]*inabav1.SessionOption); ok {
			return options
		}
	case <-ctx.Done():
	}
	return h.Offered(id)
}

func (h *Host) CreateThread(ctx context.Context, req *inabav1.CreateThreadRequest) (*inabav1.Thread, error) {
	prov, info := h.provider(req.Provider)
	if prov == nil || info.Disabled {
		return nil, connect.NewError(connect.CodeInvalidArgument, "unknown provider "+req.Provider)
	}
	id := randomID()
	var project *Project
	if req.ProjectId == "" {
		// Outside a project a thread can start in any folder, which takes its own permission.
		if err := may(ctx, rpc.PermThreadsAnywhere); err != nil {
			return nil, err
		}
	} else {
		if h.projects != nil {
			var err error
			if project, err = h.projects.Get(req.ProjectId); err != nil {
				return nil, connect.NewError(connect.CodeInternal, "could not read the project").WithCause(err)
			}
		}
		if project == nil {
			return nil, connect.NewError(connect.CodeNotFound, "no project "+req.ProjectId)
		}
		req.Cwd = project.Cwd
	}
	if req.Worktree != nil {
		if project == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "a worktree is made from a project; name one")
		}
		dir, err := h.addWorktree(ctx, project, id, req.Worktree)
		if err != nil {
			return nil, err
		}
		req.Cwd = dir
	}
	if err := checkDir(req.Cwd); err != nil {
		return nil, err
	}
	if !validLanguage(req.Language) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "language must be a BCP 47 tag such as ko or zh-Hant")
	}
	if req.NativeSessionId != "" {
		if taken := h.threadOf(req.Provider, req.NativeSessionId); taken != "" {
			return nil, connect.NewError(connect.CodeAlreadyExists, "thread "+taken+" already goes on with that session")
		}
	}
	t := &thread{
		prov:         prov,
		save:         h.save,
		learned:      h.learn(req.Provider),
		show:         func(o []*inabav1.SessionOption) []*inabav1.SessionOption { return h.shown(req.Provider, o) },
		bus:          h.bus,
		fromModules:  h.sessionExtras,
		env:          h.threadEnv,
		autoResume:   h.autoResumes,
		autoContinue: h.autoContinues,
		changed:      make(chan struct{}),
		// Taking up a session from elsewhere brings its conversation in as it opens.
		importing: req.NativeSessionId != "",
		meta: &inabav1.Thread{
			Id: id, Provider: req.Provider, Cwd: req.Cwd, Title: req.Title, ProjectId: req.ProjectId, Worktree: req.Worktree != nil, Language: req.Language,
			NativeSessionId: req.NativeSessionId,
			Mode:            inabav1.ThreadMode_THREAD_MODE_STRUCTURED,
			Status:          inabav1.ThreadStatus_THREAD_STATUS_IDLE,
			// No turn yet, so none to time.
			Phase:     rules.PhaseDone,
			CreatedAt: timestamppb.Now(),
			UpdatedAt: timestamppb.Now(),
		},
	}
	var err error
	if _, terminalOnly := prov.(provider.TerminalOnly); terminalOnly || req.Mode == inabav1.ThreadMode_THREAD_MODE_TERMINAL {
		err = t.startTerminal()
	} else if err = t.openSession(ctx); err == nil {
		t.mu.Lock()
		sess := t.sess
		t.mu.Unlock()
		t.applyOptions(ctx, sess, req.Options)
	}
	if err != nil {
		// The thread never came to be; neither should the worktree made for it, nor what its agent said while
		// starting, as the part of a conversation it was bringing in: closed first, so nothing writes it again.
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
		t.save.delete(t.meta.Id)
		h.bus.gone(t.meta.Id)
		h.removeWorktree(ctx, t.meta)
		return nil, err
	}
	h.mu.Lock()
	h.threads[t.meta.Id] = t
	h.mu.Unlock()
	return t.snapshot(), nil
}

func (h *Host) ListThreads(context.Context, *inabav1.ListThreadsRequest) (*inabav1.ListThreadsResponse, error) {
	h.mu.Lock()
	threads := make([]*thread, 0, len(h.threads))
	for _, t := range h.threads {
		threads = append(threads, t)
	}
	h.mu.Unlock()
	res := &inabav1.ListThreadsResponse{}
	for _, t := range threads {
		res.Threads = append(res.Threads, listed(t.snapshot()))
	}
	sort.Slice(res.Threads, func(i, j int) bool {
		a, b := res.Threads[i].CreatedAt.AsTime(), res.Threads[j].CreatedAt.AsTime()
		// Threads made in the same instant keep one order, not the map's, so lists do not reshuffle.
		if a.Equal(b) {
			return res.Threads[i].Id < res.Threads[j].Id
		}
		return a.After(b)
	})
	return res, nil
}

// listed lightens a thread's snapshot for the list, which is read again and again over what may be a slow
// link: the parts only a thread's own screen shows are left to GetThread and its events. Commands and
// options alone are most of a thread's size, and a queued image is up to 5 MiB.
func listed(th *inabav1.Thread) *inabav1.Thread {
	// The layout stays: it is small, and a thread opens with its own panels rather than the default's.
	th.Commands, th.Options, th.Usage = nil, nil, nil
	for _, q := range th.Queue {
		for _, a := range q.Attachments {
			a.Data = nil
		}
	}
	return th
}

func (h *Host) GetThread(_ context.Context, req *inabav1.GetThreadRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	meta := t.snapshot()
	// Only a session with a conversation, and a command that names it: the plain one starts afresh.
	if native := t.resumable(); native != "" {
		if argv, err := t.terminalCommand(native); err == nil && strings.Contains(strings.Join(argv, " "), native) {
			meta.ResumeCommand = argv
		}
	}
	return meta, nil
}

func (h *Host) UpdateThread(ctx context.Context, req *inabav1.UpdateThreadRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	// The agent and its language change the running work, so they are the driver's; a title, a pin or putting the
	// thread away does not, and is anyone's on the host.
	if req.Provider != nil || req.Language != nil {
		if err := h.seats.may(ctx, req.ThreadId); err != nil {
			return nil, err
		}
	}
	if req.Provider != nil {
		if err := h.switchProvider(ctx, t, *req.Provider); err != nil {
			return nil, err
		}
	}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "a thread needs a title")
		}
		t.mu.Lock()
		t.meta.Title = threadlog.TitleFrom(title)
		t.meta.Named = true
		t.save.meta(t.meta)
		// Told on the bus alone, not logged: a Live Activity following the thread shows the new title.
		if t.bus != nil {
			t.bus.publish(t.meta, &inabav1.Event{ThreadId: t.meta.Id, Time: timestamppb.Now(), Payload: &inabav1.Event_ThreadTitle{ThreadTitle: &inabav1.ThreadTitle{Title: t.meta.Title}}}, false)
		}
		t.mu.Unlock()
	}
	if req.Language != nil {
		if err := setLanguage(t, *req.Language); err != nil {
			return nil, err
		}
	}
	if req.Pinned != nil {
		pinned := ""
		if *req.Pinned {
			pinned = "1"
		}
		if err := h.SetLabel(req.ThreadId, "pinned", pinned); err != nil {
			return nil, err
		}
	}
	if req.Archived != nil {
		archived := ""
		if *req.Archived {
			archived = "1"
		}
		if err := h.SetLabel(req.ThreadId, "archived", archived); err != nil {
			return nil, err
		}
	}
	return t.snapshot(), nil
}

// threadOf is the thread that goes on with a provider's native session, if one does.
func (h *Host) threadOf(providerID, nativeID string) string {
	h.mu.Lock()
	threads := make([]*thread, 0, len(h.threads))
	for _, t := range h.threads {
		threads = append(threads, t)
	}
	h.mu.Unlock()
	for _, t := range threads {
		if m := t.snapshot(); m.Provider == providerID && m.NativeSessionId == nativeID {
			return m.Id
		}
	}
	return ""
}

// ListProviderSessions lists the sessions a provider's agent keeps in a project's folder, or another
// folder for those who may start threads anywhere, marking those a thread already goes on with.
func (h *Host) ListProviderSessions(ctx context.Context, req *inabav1.ListProviderSessionsRequest) (*inabav1.ListProviderSessionsResponse, error) {
	prov, info := h.provider(req.Provider)
	if prov == nil || info.Disabled {
		return nil, connect.NewError(connect.CodeInvalidArgument, "unknown provider "+req.Provider)
	}
	lister, ok := prov.(provider.SessionLister)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, provider.ErrNoSessionList.Error())
	}
	cwd := req.Cwd
	if req.ProjectId != "" {
		var project *Project
		if h.projects != nil {
			var err error
			if project, err = h.projects.Get(req.ProjectId); err != nil {
				return nil, connect.NewError(connect.CodeInternal, "could not read the project").WithCause(err)
			}
		}
		if project == nil {
			return nil, connect.NewError(connect.CodeNotFound, "no project "+req.ProjectId)
		}
		cwd = project.Cwd
	} else if err := may(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	if err := checkDir(cwd); err != nil {
		return nil, err
	}
	list, err := lister.Sessions(ctx, cwd)
	if errors.Is(err, provider.ErrNoSessionList) {
		return nil, connect.NewError(connect.CodeUnimplemented, err.Error())
	} else if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, "could not ask "+req.Provider+" for its sessions: "+err.Error())
	}
	res := &inabav1.ListProviderSessionsResponse{}
	for _, s := range list {
		ps := &inabav1.ProviderSession{Id: s.ID, Title: s.Title, Cwd: s.Cwd, ThreadId: h.threadOf(req.Provider, s.ID)}
		if !s.UpdatedAt.IsZero() {
			ps.UpdatedAt = timestamppb.New(s.UpdatedAt)
		}
		res.Sessions = append(res.Sessions, ps)
	}
	return res, nil
}

// setLanguage changes the language an idle thread's agent talks in. The agent is told it as its session
// opens, so the session is let go: the next turn opens it again, resuming it where the agent can.
func setLanguage(t *thread, tag string) error {
	if !validLanguage(tag) {
		return connect.NewError(connect.CodeInvalidArgument, "language must be a BCP 47 tag such as ko or zh-Hant")
	}
	t.op.Lock()
	defer t.op.Unlock()
	meta := t.snapshot()
	if meta.Language == tag {
		return nil
	}
	// Closing the session would also end agents it still runs in the background.
	if meta.Status != inabav1.ThreadStatus_THREAD_STATUS_IDLE || inBackground(meta) {
		return connect.NewError(connect.CodeFailedPrecondition, "the language can be changed only while the thread is idle")
	}
	if meta.Mode == inabav1.ThreadMode_THREAD_MODE_STRUCTURED {
		t.closeSession()
	}
	t.mu.Lock()
	t.meta.Language = tag
	t.save.meta(t.meta)
	t.mu.Unlock()
	return nil
}

// switchProvider moves an idle thread to another provider's agent. The old agent's memory does
// not come along, so the next turn hands the new one the conversation so far.
func (h *Host) switchProvider(ctx context.Context, t *thread, id string) error {
	prov, info := h.provider(id)
	if prov == nil || info.Disabled {
		return connect.NewError(connect.CodeInvalidArgument, "unknown provider "+id)
	}
	if _, terminalOnly := prov.(provider.TerminalOnly); terminalOnly {
		return connect.NewError(connect.CodeInvalidArgument, id+" only runs in a terminal; start a new thread for it")
	}
	t.op.Lock()
	defer t.op.Unlock()
	meta := t.snapshot()
	if meta.Provider == id {
		return nil
	}
	if meta.Mode != inabav1.ThreadMode_THREAD_MODE_STRUCTURED || meta.Status != inabav1.ThreadStatus_THREAD_STATUS_IDLE {
		return connect.NewError(connect.CodeFailedPrecondition, "the provider can be changed only while the thread is idle")
	}
	_, was := h.provider(meta.Provider)
	t.closeSession()
	t.mu.Lock()
	t.prov = prov
	t.learned = h.learn(id)
	t.show = func(o []*inabav1.SessionOption) []*inabav1.SessionOption { return h.shown(id, o) }
	t.meta.Provider = id
	t.meta.NativeSessionId = ""
	t.meta.Options = nil
	// A point in the old agent's session, which the new one cannot fork.
	t.meta.ForkFrom = nil
	// Kept from the first switch, if turns have not run since: the conversation is still the old agent's.
	if t.meta.HandoffFrom == "" {
		t.meta.HandoffFrom = cmp.Or(was.DisplayName, meta.Provider)
	}
	t.save.meta(t.meta)
	t.mu.Unlock()
	t.emit(&inabav1.Event{Payload: &inabav1.Event_ProviderChanged{ProviderChanged: &inabav1.ProviderChanged{Provider: id, From: meta.Provider}}})
	// Started now, so the new agent's models show before the next message; failing that, the next turn starts it.
	if err := t.openSession(ctx); err != nil {
		slog.Warn("could not start the new provider yet", "thread", meta.Id, "provider", id, "error", err)
	}
	return nil
}

// maxLayout bounds what one thread's screen layout may take in its record and log.
const maxLayout = 16 << 10

func (h *Host) SetLayout(_ context.Context, req *inabav1.SetLayoutRequest) (*inabav1.Thread, error) {
	if len(req.Layout) > maxLayout {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a layout is at most 16 KiB")
	}
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	// An event, so everyone following the thread moves with it.
	t.emit(&inabav1.Event{Payload: &inabav1.Event_LayoutChanged{LayoutChanged: &inabav1.LayoutChanged{Layout: req.Layout}}})
	return t.snapshot(), nil
}

func (h *Host) DeleteThread(ctx context.Context, req *inabav1.DeleteThreadRequest) (*inabav1.DeleteThreadResponse, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	delete(h.threads, req.ThreadId)
	h.mu.Unlock()
	t.op.Lock()
	t.deleted = true
	t.op.Unlock()
	// Closed first: what the dying turn still says would otherwise be saved after the delete, bringing the thread back.
	t.mu.Lock()
	t.closed = true
	t.clearResume()
	t.clearContinue()
	t.mu.Unlock()
	t.closeSession()
	t.closeTerminal()
	t.save.delete(req.ThreadId)
	_ = h.dropSetting(autoResumeKey + ":t:" + req.ThreadId)
	_ = h.dropSetting(autoContinueKey + ":t:" + req.ThreadId)
	h.bus.gone(req.ThreadId)
	dropCheckpoints(ctx, t.snapshot().Cwd, req.ThreadId)
	h.removeWorktree(ctx, t.snapshot())
	_ = os.RemoveAll(filepath.Join(t.snapshot().Cwd, uploadsDir(req.ThreadId)))
	return &inabav1.DeleteThreadResponse{}, nil
}

// Close stops thread processes and cancels option discovery.
func (h *Host) Close() {
	h.stopDiscovery()
	h.mu.Lock()
	if h.stopArchive != nil {
		close(h.stopArchive)
		h.stopArchive = nil
	}
	threads := h.threads
	h.threads = map[string]*thread{}
	h.mu.Unlock()
	// All first: closing one agent can take seconds, and another's turn ending then is no failure.
	for _, t := range threads {
		t.mu.Lock()
		t.closing = true
		t.mu.Unlock()
	}
	for _, t := range threads {
		t.closeSession()
		t.closeTerminal()
	}
	for _, t := range threads {
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
	}
}

func (h *Host) StartTurn(ctx context.Context, req *inabav1.StartTurnRequest) (*inabav1.StartTurnResponse, error) {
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
	if t.deleted {
		return nil, connect.NewError(connect.CodeNotFound, "no thread "+req.ThreadId)
	}
	meta := t.snapshot()
	req.Attachments = named(meta.Cwd, req.Attachments)
	if err := checkAttachments(meta.Cwd, nil, req.Attachments); err != nil {
		return nil, err
	}
	if err := saveUploads(ctx, meta.Cwd, meta.Id, req.Attachments); err != nil {
		return nil, err
	}
	h.bringBack(meta)
	asker, from := askedBy(ctx), agentFrom(ctx)
	if from != nil {
		// Another thread's agent's words: nothing here is asked by anyone who holds a permission.
		asker = nil
	}
	msg := &inabav1.UserMessage{Text: req.Text, Attachments: req.Attachments, From: from}
	busy := meta.Status != inabav1.ThreadStatus_THREAD_STATUS_IDLE
	if !busy && len(meta.Queue) == 0 {
		t.mu.Lock()
		t.asker = asker
		t.mu.Unlock()
		return &inabav1.StartTurnResponse{}, t.runTurn(ctx, msg)
	}

	// A turn is running, or older messages are still waiting: this one takes its place in line.
	queued := &inabav1.QueuedMessage{Id: randomID(), Text: req.Text, Attachments: req.Attachments, From: from}
	t.mu.Lock()
	if req.Interrupt && busy {
		t.meta.Queue = append([]*inabav1.QueuedMessage{queued}, t.meta.Queue...)
	} else {
		t.meta.Queue = append(t.meta.Queue, queued)
	}
	if t.askers == nil {
		t.askers = map[string]func(string) bool{}
	}
	t.askers[queued.Id] = asker
	// Sending a message is a go-ahead for whatever was held back.
	t.meta.QueuePaused = false
	t.save.meta(t.meta)
	t.mu.Unlock()
	t.queueChanged()
	switch {
	case !busy:
		t.runNext()
	case req.Interrupt && sess != nil:
		_ = sess.Interrupt(ctx)
	}
	return &inabav1.StartTurnResponse{QueuedId: queued.Id}, nil
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// runTurn starts a turn and returns once it is under way. The caller holds t.op.
func (t *thread) runTurn(ctx context.Context, msg *inabav1.UserMessage) error {
	sess, _ := t.structured()
	if sess == nil {
		// The last turn took the process down with it; start it again on the same thread.
		if err := t.openSession(ctx); err != nil {
			return err
		}
		sess, _ = t.structured()
	}
	prompt := t.prompt(msg)
	t.mu.Lock()
	t.from = msg.From
	t.mu.Unlock()
	user := &inabav1.Event{Payload: &inabav1.Event_UserMessage{UserMessage: msg}}
	t.turnMu.Lock()
	if t.own {
		// The agent's own turn, begun after the thread was found idle, takes the message in (ACP v2): it ends
		// here and the person's begins; the agent's own end of it is dropped (agentEmit).
		t.own = false
		t.emit(&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{}}})
	}
	t.prompting = true
	t.emit(user)
	t.emit(&inabav1.Event{Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}})
	t.turnMu.Unlock()
	// Rewind finds the turn's snapshot by the user message's own number, whatever was emitted around it.
	meta := t.snapshot()
	turn := turnRef(meta.Id, user.Seq)
	go func() {
		// What the folder holds before the agent touches it, to tell afterwards what the turn changed.
		before, _ := snapshot(context.Background(), meta.Cwd, turn+"-before")
		// Every way a turn can end, including the process dying, lands here.
		stop, err := sess.Prompt(context.Background(), prompt)
		t.mu.Lock()
		closing := t.closing
		t.mu.Unlock()
		if err != nil && closing {
			return
		}
		ended := &inabav1.TurnEnded{StopReason: stop}
		if r, ok := sess.(provider.TurnUsageReporter); ok {
			ended.Usage = r.LastTurnUsage()
		}
		if err != nil {
			ended.Error = err.Error()
			var turnErr *provider.TurnError
			if !errors.As(err, &turnErr) {
				// Not the agent refusing the turn: its process is gone.
				ended.Error = "the agent stopped before finishing this turn (" + err.Error() + ")"
				t.closeSession()
			}
		} else {
			ended.Error = unfinished(stop)
		}
		t.op.Lock()
		defer t.op.Unlock()
		if t.deleted {
			return
		}
		// Snapshot before TurnEnded makes the thread idle, so no next turn's edits land in this one's changes.
		var changes *inabav1.TurnChanges
		if before != "" {
			after, _ := snapshot(context.Background(), meta.Cwd, turn+"-after")
			changes = turnChanges(context.Background(), meta.Cwd, before, after)
		}
		t.mu.Lock()
		// A stop asked whose turn is over may be asked again, if the agent did not stop it.
		maps.DeleteFunc(t.stopAsked, func(_, queued string) bool { return queued == "" })
		t.mu.Unlock()
		t.turnMu.Lock()
		t.prompting = false
		t.emit(&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: ended}})
		if changes != nil {
			t.emit(&inabav1.Event{Payload: &inabav1.Event_TurnChanges{TurnChanges: changes}})
		}
		if t.heldOwn {
			t.heldOwn, t.own = false, true
			t.emit(&inabav1.Event{Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}})
		}
		t.turnMu.Unlock()
		t.reloadAfterTurn()
		t.runNext()
	}()
	return nil
}

// runNext starts the turn for the message at the head of the queue, if the thread is
// free to take it. The caller holds t.op.
func (t *thread) runNext() {
	t.mu.Lock()
	// A stop asked of a background task (StopBackground) goes ahead of a paused queue, which it leaves paused.
	ready := t.meta.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE && t.meta.Mode == inabav1.ThreadMode_THREAD_MODE_STRUCTURED &&
		len(t.meta.Queue) > 0 && (!t.meta.QueuePaused || t.meta.Queue[0].StopTask != "") && !t.closing
	var next *inabav1.QueuedMessage
	dropped := false
	for ready {
		next, t.meta.Queue = t.meta.Queue[0], t.meta.Queue[1:]
		if next.StopTask == "" || t.stopRuns(next.Id) {
			break
		}
		// Its task ended, or all background work was stopped, before it ran: nothing is left to stop.
		delete(t.askers, next.Id)
		next, dropped = nil, true
		ready = len(t.meta.Queue) > 0 && (!t.meta.QueuePaused || t.meta.Queue[0].StopTask != "")
		if len(t.meta.Queue) == 0 {
			t.meta.QueuePaused = false
		}
	}
	if ready || dropped {
		t.save.meta(t.meta)
	}
	if next != nil {
		// The turn is its sender's; one queued before a restart, or a resume, has none.
		t.asker = t.askers[next.Id]
		delete(t.askers, next.Id)
	}
	t.mu.Unlock()
	if dropped && next == nil {
		t.queueChanged()
	}
	if next == nil {
		return
	}
	msg := &inabav1.UserMessage{Text: next.Text, Attachments: next.Attachments, Resume: next.Resume, From: next.From, StopTask: next.StopTask}
	if err := t.runTurn(context.Background(), msg); err != nil {
		t.mu.Lock()
		closing := t.closing
		if closing {
			// The host closed as the agent started: the message waits, at the head, for the next start.
			t.meta.Queue = append([]*inabav1.QueuedMessage{next}, t.meta.Queue...)
			t.save.meta(t.meta)
		}
		t.mu.Unlock()
		if closing {
			return
		}
		// The agent could not be started. Say so in the log and keep the rest for later.
		t.emit(&inabav1.Event{Payload: &inabav1.Event_UserMessage{UserMessage: msg}})
		t.emit(&inabav1.Event{Payload: &inabav1.Event_TurnStarted{TurnStarted: &inabav1.TurnStarted{}}})
		t.emit(&inabav1.Event{Payload: &inabav1.Event_TurnEnded{TurnEnded: &inabav1.TurnEnded{Error: rpc.ErrorMessage(err)}}})
		t.pauseQueue()
	}
}

// pauseQueue holds whatever is queued until someone gives a go-ahead.
func (t *thread) pauseQueue() {
	t.mu.Lock()
	t.meta.QueuePaused = len(t.meta.Queue) > 0
	t.save.meta(t.meta)
	t.mu.Unlock()
}

func (h *Host) Interrupt(ctx context.Context, req *inabav1.InterruptRequest) (*inabav1.InterruptResponse, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	sess, err := h.session(req.ThreadId)
	if err != nil {
		return nil, err
	}
	// The user stopped the work, so what was lined up behind it waits for them too, and so does a resume planned.
	t.pauseQueue()
	t.cancelResume()
	if req.Force || req.Background {
		// Ending the process ends the turn: its Prompt call fails, which closes the turn in the log. Nothing
		// short of it stops every background command, subagent and workflow, on every agent; the session
		// closing ends each in the log, and leaves no stop of one to ask.
		t.mu.Lock()
		t.meta.Queue = slices.DeleteFunc(t.meta.Queue, func(q *inabav1.QueuedMessage) bool { return q.StopTask != "" })
		t.meta.QueuePaused = len(t.meta.Queue) > 0
		t.save.meta(t.meta)
		t.stopAsked = nil
		t.mu.Unlock()
		t.queueChanged()
		t.closeSession()
		return &inabav1.InterruptResponse{}, nil
	}
	if t.snapshot().Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
		// No turn to stop; a cancel now could still end the agent's background workflows.
		return &inabav1.InterruptResponse{}, nil
	}
	if err := sess.Interrupt(ctx); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err.Error())
	}
	return &inabav1.InterruptResponse{}, nil
}

// applyOptions sets the thread's options to the wanted values, where they differ and
// the agent offers them. A value it no longer offers is skipped, not an error: what an
// agent offers changes between its versions and with the account it runs as.
func (t *thread) applyOptions(ctx context.Context, sess provider.Session, wanted map[string]string) {
	c, ok := sess.(provider.Configurable)
	if !ok {
		return
	}
	for _, now := range t.snapshot().Options {
		if value, ok := wanted[now.Id]; ok && now.Value != value && offers(now, value) {
			_ = c.SetOption(ctx, now.Id, value)
		}
	}
}

// learn returns what a thread of the provider calls when its agent's options change,
// so the host can offer them for the provider's next thread before it starts.
func (h *Host) learn(providerID string) func([]*inabav1.SessionOption) {
	return func(options []*inabav1.SessionOption) {
		h.mu.Lock()
		h.offered[providerID] = options
		h.mu.Unlock()
		h.save.offered(providerID, options)
	}
}

// offers reports whether a value is one the option can take.
func offers(o *inabav1.SessionOption, value string) bool {
	if o.Boolean {
		return value == "true" || value == "false"
	}
	return slices.ContainsFunc(o.Choices, func(c *inabav1.SessionOption_Choice) bool { return c.Value == value })
}

func (h *Host) SetOption(ctx context.Context, req *inabav1.SetOptionRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	sess, err := t.structured()
	if err != nil {
		return nil, err
	}
	meta := t.snapshot()
	i := slices.IndexFunc(meta.Options, func(o *inabav1.SessionOption) bool { return o.Id == req.OptionId })
	if i < 0 || !offers(meta.Options[i], req.Value) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the agent does not offer that choice")
	}
	if sess == nil {
		return t.keepOption(req.OptionId, req.Value)
	}
	c, ok := sess.(provider.Configurable)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, "this agent has no options to set")
	}
	if err := c.SetOption(ctx, req.OptionId, req.Value); err != nil {
		// The agent's own words say why it refused.
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the agent did not accept the change: "+err.Error())
	}
	return t.snapshot(), nil
}

// keepOption records a choice while no agent runs, as after a rewind or a restart;
// openSession sets it when the next turn starts the agent.
func (t *thread) keepOption(id, value string) (*inabav1.Thread, error) {
	// Under op, so no agent starts meanwhile, and the only options reported are these.
	t.op.Lock()
	defer t.op.Unlock()
	if sess, err := t.structured(); err != nil || sess != nil {
		return nil, connect.NewError(connect.CodeAborted, "the agent started meanwhile; try again")
	}
	options := t.snapshot().Options
	i := slices.IndexFunc(options, func(o *inabav1.SessionOption) bool { return o.Id == id })
	options[i].Value = value
	// These are the options as shown, with hidden models left out: not what the agent offers.
	t.mu.Lock()
	learned := t.learned
	t.learned = nil
	t.mu.Unlock()
	t.emit(&inabav1.Event{Payload: &inabav1.Event_OptionsChanged{OptionsChanged: &inabav1.OptionsChanged{Options: options}}})
	t.mu.Lock()
	t.learned = learned
	t.mu.Unlock()
	return t.snapshot(), nil
}

func (h *Host) CancelQueued(_ context.Context, req *inabav1.CancelQueuedRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	before := len(t.meta.Queue)
	t.meta.Queue = slices.DeleteFunc(t.meta.Queue, func(q *inabav1.QueuedMessage) bool { return q.Id == req.QueuedId })
	delete(t.askers, req.QueuedId)
	t.forgetStop(req.QueuedId)
	found := len(t.meta.Queue) < before
	if len(t.meta.Queue) == 0 {
		t.meta.QueuePaused = false
	}
	t.save.meta(t.meta)
	t.mu.Unlock()
	if found {
		t.queueChanged()
	}
	if !found {
		// It ran, or was cancelled, in the meantime.
		return nil, connect.NewError(connect.CodeNotFound, "that message is no longer queued")
	}
	return t.snapshot(), nil
}

// queuedAt finds a waiting message, or says it is no longer waiting. The caller holds t.mu.
func (t *thread) queuedAt(id string) (int, error) {
	i := slices.IndexFunc(t.meta.Queue, func(q *inabav1.QueuedMessage) bool { return q.Id == id })
	if i < 0 {
		// It ran, or was cancelled, in the meantime.
		return 0, connect.NewError(connect.CodeNotFound, "that message is no longer queued")
	}
	return i, nil
}

func (h *Host) EditQueued(ctx context.Context, req *inabav1.EditQueuedRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	i, err := t.queuedAt(req.QueuedId)
	if err != nil {
		t.mu.Unlock()
		return nil, err
	}
	q := t.meta.Queue[i]
	before, cwd, id := q.Attachments, t.meta.Cwd, t.meta.Id
	attachments, err := editedAttachments(cwd, q, req)
	t.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if e := req.Attachments; e != nil {
		// Outside t.mu: a slow disk or a stuck git must not hold up the thread's events.
		if err := saveUploads(ctx, cwd, id, e.Add); err != nil {
			return nil, err
		}
	}
	t.mu.Lock()
	changed := false
	defer func() {
		t.mu.Unlock()
		if changed {
			t.queueChanged()
		}
	}()
	// It may have run, or been edited, while the files were written; those stay behind as a failed send's do.
	if i, err := t.queuedAt(req.QueuedId); err != nil {
		return nil, err
	} else if t.meta.Queue[i] != q || !slices.Equal(q.Attachments, before) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the message was changed meanwhile; edit it again")
	}
	q.Attachments = attachments
	q.Text = req.Text
	// Edited, it is the person's own message, and runs with their permissions, not the first sender's.
	q.Resume, q.From, q.StopTask = false, nil, ""
	t.forgetStop(q.Id)
	if t.askers == nil {
		t.askers = map[string]func(string) bool{}
	}
	t.askers[q.Id] = askedBy(ctx)
	t.save.meta(t.meta)
	changed = true
	return proto.Clone(t.meta).(*inabav1.Thread), nil
}

// editedAttachments checks an edit of a queued message and gives its attachments
// afterwards, the new ones not yet saved. The caller holds t.mu.
func editedAttachments(cwd string, q *inabav1.QueuedMessage, req *inabav1.EditQueuedRequest) ([]*inabav1.Attachment, error) {
	attachments := q.Attachments
	if e := req.Attachments; e != nil {
		if !slices.Equal(e.Seen, attachmentNames(q.Attachments)) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "the message's attachments changed since it was opened for editing; edit it again")
		}
		var kept []*inabav1.Attachment
		for j, k := range e.Keep {
			if int(k) >= len(q.Attachments) || (j > 0 && k <= e.Keep[j-1]) {
				return nil, connect.NewError(connect.CodeInvalidArgument, "keep names the message's attachments by index, each once and in order")
			}
			kept = append(kept, q.Attachments[k])
		}
		e.Add = named(cwd, e.Add)
		if err := checkAttachments(cwd, kept, e.Add); err != nil {
			return nil, err
		}
		attachments = append(kept, e.Add...)
	}
	if strings.TrimSpace(req.Text) == "" && len(attachments) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the message would be empty; cancel it instead")
	}
	return attachments, nil
}

func attachmentNames(as []*inabav1.Attachment) []string {
	names := make([]string, len(as))
	for i, a := range as {
		names[i] = a.Name
	}
	return names
}

func (h *Host) MoveQueued(_ context.Context, req *inabav1.MoveQueuedRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	i, err := t.queuedAt(req.QueuedId)
	if err != nil {
		t.mu.Unlock()
		return nil, err
	}
	q := t.meta.Queue[i]
	rest := slices.Delete(t.meta.Queue, i, i+1)
	to := min(int(req.ToIndex), len(rest))
	t.meta.Queue = slices.Insert(rest, to, q)
	t.save.meta(t.meta)
	moved := proto.Clone(t.meta).(*inabav1.Thread)
	t.mu.Unlock()
	t.queueChanged()
	return moved, nil
}

func (h *Host) SendQueuedNow(ctx context.Context, req *inabav1.SendQueuedNowRequest) (*inabav1.Thread, error) {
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
	if t.deleted {
		return nil, connect.NewError(connect.CodeNotFound, "no thread "+req.ThreadId)
	}
	t.mu.Lock()
	i, err := t.queuedAt(req.QueuedId)
	if err != nil {
		t.mu.Unlock()
		return nil, err
	}
	q := t.meta.Queue[i]
	t.meta.Queue = slices.Insert(slices.Delete(t.meta.Queue, i, i+1), 0, q)
	// Asking for it to run is a go-ahead, as sending a message is.
	t.meta.QueuePaused = false
	busy := t.meta.Status != inabav1.ThreadStatus_THREAD_STATUS_IDLE
	t.save.meta(t.meta)
	t.mu.Unlock()
	t.queueChanged()
	switch {
	case !busy:
		t.runNext()
	case sess != nil:
		// The turn's end runs the head of the queue, which is now this message.
		_ = sess.Interrupt(ctx)
	}
	return t.snapshot(), nil
}

func (h *Host) ResumeQueue(_ context.Context, req *inabav1.ResumeQueueRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	t.op.Lock()
	defer t.op.Unlock()
	if _, err := t.structured(); err != nil {
		return nil, err
	}
	if t.deleted {
		return nil, connect.NewError(connect.CodeNotFound, "no thread "+req.ThreadId)
	}
	t.mu.Lock()
	t.meta.QueuePaused = false
	t.save.meta(t.meta)
	t.mu.Unlock()
	t.queueChanged()
	t.runNext()
	return t.snapshot(), nil
}

func (h *Host) Respond(ctx context.Context, req *inabav1.RespondRequest) (*inabav1.RespondResponse, error) {
	// A question inaba itself asked, rather than the agent.
	if user, _ := rpc.Caller(ctx); h.answer(req.ThreadId, req.RequestId, req.OptionId, user) {
		return &inabav1.RespondResponse{}, nil
	}
	sess, err := h.session(req.ThreadId)
	if err != nil {
		return nil, err
	}
	respond := sess.Respond
	if f, ok := sess.(provider.FormAnswerer); ok && req.Content != nil {
		respond = func(ctx context.Context, id, option string) error { return f.AnswerForm(ctx, id, option, req.Content) }
	}
	if err := respond(ctx, req.RequestId, req.OptionId); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err.Error())
	}
	return &inabav1.RespondResponse{}, nil
}

func (h *Host) Raw(ctx context.Context, req *inabav1.RawRequest) (*inabav1.RawResponse, error) {
	sess, err := h.session(req.ThreadId)
	if err != nil {
		return nil, err
	}
	raw, ok := sess.(provider.RawCaller)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, "this provider has no raw calls")
	}
	params, err := protojson.Marshal(req.Params)
	if err != nil || req.Params == nil {
		params = json.RawMessage("null")
	}
	res, err := raw.Raw(ctx, req.Method, params)
	if err != nil {
		// The provider's own error text is the point of a raw call.
		return nil, connect.NewError(connect.CodeUnknown, err.Error())
	}
	return &inabav1.RawResponse{Result: provider.JSONValue(res)}, nil
}

// thread returns the live structured thread of a thread.
func (h *Host) session(threadID string) (provider.Session, error) {
	t, err := h.thread(threadID)
	if err != nil {
		return nil, err
	}
	sess, err := t.structured()
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "the thread has no running process; start a turn")
	}
	return sess, nil
}

func (h *Host) SetMode(ctx context.Context, req *inabav1.SetModeRequest) (*inabav1.Thread, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	t.op.Lock()
	defer t.op.Unlock()
	meta := t.snapshot()
	if meta.Status != inabav1.ThreadStatus_THREAD_STATUS_IDLE {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "a turn is running; wait for it or interrupt it first")
	}
	switch req.Mode {
	case inabav1.ThreadMode_THREAD_MODE_TERMINAL:
		t.mu.Lock()
		alive := t.term != nil && !t.term.Exited()
		t.mu.Unlock()
		if meta.Mode == req.Mode && alive {
			return meta, nil
		}
		// Check before stopping anything, so a provider without a CLI keeps its session.
		if _, err := t.terminalArgv(); err != nil {
			return nil, err
		}
		t.closeSession()
		t.closeTerminal()
		if err := t.startTerminal(); err != nil {
			return nil, err
		}
	case inabav1.ThreadMode_THREAD_MODE_STRUCTURED:
		if meta.Mode == req.Mode {
			return meta, nil
		}
		if _, terminalOnly := t.prov.(provider.TerminalOnly); terminalOnly {
			return nil, connect.NewError(connect.CodeFailedPrecondition, meta.Provider+" threads run only in the terminal")
		}
		t.closeTerminal()
		if meta.Mode == inabav1.ThreadMode_THREAD_MODE_TERMINAL {
			h.followTerminal(ctx, t)
		}
		if err := t.openSession(ctx); err != nil {
			// Left as a host restart leaves it, so the view shows a terminal that ended rather than none.
			t.mu.Lock()
			t.catchUp = false
			if t.meta.Mode == inabav1.ThreadMode_THREAD_MODE_TERMINAL {
				t.term = ptyterm.Exited()
			}
			t.mu.Unlock()
			return nil, err
		}
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "mode must be structured or terminal")
	}
	// A terminal started again is news too, for the others watching the one that ended.
	if meta.Mode != req.Mode || req.Mode == inabav1.ThreadMode_THREAD_MODE_TERMINAL {
		t.emit(&inabav1.Event{Payload: &inabav1.Event_ModeChanged{ModeChanged: &inabav1.ModeChanged{Mode: req.Mode}}})
	}
	return t.snapshot(), nil
}

func (h *Host) ListEvents(_ context.Context, req *inabav1.ListEventsRequest) (*inabav1.ListEventsResponse, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	if req.Messages {
		return &inabav1.ListEventsResponse{Events: t.messages()}, nil
	}
	limit := int(req.Limit)
	if limit == 0 {
		limit = 1000
	}
	if req.BeforeSeq > 0 {
		from := t.turnStart(req.BeforeSeq, limit)
		evs, _ := t.after(from, 0)
		// Cut by number, not by count: seqs can have gaps.
		n, _ := slices.BinarySearchFunc(evs, req.BeforeSeq, func(e *inabav1.Event, seq uint64) int { return cmp.Compare(e.Seq, seq) })
		evs = evs[:n]
		res := &inabav1.ListEventsResponse{Events: make([]*inabav1.Event, len(evs))}
		for i, e := range evs {
			res.Events[i] = light(e)
		}
		return res, nil
	}
	evs, _ := t.after(req.AfterSeq, limit)
	return &inabav1.ListEventsResponse{Events: evs}, nil
}

func (h *Host) Subscribe(ctx context.Context, req *inabav1.SubscribeRequest, stream inabav1connect.ThreadServiceSubscribeServerStream) error {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return err
	}
	seq := req.AfterSeq
	if seq == 0 && req.Tail > 0 {
		seq = t.turnStart(0, int(req.Tail))
	}
	for {
		evs, changed := t.after(seq, 0)
		for _, e := range evs {
			if err := stream.Send(light(e)); err != nil {
				return err
			}
			seq = e.Seq
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil
		}
	}
}

// logBatch is the least time between two of SubscribeLog's folds: a streaming answer then goes out a
// few times a second rather than once a word, each time whole.
const logBatch = 250 * time.Millisecond

func (h *Host) SubscribeLog(ctx context.Context, req *inabav1.SubscribeLogRequest, stream inabav1connect.ThreadServiceSubscribeLogServerStream) error {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return err
	}
	var seq uint64
	if req.Tail > 0 {
		seq = t.logStart(req.BeforeSeq, int(req.Tail))
	}
	log := threadlog.New()
	var sent *inabav1.ThreadLogDelta
	var thread *inabav1.Thread
	for {
		evs, changed := t.after(seq, 0)
		batch := make([]*inabav1.Event, len(evs))
		for i, e := range evs {
			batch[i] = light(e)
		}
		if len(evs) > 0 {
			seq = evs[len(evs)-1].Seq
		}
		res := &inabav1.SubscribeLogResponse{Log: log.Apply(batch)}
		// The seqs and time move with every event, which the log already says, and activity with every
		// tool call, which the log shows as it is; they alone do not send the whole thread again.
		now := t.snapshot()
		masked := proto.Clone(now).(*inabav1.Thread)
		masked.LastSeq, masked.ActivitySeq, masked.UpdatedAt, masked.Activity = 0, 0, nil, ""
		if thread == nil || !proto.Equal(masked, thread) {
			res.Thread, thread = now, masked
		}
		if res.Thread != nil || threadlog.Changed(res.Log, sent) {
			if err := stream.Send(res); err != nil {
				return err
			}
			sent = res.Log
		}
		last := time.Now()
		select {
		case <-changed:
		case <-ctx.Done():
			return nil
		}
		// Throttled on the leading edge: a wake after a quiet spell folds at once, so a sent message
		// shows as soon as the host has it; only a wake within logBatch of the last fold waits.
		if d := logBatch - time.Since(last); d > 0 {
			select {
			case <-time.After(d):
			case <-ctx.Done():
				return nil
			}
		}
	}
}

// light is an event as Subscribe sends it: without a provider's raw record, which no viewer
// reads, or an image's bytes, sent or a tool's, which a viewer fetches once with GetAttachment. On
// a thread with pasted screenshots these are most of what opening it would carry. The log keeps them.
func light(e *inabav1.Event) *inabav1.Event {
	switch p := e.Payload.(type) {
	case *inabav1.Event_ToolCall:
		if p.ToolCall.Raw == nil && !hasData(p.ToolCall.Images) {
			return e
		}
		c := proto.Clone(e).(*inabav1.Event)
		c.GetToolCall().Raw = nil
		weigh(c.GetToolCall().Images)
		return c
	case *inabav1.Event_PermissionRequest:
		if p.PermissionRequest.Raw == nil {
			return e
		}
		c := proto.Clone(e).(*inabav1.Event)
		c.GetPermissionRequest().Raw = nil
		return c
	case *inabav1.Event_UserMessage:
		if !hasData(p.UserMessage.Attachments) {
			return e
		}
		c := proto.Clone(e).(*inabav1.Event)
		weigh(c.GetUserMessage().Attachments)
		return c
	}
	return e
}

func hasData(as []*inabav1.Attachment) bool {
	return slices.ContainsFunc(as, func(a *inabav1.Attachment) bool { return len(a.Data) > 0 })
}

// weigh leaves the files' bytes out, with their size in their place.
func weigh(as []*inabav1.Attachment) {
	for _, a := range as {
		if len(a.Data) > 0 {
			size := uint64(len(a.Data))
			a.Size, a.Data = &size, nil
		}
	}
}

func (h *Host) GetAttachment(_ context.Context, req *inabav1.GetAttachmentRequest) (*inabav1.Attachment, error) {
	t, err := h.thread(req.ThreadId)
	if err != nil {
		return nil, err
	}
	if req.Seq > 0 {
		if evs, _ := t.after(req.Seq-1, 1); len(evs) == 1 && evs[0].Seq == req.Seq {
			as := evs[0].GetUserMessage().GetAttachments()
			if as == nil {
				as = evs[0].GetToolCall().GetImages()
			}
			if int(req.Index) < len(as) {
				return as[req.Index], nil
			}
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, "no such attachment")
}

// Trusted marks a context as a call from this machine's own administrator: the local
// control socket, or code in this process. Such calls skip the permission checks.
func Trusted(ctx context.Context) context.Context { return rpc.Trusted(ctx) }

func may(ctx context.Context, permission string) error { return rpc.May(ctx, permission) }

// unfinished is why a turn the agent ended without finishing its work failed, as one that ended in an error
// did: it is shown and told as failed, Live Activities and notifications included. "" for a turn that finished.
func unfinished(stop string) string {
	switch stop {
	case "max_tokens":
		return "the agent reached its output limit before finishing this turn"
	case "max_turn_requests":
		return "the agent reached its limit of steps for one turn before finishing it"
	case "refusal":
		return "the agent refused to go on with this turn"
	}
	return ""
}
