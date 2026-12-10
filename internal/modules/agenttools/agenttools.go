// Package agenttools is the agent tools module: an MCP server that lets a thread's
// agent work with inaba itself, handing work to new threads and reading their answers,
// and tell its people something through their notifications.
package agenttools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/fx"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/threadmcp"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

// Module is the agent tools module, for a host to run.
var Module = module.Module{
	Name:        "agent-tools",
	Title:       "Tools for agents",
	Description: "Lets each thread's agent hand work to new threads, follow them and read their answers, and send its people a notification, through an MCP server of inaba's. Where its settings allow, agents also reach threads in other projects and on other hosts, asking first.",
	Default:     true,
	Option: fx.Options(
		fx.Provide(newService),
		fx.Invoke(func(s *service, server module.Server) { s.link, s.hostID = linkTo(server), server.HostID }),
		module.Provide((*service).contribution),
		fx.Invoke(func(lc fx.Lifecycle, s *service) { lc.Append(fx.StartStopHook(s.start, s.stop)) }),
	),
}

const (
	// Labels a thread started through these tools carries.
	parentLabel = "parent"
	depthLabel  = "depth"
	// How deep threads may hand work on: a thread started by a thread started by one.
	maxDepth = 3
	// How many of its threads a thread may have busy at once.
	maxBusyChildren = 5
	// How long wait_for_thread waits by default, and at most. MCP clients give up on
	// a call after a while; an agent calls again for longer.
	defaultWait, maxWait = 120 * time.Second, 600 * time.Second
)

type service struct {
	threads module.Threads
	tools   *threadmcp.Server
	// link is inaba-server's AgentLinkService, for reaching past the thread's own; nil without a server.
	link inabav1connect.AgentLinkServiceClient
	// hostID is this host's id at the server.
	hostID string
}

func newService(threads module.Threads) *service {
	return &service{threads: threads}
}

func (s *service) start() error {
	tools, err := threadmcp.Serve(s.serverFor)
	if err != nil {
		return fmt.Errorf("could not open the agent tools' address: %w", err)
	}
	s.tools = tools
	return nil
}

func (s *service) stop() {
	if s.tools != nil {
		_ = s.tools.Close()
	}
}

func (s *service) contribution() module.Contribution {
	return module.Contribution{MCPServers: func(thread *inabav1.Thread, _ *inabav1.Project) []provider.MCPServer {
		return []provider.MCPServer{{Name: "inaba", URL: s.endpoint(thread.Id)}}
	}}
}

// endpoint is where the thread's agent reaches its tools.
func (s *service) endpoint(threadID string) string { return s.tools.URL(threadID) }

// serverFor is the MCP server for one call, acting for the thread in its path.
func (s *service) serverFor(r *http.Request) *mcp.Server {
	t := &tools{threads: s.threads, me: r.PathValue("thread"), link: s.link, hostID: s.hostID}
	server := mcp.NewServer(&mcp.Implementation{Name: "inaba", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "list_threads", Description: "List the inaba threads in your project, with what each is doing. Yours is marked. " +
		"With places, also the hosts and projects you may reach beyond it; with host or project, the threads there you may reach."}, t.list)
	mcp.AddTool(server, &mcp.Tool{Name: "start_thread", Description: "Start a new inaba thread and give it a task. It works on its own, in parallel with you; follow it with wait_for_thread. It runs in your project, in your folder unless given a worktree of its own. " +
		"Given a host or another project, it starts there, if you may reach it, once your people allow it; with conversation, it takes your work over with this conversation's record."}, t.start)
	mcp.AddTool(server, &mcp.Tool{Name: "send_message", Description: "Send a message to a thread you started. If it is busy, the message waits its turn. " +
		"Any other thread you may reach (in your project, another one, or on another host) gets it once your people allow it; with conversation, this conversation's record goes along, to hand the work over."}, t.send)
	mcp.AddTool(server, &mcp.Tool{Name: "wait_for_thread", Description: "Wait until a thread finishes its turn or asks a question, then get its answer. If it is still working when the wait ends, call again. Give host for a thread on another host."}, t.wait)
	mcp.AddTool(server, &mcp.Tool{Name: "read_thread", Description: "Read a thread's latest turns: what it was asked and what it answered. Give host for a thread on another host."}, t.read)
	mcp.AddTool(server, &mcp.Tool{Name: "stop_thread", Description: "Stop the turn a thread you started is running."}, t.stop)
	mcp.AddTool(server, &mcp.Tool{Name: "notify_user", Description: "Send your people a notification on their phones and other devices, and their chat channels, while you keep working; tapping it opens this thread. Use it sparingly: for a progress report on long work, a result they are waiting for, or when something needs their attention but not an answer right now. To ask something you need answered before you go on, ask in the conversation instead. They are told anyway when your turn ends, so do not notify only to say you are done."}, t.notify)
	return server
}

