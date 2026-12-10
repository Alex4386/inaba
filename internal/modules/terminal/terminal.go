// Package terminal is the terminal module: shells on the host that belong to no project
// or thread, opened from the web UI and running until closed.
package terminal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/fx"
	"google.golang.org/protobuf/types/known/timestamppb"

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

// Module is the terminal module, for a host to run.
var Module = module.Module{
	Name:        "terminal",
	Title:       "Terminals",
	Description: "Shells on this machine apart from any project, opened from the web UI and kept running until closed.",
	Default:     true,
	Option: fx.Options(
		fx.Provide(newService),
		module.Provide(func(s *service) module.Contribution {
			return module.Contribution{
				Services:   func(server *connect.Server) { inabav1connect.RegisterHostTerminalServiceHandler(server, s) },
				MCPServers: s.mcpFor,
			}
		}),
		fx.Invoke(func(lc fx.Lifecycle, s *service) { lc.Append(fx.StartStopHook(s.start, s.stop)) }),
	),
}

// maxTerminals bounds the processes the module runs.
const maxTerminals = 32

type entry struct {
	info *inabav1.HostTerminal
	term *ptyterm.Terminal
	// owner is the account that opened it, the only one besides trusted calls to use it.
	owner string
	// share is whether it is shared with a thread's agent, whose people may then watch it.
	share *termshare.Share
}

// sharedWith reports whether e is shared with thread now; an exited terminal is not shared.
func sharedWith(e *entry, thread string) bool {
	return thread != "" && e.share.Thread() == thread && !e.term.Exited()
}

// mine reports whether the caller may see and use e.
func mine(ctx context.Context, e *entry) bool {
	user, trusted := rpc.Caller(ctx)
	return trusted || e.owner == user
}

type service struct {
	inabav1connect.UnimplementedHostTerminalServiceHandler
	threads module.Threads
	events  module.Events
	// tools are the terminal_* tools, for the threads terminals are shared with.
	tools      *threadmcp.Server
	stopFollow []func()

	mu sync.Mutex
	// terminals in the order they were opened.
	terminals []*entry
	// stopped is set once the module stops; a late open must not start a shell no one will end.
	stopped bool
}

func newService(threads module.Threads, events module.Events) *service {
	return &service{threads: threads, events: events}
}

func (s *service) start() error {
	tools, err := threadmcp.Serve(func(r *http.Request) *mcp.Server {
		return termshare.Server("terminal", r.PathValue("thread"), s.shared)
	})
	if err != nil {
		return fmt.Errorf("could not open the terminal tools' address: %w", err)
	}
	s.tools = tools
	s.stopFollow = []func(){
		s.events.Follow(func(e *inabav1.Event) bool { return e.GetTurnEnded() != nil }, func(e module.ThreadEvent) {
			if !e.Copied {
				s.each(func(x *entry) { x.share.AgentDone(e.Thread.GetId()) })
			}
		}),
		s.events.OnDelete(func(thread string) { s.each(func(x *entry) { x.share.StopFor(thread) }) }),
	}
	return nil
}

// each calls f with every terminal.
func (s *service) each(f func(*entry)) {
	s.mu.Lock()
	all := append([]*entry(nil), s.terminals...)
	s.mu.Unlock()
	for _, e := range all {
		f(e)
	}
}

// shared is what is shared with thread now, for its agent's tools.
func (s *service) shared(thread string) []termshare.Shared {
	var out []termshare.Shared
	s.each(func(e *entry) {
		if sharedWith(e, thread) {
			out = append(out, termshare.Shared{ID: e.info.Id, Name: e.info.Name, Cwd: e.info.Cwd, Term: e.term, Share: e.share})
		}
	})
	return out
}

// mcpFor gives a thread's agent the terminal tools while a terminal is shared with it: they
// are not in every agent's context for the rare thread that uses them.
func (s *service) mcpFor(thread *inabav1.Thread, _ *inabav1.Project) []provider.MCPServer {
	if s.tools == nil || len(s.shared(thread.GetId())) == 0 {
		return nil
	}
	return []provider.MCPServer{{Name: "terminal", URL: s.tools.URL(thread.Id)}}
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
	all := s.terminals
	s.terminals = nil
	s.mu.Unlock()
	for _, e := range all {
		e.share.Stop()
		e.term.Close()
	}
}

