// Package module is the boundary between an inaba host and its optional parts.
//
// A host always runs sessions. Everything else that can be turned off, such as
// automations, is a Module: an fx.Option that the host assembles, with whatever
// else is turned on, into an fx app of its own. Modules reach the host only through
// the interfaces here, and give the host what it serves through Contributions.
// Turning a module on or off rebuilds that app while the host keeps running.
package module

import (
	"context"
	"net/http"

	"connectrpc.com/connect/v2"
	"go.uber.org/fx"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/pkg/provider"
)

// Module is one optional part of a host.
type Module struct {
	// Name identifies it, in the API and in the host's settings. Lower case, no spaces.
	Name        string
	Title       string
	Description string
	// Whether it runs on a host that has never been told either way.
	Default bool
	// Option builds it. It may take any of the values below as dependencies, and
	// provides Contributions to the "contributions" group.
	Option fx.Option
}

// Contribution is what a module adds to the host's API.
type Contribution struct {
	// Services registers the module's Connect services. Their REST mappings come
	// from the services' own google.api.http options, as for the host's.
	Services func(*connect.Server)
	// Routes are plain HTTP handlers by ServeMux pattern, such as a webhook. They
	// are served outside the API, with no permission check of the host's.
	Routes map[string]http.Handler
	// MCPServers adds MCP servers to an agent session as it starts, for the thread and
	// its project (nil outside one). The host leaves them all out for a project that goes
	// without the module's tools. It must be quick: the session waits for it.
	MCPServers func(thread *inabav1.Thread, project *inabav1.Project) []provider.MCPServer
	// Env is environment, by name, for the thread's processes: its agent sessions, its agent's CLI in
	// terminal mode and the shells beside it, on top of the host's own; nil for nothing. It must be quick:
	// the session waits for it.
	Env func(thread *inabav1.Thread, project *inabav1.Project) map[string]string
	// Instructions is what an agent session of the thread is told on top of the agent's own
	// instructions, for the thread and its project (nil outside one); empty for nothing. It
	// must be quick: the session waits for it.
	Instructions func(thread *inabav1.Thread, project *inabav1.Project) string
	// OpenPage opens url in the thread's browser, which its people see and use in inaba, in its blank page if it has one, else a new page:
	// the browser module's, for other modules through Browser.
	OpenPage func(ctx context.Context, threadID, url string) error
	// Module is the name of the module it is from, set by the host.
	Module string
}

// Provide puts a Contribution constructor into the group the host collects.
func Provide(constructor any) fx.Option {
	return fx.Provide(fx.Annotate(constructor, fx.ResultTags(`group:"contributions"`)))
}

type agentFromKey struct{}

// WithAgentFrom is ctx for a Threads.StartTurn whose message passes on what another thread's agent sent: the
// message keeps from, as one inaba-server relays keeps its rpc.AgentFromHeader, so its hops are not lost.
func WithAgentFrom(ctx context.Context, from *inabav1.AgentFrom) context.Context {
	return context.WithValue(ctx, agentFromKey{}, from)
}

// AgentFromOf is what WithAgentFrom put in ctx, nil for none.
func AgentFromOf(ctx context.Context) *inabav1.AgentFrom {
	from, _ := ctx.Value(agentFromKey{}).(*inabav1.AgentFrom)
	return from
}

