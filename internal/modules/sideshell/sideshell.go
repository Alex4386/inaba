// Package sideshell is the shell module: a shell in each thread's folder, beside its
// conversation, for running commands while the agent works.
package sideshell

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/fx"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/provider/shell"
	"github.com/Alex4386/inaba/internal/ptyterm"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/termshare"
	"github.com/Alex4386/inaba/internal/threadmcp"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

// Module is the shell module, for a host to run.
var Module = module.Module{
	Name:        "shell",
	Title:       "Terminal beside threads",
	Description: "A shell in each thread's folder, next to the conversation, for running commands while the agent works.",
	Default:     true,
	Option: fx.Options(
		fx.Provide(newService),
		module.Provide(func(s *service) module.Contribution {
			return module.Contribution{
				Services:   func(server *connect.Server) { inabav1connect.RegisterShellServiceHandler(server, s) },
				MCPServers: s.mcpFor,
			}
		}),
		fx.Invoke(func(lc fx.Lifecycle, s *service) { lc.Append(fx.StartStopHook(s.start, s.stop)) }),
	),
}

type service struct {
	inabav1connect.UnimplementedShellServiceHandler
	threads module.Threads
	events  module.Events
	// tools are the shell_* tools, for the threads shells are handed to.
	tools *threadmcp.Server

	mu sync.Mutex
	// shells are by thread, then by shell id.
	shells map[string]map[string]*running
	// stopped is set once the module stops; a late attach must not start a shell no one will end.
	stopped    bool
	stopFollow []func()
}

// running is one running shell, and whether it is handed to a thread's agent.
type running struct {
	term  *ptyterm.Terminal
	share *termshare.Share
}

func newService(threads module.Threads, events module.Events) *service {
	return &service{threads: threads, events: events, shells: map[string]map[string]*running{}}
}

func (s *service) start() error {
	tools, err := threadmcp.Serve(func(r *http.Request) *mcp.Server {
		return termshare.Server("shell", r.PathValue("thread"), s.shared)
	})
	if err != nil {
		return fmt.Errorf("could not open the shell tools' address: %w", err)
	}
	s.tools = tools
	s.stopFollow = []func(){
		s.events.OnDelete(s.end),
		s.events.Follow(func(e *inabav1.Event) bool { return e.GetTurnEnded() != nil }, func(e module.ThreadEvent) {
			if !e.Copied {
				s.each(func(_, _ string, sh *running) { sh.share.AgentDone(e.Thread.GetId()) })
			}
		}),
	}
	return nil
}

func (s *service) stop() {
	for _, stop := range s.stopFollow {
		stop()
	}
	if s.tools != nil {
		_ = s.tools.Close()
	}
	s.mu.Lock()
	s.stopped = true
	shells := s.shells
	s.shells = map[string]map[string]*running{}
	s.mu.Unlock()
	for _, byID := range shells {
		for _, sh := range byID {
			sh.share.Stop()
			sh.term.Close()
		}
	}
}

// end closes a thread's shells, and ends what was handed to its agent, as the thread goes.
func (s *service) end(threadID string) {
	s.mu.Lock()
	byID := s.shells[threadID]
	delete(s.shells, threadID)
	s.mu.Unlock()
	for _, sh := range byID {
		sh.share.Stop()
		sh.term.Close()
	}
	s.each(func(_, _ string, sh *running) { sh.share.StopFor(threadID) })
}

// each calls f with every shell, by its thread and id.
func (s *service) each(f func(thread, id string, sh *running)) {
	type one struct {
		thread, id string
		sh         *running
	}
	var all []one
	s.mu.Lock()
	for thread, byID := range s.shells {
		for id, sh := range byID {
			all = append(all, one{thread, id, sh})
		}
	}
	s.mu.Unlock()
	for _, o := range all {
		f(o.thread, o.id, o.sh)
	}
}

// toolID names a shell to thread's agent: by its id beside its own thread ("main" for the
// first), and with its thread's id before it beside another.
func toolID(agentThread, thread, id string) string {
	if id == "" {
		id = "main"
	}
	if thread == agentThread {
		return id
	}
	return thread + "/" + id
}

// shared is what is handed to thread's agent now, for its tools.
func (s *service) shared(thread string) []termshare.Shared {
	var out []termshare.Shared
	s.each(func(from, id string, sh *running) {
		if thread == "" || sh.share.Thread() != thread || sh.term.Exited() {
			return
		}
		x := termshare.Shared{ID: toolID(thread, from, id), Term: sh.term, Share: sh.share}
		if th, err := s.threads.GetThread(rpc.Trusted(context.Background()), &inabav1.GetThreadRequest{ThreadId: from}); err == nil {
			x.Cwd = th.Cwd
			if from != thread {
				x.Name = "beside thread " + strings.TrimSpace(th.Title)
			}
		}
		out = append(out, x)
	})
	return out
}

// mcpFor gives a thread's agent the shell tools while a shell is handed to it: they are not
// in every agent's context for the rare thread that uses them.
func (s *service) mcpFor(thread *inabav1.Thread, _ *inabav1.Project) []provider.MCPServer {
	if s.tools == nil || len(s.shared(thread.GetId())) == 0 {
		return nil
	}
	return []provider.MCPServer{{Name: "shell", URL: s.tools.URL(thread.Id)}}
}

// maxShells bounds the processes one thread's shells can run.
const maxShells = 16

var validShellID = regexp.MustCompile(`^[A-Za-z0-9_-]{0,32}$`)

