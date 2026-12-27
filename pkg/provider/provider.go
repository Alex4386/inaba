// Package provider is the boundary between inaba and a coding agent.
//
// A Provider speaks one agent protocol. Everything agent-specific stays behind it;
// the host only sees Sessions and the events they emit. Abilities not every agent has
// are separate interfaces (RawCaller, TerminalResumer) found by type assertion.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

type Config struct {
	Cwd string
	// Resume this native session instead of starting a new one, where the agent can.
	NativeSessionID string
	// MCP servers to give the agent for this session, on top of its own.
	MCPServers []MCPServer
	// Environment for the agent's process, as NAME=value, on top of the host's own.
	Env []string
	// Instructions to give the agent for this session, on top of its own; empty for none.
	Instructions string
	// The language the agent talks to people in, as a BCP 47 tag; empty leaves it to the agent.
	Language string
	// Bring the resumed session's conversation in as events: a thread taking up a session started
	// elsewhere has none of it yet. Otherwise a resume adds nothing the thread does not have.
	Replay bool
	// CatchUp brings in only what the session holds past the turns the thread already has, Held: what was
	// said in the agent's own CLI. A session the agent no longer has gives way to a new one, as without it.
	CatchUp bool
	// Held are the turns of the session the thread has, oldest first, for Replay and CatchUp to bring in
	// only what follows them.
	Held []HeldTurn
	// Rewind is told, before the rest comes in, that the session no longer has the held turns from the
	// one at index held on: it was taken back somewhere else.
	Rewind func(held int)
	// Start by forking ForkSessionID at ForkCursorID, as the agent gave it (empty: the session's end), where
	// the agent can: the new session holds the conversation as it stood there. Where it cannot, the session
	// starts as it would otherwise; Forker says which.
	ForkSessionID, ForkCursorID string
}

// HeldTurn is one of the person's messages a thread has of its session: the text, and the agent's ids for
// it, its answers and their tool calls, as far as the thread knows them.
type HeldTurn struct {
	Text string
	IDs  []string
}

// NativeSession is a session an agent keeps itself, as one started outside inaba.
type NativeSession struct {
	ID        string
	Title     string
	Cwd       string
	UpdatedAt time.Time
}

// TerminalEnv is a provider whose CLI runs with environment of its own, as its agent does.
type TerminalEnv interface {
	TerminalEnv() []string
}

// SessionLister is a provider whose agent lists the sessions it keeps, for a thread to take one up.
type SessionLister interface {
	// Sessions are the agent's sessions in cwd, newest first; ErrNoSessionList when it keeps no list.
	Sessions(ctx context.Context, cwd string) ([]NativeSession, error)
}

// ErrNoSessionList is a provider's agent that does not list its sessions.
var ErrNoSessionList = errors.New("this agent does not list its sessions")

// MCPServer is an MCP server an agent can use: a command it starts, or an address
// it reaches over HTTP.
type MCPServer struct {
	Name string
	// For a server the agent starts: the command, its arguments and environment.
	Command string
	Args    []string
	Env     map[string]string
	// For a server reached over Streamable HTTP; Command is then empty.
	URL     string
	Headers map[string]string
}

// Emit publishes an event. Only the payload needs to be set.
// It must be safe to call from any goroutine.
type Emit func(*inabav1.Event)

type Provider interface {
	ID() string
	// Open starts the agent process and a session in it. ctx bounds startup only;
	// the session lives until Close.
	Open(ctx context.Context, cfg Config, emit Emit) (Session, error)
}

// OptionDiscoverer is a provider that can learn its initial session options
// without opening a thread or sending a prompt.
type OptionDiscoverer interface {
	DiscoverOptions(context.Context) ([]*inabav1.SessionOption, error)
}

// Checker is a provider that can tell, without a session, whether its agent runs.
type Checker interface {
	Check(ctx context.Context) (Check, error)
}

// Check is what an agent says of itself when it starts.
type Check struct {
	Name    string
	Version string
}

// Prompt is one message from the user.
type Prompt struct {
	Text   string
	Images []Image
	// Files in the session's folder the message points the agent at, as absolute paths.
	Files []string
}

type Image struct {
	MimeType string
	Data     []byte
}

// StopCancelled is the stop reason of a turn someone stopped on purpose, as ACP names it.
const StopCancelled = "cancelled"