// Threads is what a module may do with the host's sessions. Calls are checked like
// the API's: pass a context from Trusted to act on the host's own authority.
type Threads interface {
	ListProviders(context.Context, *inabav1.ListProvidersRequest) (*inabav1.ListProvidersResponse, error)
	CreateThread(context.Context, *inabav1.CreateThreadRequest) (*inabav1.Thread, error)
	GetThread(context.Context, *inabav1.GetThreadRequest) (*inabav1.Thread, error)
	StartTurn(context.Context, *inabav1.StartTurnRequest) (*inabav1.StartTurnResponse, error)
	ListThreads(context.Context, *inabav1.ListThreadsRequest) (*inabav1.ListThreadsResponse, error)
	ListEvents(context.Context, *inabav1.ListEventsRequest) (*inabav1.ListEventsResponse, error)
	ListProjects(context.Context, *inabav1.ListProjectsRequest) (*inabav1.ListProjectsResponse, error)
	Interrupt(context.Context, *inabav1.InterruptRequest) (*inabav1.InterruptResponse, error)
	// SetLabel sets one of the thread's labels; an empty value removes it.
	SetLabel(threadID, key, value string) error
	// Notify puts what the thread's agent says to its people in the thread's log, and sends it
	// to their devices and channels as agent.notified; title may be empty.
	Notify(threadID, title, message string) error
	// MayDrive fails when someone other than the caller in ctx drives the thread, for a module about to act on
	// it for that person past the API's own check of the seat.
	MayDrive(ctx context.Context, threadID string) error
	// AskerMay is whether whoever sent the thread its latest message holds the permission, for a module
	// acting on what its agent asks only for someone who may. A message a module sent (an automation's,
	// another thread's agent's) has no one behind it and holds none; nor does a thread sent none since
	// the host started.
	AskerMay(threadID, permission string) bool
	// GetTranscript is the thread's conversation as a record to send to another thread, and what to tell the agent
	// it goes to (sentNote); NoteSent says in the thread where it went.
	GetTranscript(context.Context, *inabav1.GetTranscriptRequest) (*inabav1.GetTranscriptResponse, error)
	NoteSent(context.Context, *inabav1.NoteSentRequest) (*inabav1.Thread, error)
	// Ask puts a question of inaba's own to the thread's people as a permission request, which they answer as
	// they answer the agent's, and returns the option they picked and the account that picked it ("" for none,
	// as the control socket). It waits until ctx ends, and then withdraws the question, as cancelled, with
	// ctx's error. req's request_id is set here.
	Ask(ctx context.Context, threadID string, req *inabav1.PermissionRequest) (option, by string, err error)
	// SentFrom is where the message the thread's running turn is on came from, when another thread's agent sent
	// it through inaba; nil for a person's or a module's.
	SentFrom(threadID string) *inabav1.AgentFrom
	// ReloadTools starts the thread's agent again on its session once its running turn ends (at once
	// when idle), so it takes up the MCP servers the modules give it by then; the conversation goes on.
	ReloadTools(threadID string)
	// Env is the environment the modules give the thread's processes (Contribution.Env), as NAME=value, for a
	// module starting one of them.
	Env(threadID string) []string
}

// Browser opens pages in a thread's browser, for modules other than the browser module; it fails
// while that module is off.
type Browser interface {
	OpenPage(ctx context.Context, threadID, url string) error
}

// Server is the inaba-server the host is signed in to, as it was given, and the host's id there; empty
// for a host that does not know them (a static token, --listen only). Client calls it as the host, with the
// host's own token (for AgentLinkService); nil where the host has none.
type Server struct {
	URL, HostID string
	Client      *http.Client
}

// AutomationLabel marks a thread an automation started, with the automation's id; the
// host reads it to tell automation threads apart in alerts.
const AutomationLabel = "automation"

// ThreadEvent is an event of a thread, with the thread as it was right after it.
type ThreadEvent struct {
	Thread *inabav1.Thread
	Event  *inabav1.Event
	// Copied from another thread, as when a thread is forked: history, not news.
	Copied bool
}

// Events lets a module follow what happens in sessions.
type Events interface {
	// Follow calls handle, on a goroutine of its own and in order, with each event
	// that want accepts. want runs while the thread is locked: keep it to a look at
	// the event. Events past a backlog the handler cannot keep up with are dropped
	// and logged. The returned func ends the subscription.
	Follow(want func(*inabav1.Event) bool, handle func(ThreadEvent)) (stop func())
	// OnDelete calls deleted, on a goroutine of its own, with the id of each thread
	// deleted from now on, so a module can let go of what it keeps for it.
	OnDelete(deleted func(threadID string)) (stop func())
}

// Store is the host's database, for a module's own tables. Prefix table names with
// the module's name.
type Store struct{ *gorm.DB }

// DataDir is the host's data folder, for a module's own files. Use a subfolder
// named after the module.
type DataDir string