func checkShellID(id string) error {
	if !validShellID.MatchString(id) {
		return connect.NewError(connect.CodeInvalidArgument, "a shell id is up to 32 letters, digits, - and _")
	}
	return nil
}

// open returns one of the thread's shells, starting it if it is not running.
func (s *service) open(threadID, shellID string, cols, rows uint16) (*running, error) {
	if err := checkShellID(shellID); err != nil {
		return nil, err
	}
	th, err := s.threads.GetThread(rpc.Trusted(context.Background()), &inabav1.GetThreadRequest{ThreadId: threadID})
	if err != nil {
		return nil, err
	}
	// Before the lock: a module may start something for it, as the desktop module a display.
	env := s.threads.Env(threadID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, connect.NewError(connect.CodeUnavailable, "the shell module is stopping")
	}
	byID := s.shells[threadID]
	if sh := byID[shellID]; sh != nil && !sh.term.Exited() {
		if cols > 0 && rows > 0 {
			_ = sh.term.Resize(cols, rows)
		}
		return sh, nil
	}
	if _, again := byID[shellID]; !again && len(byID) >= maxShells {
		return nil, connect.NewError(connect.CodeResourceExhausted, "a thread has at most "+strconv.Itoa(maxShells)+" shells; close one first")
	}
	argv := shell.Provider{}.TerminalCommand("")
	t, err := ptyterm.Start(argv, th.Cwd, cols, rows, env...)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, "could not start "+argv[0]+": "+err.Error())
	}
	if byID == nil {
		byID = map[string]*running{}
		s.shells[threadID] = byID
	}
	// A shell started again is not handed to anyone: what was handed over ended with its process.
	sh := &running{term: t, share: termshare.New()}
	sh.share.EndWith(t)
	byID[shellID] = sh
	return sh, nil
}

// running returns one of the thread's shells if it was started.
func (s *service) running(threadID, shellID string) (*running, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sh := s.shells[threadID][shellID]; sh != nil {
		return sh, nil
	}
	return nil, connect.NewError(connect.CodeFailedPrecondition, "that shell is not running; attach to it to start it")
}

func (s *service) CloseShell(_ context.Context, req *inabav1.CloseShellRequest) (*inabav1.CloseShellResponse, error) {
	s.mu.Lock()
	sh := s.shells[req.ThreadId][req.ShellId]
	delete(s.shells[req.ThreadId], req.ShellId)
	s.mu.Unlock()
	if sh != nil {
		sh.share.Stop()
		sh.term.Close()
	}
	return &inabav1.CloseShellResponse{}, nil
}

func (s *service) AttachShell(ctx context.Context, req *inabav1.AttachShellRequest, stream inabav1connect.ShellServiceAttachShellServerStream) error {
	var cols, rows uint16
	if ptyterm.ValidSize(req.Cols, req.Rows) {
		cols, rows = uint16(req.Cols), uint16(req.Rows)
	}
	var sh *running
	if err := s.threads.MayDrive(ctx, req.ThreadId); err != nil {
		// Someone else drives the thread: its running shell is watched as it is, not started or resized.
		if sh, _ = s.running(req.ThreadId, req.ShellId); sh == nil {
			return err
		}
	} else if sh, err = s.open(req.ThreadId, req.ShellId, cols, rows); err != nil {
		return err
	}
	return termshare.Attach(ctx, sh.term, sh.share, "", stream.Send)
}

func (s *service) WriteShell(_ context.Context, req *inabav1.WriteShellRequest) (*inabav1.WriteShellResponse, error) {
	sh, err := s.running(req.ThreadId, req.ShellId)
	if err != nil {
		return nil, err
	}
	if err := sh.term.Write(req.Data); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	sh.share.PersonTyped(req.Data)
	return &inabav1.WriteShellResponse{}, nil
}

func (s *service) ResizeShell(_ context.Context, req *inabav1.ResizeShellRequest) (*inabav1.ResizeShellResponse, error) {
	if !ptyterm.ValidSize(req.Cols, req.Rows) {
		return nil, connect.NewError(connect.CodeInvalidArgument, ptyterm.BadSize)
	}
	sh, err := s.running(req.ThreadId, req.ShellId)
	if err != nil {
		return nil, err
	}
	if err := sh.term.Resize(uint16(req.Cols), uint16(req.Rows)); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	return &inabav1.ResizeShellResponse{}, nil
}

func (s *service) ShareShell(ctx context.Context, req *inabav1.ShareShellRequest) (*inabav1.ShareShellResponse, error) {
	// The host's seat check has held thread_id, the shell's own thread, to its driver.
	sh, err := s.running(req.ThreadId, req.ShellId)
	if err != nil {
		return nil, err
	}
	answer := func() (*inabav1.ShareShellResponse, error) {
		st, _ := sh.share.State()
		return &inabav1.ShareShellResponse{Share: st}, nil
	}
	if req.Hold {
		sh.share.Hold()
		return answer()
	}
	if req.AgentThreadId == "" {
		sh.share.Stop()
		return answer()
	}
	if sh.term.Exited() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "that shell has exited; open it again to hand it over")
	}
	// The agent's thread is another seat: the caller must be one who may drive it too.
	if err := s.threads.MayDrive(ctx, req.AgentThreadId); err != nil {
		return nil, err
	}
	th, err := s.threads.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: req.AgentThreadId})
	if err != nil {
		return nil, err
	}
	owner, _ := rpc.Caller(ctx)
	if sh.share.Set(th.Id, th.Title, owner) {
		s.threads.ReloadTools(th.Id)
	}
	return answer()
}