// tools are the tools for one call, acting for the thread me.
type tools struct {
	threads module.Threads
	me      string
	link    inabav1connect.AgentLinkServiceClient
	hostID  string
}

func trusted() context.Context { return rpc.Trusted(context.Background()) }

// get finds a thread the caller may see: one in its own project, or its own children.
func (t *tools) get(id string) (*inabav1.Thread, *inabav1.Thread, error) {
	me, err := t.threads.GetThread(trusted(), &inabav1.GetThreadRequest{ThreadId: t.me})
	if err != nil {
		return nil, nil, errors.New("this thread is no longer known to inaba")
	}
	if id == "" {
		return me, me, nil
	}
	th, err := t.threads.GetThread(trusted(), &inabav1.GetThreadRequest{ThreadId: id})
	if err != nil || !visible(me, th) {
		return nil, nil, fmt.Errorf("no thread %s that you can see", id)
	}
	return me, th, nil
}

// visible is whether a thread may see another: itself, one in its own project, or its own children.
// Threads outside any project share no project, so "" matches nothing.
func visible(me, th *inabav1.Thread) bool {
	return th.Id == me.Id || (me.ProjectId != "" && th.ProjectId == me.ProjectId) || th.Labels[parentLabel] == me.Id
}

// mine finds a thread the caller started.
func (t *tools) mine(id string) (*inabav1.Thread, error) {
	_, th, err := t.get(id)
	if err != nil {
		return nil, err
	}
	if th.Labels[parentLabel] != t.me {
		return nil, fmt.Errorf("thread %s is not one you started; you can only read it", id)
	}
	return th, nil
}

type thread struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status" jsonschema:"idle, running or waiting (for an answer to a question)"`
	Provider string `json:"provider"`
	Yours    bool   `json:"yours,omitempty" jsonschema:"you started it"`
	You      bool   `json:"you,omitempty" jsonschema:"this is your own thread"`
	HostID   string `json:"host_id,omitempty" jsonschema:"the host it is on, when not yours"`
}

func (t *tools) describe(th *inabav1.Thread) thread {
	status := strings.ToLower(strings.TrimPrefix(th.Status.String(), "THREAD_STATUS_"))
	return thread{ID: th.Id, Title: th.Title, Status: status, Provider: th.Provider, Yours: th.Labels[parentLabel] == t.me, You: th.Id == t.me}
}

type listIn struct {
	Host    string `json:"host,omitempty" jsonschema:"a host's id: list the threads there you may reach"`
	Project string `json:"project,omitempty" jsonschema:"a project's id: list the threads in it you may reach"`
	Places  bool   `json:"places,omitempty" jsonschema:"also list the hosts and projects you may reach beyond your own"`
}
type listOut struct {
	Threads []thread `json:"threads"`
	Places  []place  `json:"places,omitempty"`
}

func (t *tools) list(ctx context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, listOut, error) {
	me, _, err := t.get("")
	if err != nil {
		return nil, listOut{}, err
	}
	all, err := t.threads.ListThreads(trusted(), &inabav1.ListThreadsRequest{})
	if err != nil {
		return nil, listOut{}, err
	}
	out := listOut{Threads: []thread{}}
	for _, th := range all.Threads {
		if visible(me, th) {
			out.Threads = append(out.Threads, t.describe(th))
		}
	}
	if in.Places || !t.here(in.Host) || in.Project != "" && in.Project != me.ProjectId {
		return t.listReach(ctx, me, in, out)
	}
	return nil, out, nil
}