// Session is an agent's session. Besides the turns Prompt runs, it may emit TurnStarted and TurnEnded itself, for
// a turn its agent started on its own, with no message of anyone's, such as to report background work that ended.
type Session interface {
	NativeSessionID() string
	// Prompt runs one turn and returns when it ends, with the agent's stop reason.
	// A returned error that is not a *TurnError means the session is no longer usable.
	Prompt(ctx context.Context, p Prompt) (stopReason string, err error)
	// Interrupt asks the running turn to stop; Prompt then returns.
	Interrupt(ctx context.Context) error
	// Respond answers a PermissionRequest, or a FormRequest without content. An empty optionID cancels it.
	Respond(ctx context.Context, requestID, optionID string) error
	Close() error
}

// TurnError is a turn the agent rejected or failed while the session stays usable.
type TurnError struct{ Err error }

func (e *TurnError) Error() string { return e.Err.Error() }
func (e *TurnError) Unwrap() error { return e.Err }

// TurnUsageReporter is a Session that can say what its last turn used. Implemented by
// Sessions whose agent reports it.
type TurnUsageReporter interface {
	// LastTurnUsage is the usage of the turn the last Prompt call ran, read after it
	// returns; nil when the agent did not say.
	LastTurnUsage() *inabav1.TurnUsage
}

// FormAnswerer is a Session that asks the person with forms (FormRequest events); AnswerForm
// answers one with what it was filled in with. Respond answers it without content.
type FormAnswerer interface {
	AnswerForm(ctx context.Context, requestID, optionID string, content *structpb.Struct) error
}

// BackgroundStopper is a Session whose agent can stop one of the tasks it runs in the background, a
// command, a subagent or a workflow, by the tool call that started it. Implemented by Sessions that know
// the agent's own id for each.
type BackgroundStopper interface {
	// StopTaskPrompt is what to tell the agent, as a message of its own, to stop the task the call started,
	// which what describes; "" for a call it knows no task of.
	StopTaskPrompt(callID, what string) string
}

// TaskStopper is a Session whose agent stops one of its background tasks itself when asked, at once and
// with no turn: a command, a subagent or a workflow, by the tool call it shows as. A stopped turn leaves
// its background work running.
type TaskStopper interface {
	StopTask(ctx context.Context, callID string) error
}

// AgentReader is a Session, or what AgentRecords gives for a session no longer open: the agents its agent ran in
// the background, grouped by the tool call each group shows as, read on request.
type AgentReader interface {
	// AgentGroups is every group the session started, as each stands now; agents without their steps.
	AgentGroups(ctx context.Context) ([]*inabav1.AgentGroup, error)
	// AgentSteps is one agent's own conversation, by its group's tool call and its id as AgentGroups gives them.
	AgentSteps(ctx context.Context, callID, agentID string) ([]*inabav1.WorkflowStep, error)
}

// AgentRecords is a Provider that reads a session's background agents from its agent's own records with no
// session open: for a thread whose session has closed, or after the host restarts. cfg is as Open takes it;
// only Cwd, NativeSessionID and Env are read. The reader may keep what it read, to read only what is new.
type AgentRecords interface {
	AgentRecords(cfg Config) AgentReader
}

// Forker is a Session that says whether it was opened as a fork of Config.ForkSessionID. A Session that is
// not a Forker never forked.
type Forker interface {
	Forked() bool
}

// RawCaller sends a request of the agent's own protocol, for features inaba has no
// method for. Implemented by Sessions.
type RawCaller interface {
	Raw(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error)
}

// Configurable is a Session whose agent offers options of its own, such as the model
// or a permission mode. The session reports them, and every later change to them,
// as OptionsChanged events.
type Configurable interface {
	// SetOption changes one option to a value the agent offered for it.
	SetOption(ctx context.Context, id, value string) error
}

// TerminalResumer names the agent's own CLI, for terminal mode. Implemented by Providers.
type TerminalResumer interface {
	// TerminalCommand returns the argv that continues nativeSessionID interactively,
	// or starts a fresh CLI when it is empty.
	TerminalCommand(nativeSessionID string) []string
}

// TerminalOnly marks a Provider whose sessions are just a process in a terminal, such
// as a shell for long-running commands. Its threads never leave terminal mode and
// Open is never called.
type TerminalOnly interface {
	TerminalResumer
	TerminalOnly()
}

// JSONValue converts raw JSON into the Value that events carry; invalid JSON becomes null.
func JSONValue(raw json.RawMessage) *structpb.Value {
	v := &structpb.Value{}
	if len(raw) == 0 || protojson.Unmarshal(raw, v) != nil {
		return structpb.NewNullValue()
	}
	return v
}