// size is a viewer's terminal size, or zero for the default.
func size(cols, rows uint32) (uint16, uint16) {
	if ptyterm.ValidSize(cols, rows) {
		return uint16(cols), uint16(rows)
	}
	return 0, 0
}

// find is the caller's terminal by id, and its index; another account's is not found, so
// its id is not confirmed.
func (s *service) find(ctx context.Context, id string) (int, *entry) {
	for i, e := range s.terminals {
		if e.info.Id == id && mine(ctx, e) {
			return i, e
		}
	}
	return -1, nil
}

func (s *service) get(ctx context.Context, id string) (*entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, e := s.find(ctx, id); e != nil {
		return e, nil
	}
	return nil, connect.NewError(connect.CodeNotFound, "no terminal "+id)
}

// view is a terminal as callers see it, with whether it has exited, its title, size and share now.
func view(e *entry) *inabav1.HostTerminal {
	_, cols, rows, _ := e.term.Snapshot()
	v := &inabav1.HostTerminal{Id: e.info.Id, Cwd: e.info.Cwd, StartedAt: e.info.StartedAt, Exited: e.term.Exited(), Title: e.term.Title(), Name: e.info.Name, Cols: uint32(cols), Rows: uint32(rows)}
	if st, _ := e.share.State(); st.ThreadId != "" && !v.Exited {
		v.Share = st
	}
	return v
}

// thread is the thread a call names, as the caller sees it.
func (s *service) thread(ctx context.Context, id string) (*inabav1.Thread, error) {
	if s.threads == nil {
		return nil, connect.NewError(connect.CodeNotFound, "no thread "+id)
	}
	return s.threads.GetThread(ctx, &inabav1.GetThreadRequest{ThreadId: id})
}

func (s *service) ListHostTerminals(ctx context.Context, req *inabav1.ListHostTerminalsRequest) (*inabav1.ListHostTerminalsResponse, error) {
	// The terminals shared with a thread are for its people to watch, as they watch the thread.
	if req.ThreadId != "" {
		if _, err := s.thread(ctx, req.ThreadId); err != nil {
			return nil, err
		}
	} else if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res := &inabav1.ListHostTerminalsResponse{}
	for _, e := range s.terminals {
		if req.ThreadId != "" && sharedWith(e, req.ThreadId) || req.ThreadId == "" && mine(ctx, e) {
			res.Terminals = append(res.Terminals, view(e))
		}
	}
	return res, nil
}

func (s *service) OpenHostTerminal(ctx context.Context, req *inabav1.OpenHostTerminalRequest) (*inabav1.HostTerminal, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	dir := req.Cwd
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "this machine has no home folder; name a folder")
		}
		dir = home
	}
	if !filepath.IsAbs(dir) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the folder must be an absolute path")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, connect.NewError(connect.CodeInvalidArgument, dir+" is not a folder")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, connect.NewError(connect.CodeUnavailable, "the terminal module is stopping")
	}
	if len(s.terminals) >= maxTerminals {
		return nil, connect.NewError(connect.CodeResourceExhausted, "a host runs at most "+strconv.Itoa(maxTerminals)+" terminals; close one first")
	}
	cols, rows := size(req.Cols, req.Rows)
	argv := shell.Provider{}.TerminalCommand("")
	t, err := ptyterm.Start(argv, dir, cols, rows)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, "could not start "+argv[0]+": "+err.Error())
	}
	owner, _ := rpc.Caller(ctx)
	e := &entry{info: &inabav1.HostTerminal{Id: newID(), Cwd: dir, StartedAt: timestamppb.New(time.Now())}, term: t, owner: owner, share: termshare.New()}
	e.share.EndWith(t)
	s.terminals = append(s.terminals, e)
	return view(e), nil
}