type startIn struct {
	Message      string `json:"message" jsonschema:"the task: what the new thread should do, with everything it needs to know"`
	Title        string `json:"title,omitempty" jsonschema:"a short name for the thread"`
	Provider     string `json:"provider,omitempty" jsonschema:"the agent to run it; yours when left out"`
	Worktree     bool   `json:"worktree,omitempty" jsonschema:"give it a git worktree and branch of its own, so its changes stay apart from yours"`
	Host         string `json:"host,omitempty" jsonschema:"a host's id, to start it there; yours when left out"`
	Project      string `json:"project,omitempty" jsonschema:"a project's id, to start it there; yours when left out"`
	Conversation bool   `json:"conversation,omitempty" jsonschema:"hand your work over: this conversation's record goes along with the message"`
}
type startOut struct {
	ID     string `json:"id"`
	HostID string `json:"host_id,omitempty" jsonschema:"the host it is on, when not yours"`
}

func (t *tools) start(ctx context.Context, _ *mcp.CallToolRequest, in startIn) (*mcp.CallToolResult, startOut, error) {
	me, _, err := t.get("")
	if err != nil {
		return nil, startOut{}, err
	}
	if strings.TrimSpace(in.Message) == "" {
		return nil, startOut{}, errors.New("give the thread a message: its task")
	}
	if !t.here(in.Host) || in.Project != "" && in.Project != me.ProjectId {
		return t.startThere(ctx, me, in)
	}
	depth, _ := strconv.Atoi(me.Labels[depthLabel])
	if depth+1 > maxDepth {
		return nil, startOut{}, fmt.Errorf("threads hand work on at most %d deep; do this one yourself", maxDepth)
	}
	all, err := t.threads.ListThreads(trusted(), &inabav1.ListThreadsRequest{})
	if err != nil {
		return nil, startOut{}, err
	}
	busy := 0
	for _, th := range all.Threads {
		if th.Labels[parentLabel] == me.Id && th.Status != inabav1.ThreadStatus_THREAD_STATUS_IDLE {
			busy++
		}
	}
	if busy >= maxBusyChildren {
		return nil, startOut{}, fmt.Errorf("you have %d threads at work already; wait for some to finish", busy)
	}
	// A thread it starts talks the language it does.
	create := &inabav1.CreateThreadRequest{Provider: in.Provider, ProjectId: me.ProjectId, Title: in.Title, Language: me.Language}
	if create.Provider == "" {
		create.Provider = me.Provider
	}
	if me.ProjectId == "" {
		create.Cwd = me.Cwd
	}
	if in.Worktree {
		create.Worktree = &inabav1.Worktree{}
	}
	th, err := t.threads.CreateThread(trusted(), create)
	if err != nil {
		return nil, startOut{}, errors.New(message(err))
	}
	_ = t.threads.SetLabel(th.Id, parentLabel, me.Id)
	_ = t.threads.SetLabel(th.Id, depthLabel, strconv.Itoa(depth+1))
	turn := &inabav1.StartTurnRequest{ThreadId: th.Id, Text: in.Message}
	if in.Conversation {
		if turn.Text, turn.Attachments, err = t.handOver(in.Message); err != nil {
			return nil, startOut{}, err
		}
	}
	if _, err := t.threads.StartTurn(t.passOn(me, in.Conversation), turn); err != nil {
		return nil, startOut{}, errors.New(message(err))
	}
	if in.Conversation {
		t.noteSent(&inabav1.SentTo{ThreadId: th.Id, ThreadTitle: th.Title})
	}
	return nil, startOut{ID: th.Id}, nil
}

type sendIn struct {
	ID           string `json:"id" jsonschema:"the thread's id"`
	Message      string `json:"message"`
	Host         string `json:"host,omitempty" jsonschema:"the host the thread is on; yours when left out"`
	Conversation bool   `json:"conversation,omitempty" jsonschema:"hand your work over: this conversation's record goes along with the message"`
}
type sendOut struct {
	Queued bool   `json:"queued" jsonschema:"the thread was busy; the message runs after what it is doing"`
	HostID string `json:"host_id,omitempty" jsonschema:"the host it is on, when not yours"`
}

func (t *tools) send(ctx context.Context, _ *mcp.CallToolRequest, in sendIn) (*mcp.CallToolResult, sendOut, error) {
	if !t.here(in.Host) {
		return t.sendThere(ctx, in)
	}
	th, err := t.mine(in.ID)
	if err != nil {
		// Not one it started: another it may reach goes by its access list, through the server.
		if t.link != nil {
			return t.sendThere(ctx, in)
		}
		return nil, sendOut{}, err
	}
	turn := &inabav1.StartTurnRequest{ThreadId: th.Id, Text: in.Message}
	if in.Conversation {
		if turn.Text, turn.Attachments, err = t.handOver(in.Message); err != nil {
			return nil, sendOut{}, err
		}
	}
	me, _, err := t.get("")
	if err != nil {
		return nil, sendOut{}, err
	}
	res, err := t.threads.StartTurn(t.passOn(me, in.Conversation), turn)
	if err != nil {
		return nil, sendOut{}, errors.New(message(err))
	}
	if in.Conversation {
		t.noteSent(&inabav1.SentTo{ThreadId: th.Id, ThreadTitle: th.Title})
	}
	return nil, sendOut{Queued: res.QueuedId != ""}, nil
}

type waitIn struct {
	ID      string `json:"id" jsonschema:"the thread's id"`
	Seconds int    `json:"seconds,omitempty" jsonschema:"how long to wait at most; 120 when left out, 600 at most"`
	Host    string `json:"host,omitempty" jsonschema:"the host the thread is on; yours when left out"`
}
type waitOut struct {
	thread
	// What it answered in its last turn, once that turn is over.
	Answer string `json:"answer,omitempty"`
	// What it is asking, when it waits for an answer.
	Question string `json:"question,omitempty"`
	Error    string `json:"error,omitempty" jsonschema:"why its last turn failed"`
}