func (s *service) AttachHostTerminal(ctx context.Context, req *inabav1.AttachHostTerminalRequest, stream inabav1connect.HostTerminalServiceAttachHostTerminalServerStream) error {
	e, err := s.get(ctx, req.Id)
	watch := ""
	if err != nil {
		// Someone else's, shared with a thread: its people watch it as it is, while it is shared.
		if e, watch = s.watched(ctx, req.Id); e == nil {
			return err
		}
	} else if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return err
	}
	if cols, rows := size(req.Cols, req.Rows); cols > 0 && watch == "" && !e.term.Exited() {
		_ = e.term.Resize(cols, rows)
	}
	return termshare.Attach(ctx, e.term, e.share, watch, stream.Send)
}

// watched is another account's terminal by id, when it is shared with a thread the caller
// sees, and that thread.
func (s *service) watched(ctx context.Context, id string) (*entry, string) {
	s.mu.Lock()
	var e *entry
	for _, x := range s.terminals {
		if x.info.Id == id {
			e = x
		}
	}
	s.mu.Unlock()
	if e == nil {
		return nil, ""
	}
	thread := e.share.Thread()
	if !sharedWith(e, thread) {
		return nil, ""
	}
	if _, err := s.thread(ctx, thread); err != nil {
		return nil, ""
	}
	return e, thread
}

func (s *service) WriteHostTerminal(ctx context.Context, req *inabav1.WriteHostTerminalRequest) (*inabav1.WriteHostTerminalResponse, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	e, err := s.get(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	if err := e.term.Write(req.Data); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	e.share.PersonTyped(req.Data)
	return &inabav1.WriteHostTerminalResponse{}, nil
}

func (s *service) ResizeHostTerminal(ctx context.Context, req *inabav1.ResizeHostTerminalRequest) (*inabav1.ResizeHostTerminalResponse, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	cols, rows := size(req.Cols, req.Rows)
	if cols == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, ptyterm.BadSize)
	}
	e, err := s.get(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	if err := e.term.Resize(cols, rows); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	return &inabav1.ResizeHostTerminalResponse{}, nil
}

// maxName bounds a terminal's name, in characters.
const maxName = 200

func (s *service) RenameHostTerminal(ctx context.Context, req *inabav1.RenameHostTerminalRequest) (*inabav1.HostTerminal, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if utf8.RuneCountInString(name) > maxName {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("a terminal's name is at most %d characters", maxName))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, e := s.find(ctx, req.Id)
	if e == nil {
		return nil, connect.NewError(connect.CodeNotFound, "no terminal "+req.Id)
	}
	e.info.Name = name
	return view(e), nil
}

func (s *service) CloseHostTerminal(ctx context.Context, req *inabav1.CloseHostTerminalRequest) (*inabav1.CloseHostTerminalResponse, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	s.mu.Lock()
	i, gone := s.find(ctx, req.Id)
	if gone == nil {
		s.mu.Unlock()
		// Already gone, or not the caller's: closing it is done either way, and confirms nothing.
		return &inabav1.CloseHostTerminalResponse{}, nil
	}
	s.terminals = append(s.terminals[:i:i], s.terminals[i+1:]...)
	s.mu.Unlock()
	gone.share.Stop()
	gone.term.Close()
	return &inabav1.CloseHostTerminalResponse{}, nil
}

func (s *service) ShareHostTerminal(ctx context.Context, req *inabav1.ShareHostTerminalRequest) (*inabav1.HostTerminal, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	// Only its owner's: another account's is not found, as for every other call.
	e, err := s.get(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	// Taking one's own terminal back asks no one, whoever drives the thread it is shared with.
	if req.Hold {
		e.share.Hold()
		return view(e), nil
	}
	if req.ThreadId == "" {
		e.share.Stop()
		return view(e), nil
	}
	if e.term.Exited() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "its shell has exited; open another to share")
	}
	// The host's seat check has held thread_id to whoever may drive it; the thread must be one
	// the caller sees on this host.
	th, err := s.thread(ctx, req.ThreadId)
	if err != nil {
		return nil, err
	}
	owner, _ := rpc.Caller(ctx)
	if e.share.Set(th.Id, th.Title, owner) {
		// Its agent takes up the tools now, or after its turn.
		s.threads.ReloadTools(th.Id)
	}
	return view(e), nil
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