func (t *tools) wait(ctx context.Context, _ *mcp.CallToolRequest, in waitIn) (*mcp.CallToolResult, waitOut, error) {
	limit := defaultWait
	if in.Seconds > 0 {
		limit = min(time.Duration(in.Seconds)*time.Second, maxWait)
	}
	if !t.here(in.Host) {
		return t.waitThere(ctx, in, limit)
	}
	if _, _, err := t.get(in.ID); err != nil {
		if t.link != nil {
			return t.waitThere(ctx, in, limit)
		}
		return nil, waitOut{}, err
	}
	deadline := time.Now().Add(limit)
	for {
		th, err := t.threads.GetThread(trusted(), &inabav1.GetThreadRequest{ThreadId: in.ID})
		if err != nil {
			return nil, waitOut{}, errors.New(message(err))
		}
		if th.Status != inabav1.ThreadStatus_THREAD_STATUS_RUNNING || time.Now().After(deadline) {
			turns, _ := t.turns(in.ID, 1)
			return nil, t.waited(th, turns), nil
		}
		select {
		case <-ctx.Done():
			return nil, waitOut{}, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// waited is what wait_for_thread answers for a thread and its last turn.
func (t *tools) waited(th *inabav1.Thread, turns []turn) waitOut {
	out := waitOut{thread: t.describe(th)}
	if len(turns) > 0 {
		last := turns[len(turns)-1]
		out.Question, out.Error = last.Question, last.Error
		if th.Status == inabav1.ThreadStatus_THREAD_STATUS_IDLE {
			out.Answer = last.Answer
		}
	}
	return out
}

type turn struct {
	Asked    string `json:"asked"`
	Answer   string `json:"answer,omitempty"`
	Question string `json:"question,omitempty" jsonschema:"a question it asked that is still open"`
	Error    string `json:"error,omitempty"`
}

type readIn struct {
	ID    string `json:"id" jsonschema:"the thread's id"`
	Turns int    `json:"turns,omitempty" jsonschema:"how many of the latest turns; 1 when left out"`
	Host  string `json:"host,omitempty" jsonschema:"the host the thread is on; yours when left out"`
}
type readOut struct {
	Turns []turn `json:"turns"`
}

func (t *tools) read(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, readOut, error) {
	if !t.here(in.Host) {
		return t.readThere(ctx, in)
	}
	if _, _, err := t.get(in.ID); err != nil {
		if t.link != nil {
			return t.readThere(ctx, in)
		}
		return nil, readOut{}, err
	}
	turns, err := t.turns(in.ID, max(1, min(in.Turns, 20)))
	if err != nil {
		return nil, readOut{}, err
	}
	return nil, readOut{Turns: turns}, nil
}

// turns is the thread's latest n turns: what it was asked, said and asked back.
// shortcut: turns taken back by a rewind still show; filter on Rewound events if agents trip on them.
func (t *tools) turns(id string, n int) ([]turn, error) {
	evs, err := t.threads.ListEvents(trusted(), &inabav1.ListEventsRequest{ThreadId: id})
	if err != nil {
		return nil, errors.New(message(err))
	}
	return turnsOf(evs.Events, n), nil
}

// turnsOf folds a thread's events into its latest n turns.
func turnsOf(events []*inabav1.Event, n int) []turn {
	var out []turn
	open := map[string]bool{}
	for _, e := range events {
		switch p := e.Payload.(type) {
		case *inabav1.Event_UserMessage:
			out = append(out, turn{Asked: p.UserMessage.Text})
		case *inabav1.Event_TextDelta:
			if len(out) > 0 && p.TextDelta.Kind != inabav1.TextDelta_KIND_THOUGHT {
				out[len(out)-1].Answer += p.TextDelta.Text
			}
		case *inabav1.Event_PermissionRequest:
			open[p.PermissionRequest.RequestId] = true
			if len(out) > 0 {
				out[len(out)-1].Question = p.PermissionRequest.Title
			}
		case *inabav1.Event_FormRequest:
			open[p.FormRequest.RequestId] = true
			if len(out) > 0 {
				out[len(out)-1].Question = p.FormRequest.Message
			}
		case *inabav1.Event_PermissionResolved:
			delete(open, p.PermissionResolved.RequestId)
			if len(out) > 0 && len(open) == 0 {
				out[len(out)-1].Question = ""
			}
		case *inabav1.Event_TurnEnded:
			if len(out) > 0 {
				out[len(out)-1].Error = p.TurnEnded.Error
			}
		}
	}
	return out[max(0, len(out)-n):]
}

type stopIn struct {
	ID string `json:"id" jsonschema:"the thread's id"`
}
type stopOut struct{}

func (t *tools) stop(_ context.Context, _ *mcp.CallToolRequest, in stopIn) (*mcp.CallToolResult, stopOut, error) {
	th, err := t.mine(in.ID)
	if err != nil {
		return nil, stopOut{}, err
	}
	if _, err := t.threads.Interrupt(trusted(), &inabav1.InterruptRequest{ThreadId: th.Id}); err != nil {
		return nil, stopOut{}, errors.New(message(err))
	}
	return nil, stopOut{}, nil
}

// How long a notification may be, in characters: it has to read at a glance on a lock screen.
const maxNotifyTitle, maxNotifyMessage = 60, 300

type notifyIn struct {
	Message string `json:"message" jsonschema:"what to tell them, in a sentence or two; 300 characters at most"`
	Title   string `json:"title,omitempty" jsonschema:"a few words to head it, 60 characters at most; your thread's title when left out"`
}
type notifyOut struct{}

func (t *tools) notify(_ context.Context, _ *mcp.CallToolRequest, in notifyIn) (*mcp.CallToolResult, notifyOut, error) {
	if _, _, err := t.get(""); err != nil {
		return nil, notifyOut{}, err
	}
	title, msg := strings.TrimSpace(in.Title), strings.TrimSpace(in.Message)
	switch {
	case msg == "":
		return nil, notifyOut{}, errors.New("say something in message")
	case utf8.RuneCountInString(msg) > maxNotifyMessage:
		return nil, notifyOut{}, fmt.Errorf("the message is too long; keep it under %d characters", maxNotifyMessage)
	case utf8.RuneCountInString(title) > maxNotifyTitle:
		return nil, notifyOut{}, fmt.Errorf("the title is too long; keep it under %d characters", maxNotifyTitle)
	}
	if err := t.threads.Notify(t.me, title, msg); err != nil {
		return nil, notifyOut{}, errors.New(message(err))
	}
	return nil, notifyOut{}, nil
}

// message is an error as a person reads it.
func message(err error) string {
	var rpcErr *connect.Error
	if errors.As(err, &rpcErr) {
		return rpcErr.Message()
	}
	return err.Error()
}
