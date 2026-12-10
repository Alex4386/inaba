package terminal

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

type idleAgent struct{}

func (idleAgent) ID() string { return "idle" }
func (idleAgent) Open(context.Context, provider.Config, provider.Emit) (provider.Session, error) {
	return idleSession{}, nil
}

type idleSession struct{}

func (idleSession) NativeSessionID() string                                 { return "n" }
func (idleSession) Prompt(context.Context, provider.Prompt) (string, error) { return "end_turn", nil }
func (idleSession) Interrupt(context.Context) error                         { return nil }
func (idleSession) Respond(context.Context, string, string) error           { return nil }
func (idleSession) Close() error                                            { return nil }

// reloads is the host, counting the threads asked to take up their tools again.
type reloads struct {
	*host.Host
	mu      sync.Mutex
	threads []string
}

func (r *reloads) ReloadTools(thread string) {
	r.mu.Lock()
	r.threads = append(r.threads, thread)
	r.mu.Unlock()
	r.Host.ReloadTools(thread)
}

func (r *reloads) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.threads)
}

// A terminal's owner shares it with a thread they may drive; its agent gets the tools, its
// people watch, and only the owner types.
func TestSharingATerminalWithAnAgent(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	h := host.New(idleAgent{})
	t.Cleanup(h.Close)
	threads := &reloads{Host: h}
	s := newService(threads, h)
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	if err := h.Contribute([]module.Contribution{{Services: func(server *connect.Server) { inabav1connect.RegisterHostTerminalServiceHandler(server, s) }}}); err != nil {
		t.Fatal(err)
	}
	handler, _ := h.Handler()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	transport := connecthttp.NewTransport(srv.Client(), srv.URL)
	client := inabav1connect.NewHostTerminalServiceClient(connect.NewClient(transport))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	as := func(user, permissions string) context.Context {
		cctx, info := connect.NewClientContext(ctx)
		info.RequestHeader().Set(rpc.UserHeader, user)
		info.RequestHeader().Set(rpc.PermissionsHeader, permissions)
		return cctx
	}
	alice, bob := as("alice", rpc.PermThreadsAnywhere), as("bob", "")
	term, err := client.OpenHostTerminal(alice, &inabav1.OpenHostTerminalRequest{Cwd: testdir.New(t), Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	mine, _ := h.CreateThread(rpc.Trusted(ctx), &inabav1.CreateThreadRequest{Provider: "idle", Cwd: testdir.New(t), Title: "Fix it"})
	carols, _ := h.CreateThread(rpc.Trusted(ctx), &inabav1.CreateThreadRequest{Provider: "idle", Cwd: testdir.New(t)})
	alerts := inabav1connect.NewAlertServiceClient(connect.NewClient(transport))
	if _, err := alerts.SetSeats(ctx, &inabav1.SetSeatsRequest{Seq: 1, Drivers: map[string]string{carols.Id: "carol"}}); err != nil {
		t.Fatal(err)
	}
	share := func(who context.Context, thread string) (*inabav1.HostTerminal, error) {
		return client.ShareHostTerminal(who, &inabav1.ShareHostTerminalRequest{Id: term.Id, ThreadId: thread})
	}

	if _, err := share(as("bob", rpc.PermThreadsAnywhere), mine.Id); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("bob shared alice's terminal: %v", err)
	}
	if _, err := share(alice, "nope"); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("shared with no thread: %v", err)
	}
	if _, err := share(alice, carols.Id); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("shared with a thread carol drives: %v", err)
	}
	if got := s.mcpFor(mine, nil); len(got) != 0 || threads.count() != 0 {
		t.Fatalf("tools before any share: %v, %d reloads", got, threads.count())
	}
	got, err := share(alice, mine.Id)
	if err != nil || got.Share.GetThreadId() != mine.Id || got.Share.ThreadTitle != "Fix it" || got.Share.OwnerId != "alice" {
		t.Fatalf("shared: %v, %v", got, err)
	}
	if len(s.mcpFor(mine, nil)) != 1 || len(s.mcpFor(carols, nil)) != 0 || threads.count() != 1 {
		t.Fatalf("after sharing, tools %v and %v, %d reloads", s.mcpFor(mine, nil), s.mcpFor(carols, nil), threads.count())
	}
	// Sharing again with the same thread gives it back; the agent has its tools already.
	if _, err := share(alice, mine.Id); err != nil || threads.count() != 1 {
		t.Errorf("given back: %v, %d reloads", err, threads.count())
	}

	// The thread's people see it and watch it, at its owner's size; they do not type into it.
	if list, err := client.ListHostTerminals(bob, &inabav1.ListHostTerminalsRequest{ThreadId: mine.Id}); err != nil || len(list.Terminals) != 1 || list.Terminals[0].Cols != 100 {
		t.Errorf("bob lists the thread's: %v, %v", list, err)
	}
	if list, err := client.ListHostTerminals(bob, &inabav1.ListHostTerminalsRequest{ThreadId: carols.Id}); err != nil || len(list.Terminals) != 0 {
		t.Errorf("another thread's list: %v, %v", list, err)
	}
	if _, err := client.ListHostTerminals(bob, &inabav1.ListHostTerminalsRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("bob lists his own without threads-anywhere: %v", err)
	}
	watch, err := client.AttachHostTerminal(bob, &inabav1.AttachHostTerminalRequest{Id: term.Id, Cols: 50, Rows: 10})
	if err != nil {
		t.Fatal(err)
	}
	if first, err := watch.Receive(); err != nil || first.Share.GetThreadId() != mine.Id {
		t.Fatalf("the watcher's first message: %v, %v", first, err)
	}
	if list, _ := client.ListHostTerminals(alice, &inabav1.ListHostTerminalsRequest{}); list.GetTerminals()[0].GetCols() != 100 {
		t.Errorf("a watcher resized it: %v", list)
	}
	// Even one who may open terminals of their own.
	bobToo := as("bob", rpc.PermThreadsAnywhere)
	if _, err := client.WriteHostTerminal(bobToo, &inabav1.WriteHostTerminalRequest{Id: term.Id, Data: []byte("x")}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("a watcher typed: %v", err)
	}
	if _, err := client.ResizeHostTerminal(bobToo, &inabav1.ResizeHostTerminalRequest{Id: term.Id, Cols: 50, Rows: 10}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("a watcher resized: %v", err)
	}

	// The agent types; the owner typing takes it back.
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: s.mcpFor(mine, nil)[0].URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "terminal_type", Arguments: map[string]any{"text": "echo agent-$((2+2))", "enter": true}})
	if err != nil || res.IsError {
		t.Fatalf("typing: %v, %v", res, err)
	}
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "terminal_wait", Arguments: map[string]any{"for": "agent-4"}})
	var waited struct{ Matched bool }
	if err == nil && !res.IsError {
		_ = json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &waited)
	}
	if !waited.Matched {
		t.Fatalf("waiting: %v, %v", res, err)
	}
	holder := func() inabav1.TerminalHolder {
		list, _ := client.ListHostTerminals(alice, &inabav1.ListHostTerminalsRequest{})
		return list.GetTerminals()[0].GetShare().GetHolder()
	}
	if holder() != inabav1.TerminalHolder_TERMINAL_HOLDER_AGENT {
		t.Errorf("the agent typed but does not have it: %v", holder())
	}
	if _, err := client.WriteHostTerminal(alice, &inabav1.WriteHostTerminalRequest{Id: term.Id, Data: []byte("\r")}); err != nil || holder() != inabav1.TerminalHolder_TERMINAL_HOLDER_PERSON {
		t.Errorf("alice typed and did not take it: %v, %v", err, holder())
	}
	// Taking back explicitly asks no seat, and stopping ends it for the agent.
	if got, err := client.ShareHostTerminal(alice, &inabav1.ShareHostTerminalRequest{Id: term.Id, Hold: true}); err != nil || got.Share.GetHolder() != inabav1.TerminalHolder_TERMINAL_HOLDER_PERSON {
		t.Errorf("held: %v, %v", got, err)
	}
	if got, err := share(alice, ""); err != nil || got.Share != nil {
		t.Errorf("stopped: %v, %v", got, err)
	}
	if res, _ := cs.CallTool(ctx, &mcp.CallToolParams{Name: "terminal_read"}); res == nil || !res.IsError {
		t.Errorf("read after stopping: %v", res)
	}
	if list, _ := client.ListHostTerminals(bob, &inabav1.ListHostTerminalsRequest{ThreadId: mine.Id}); len(list.GetTerminals()) != 0 {
		t.Errorf("listed after stopping: %v", list)
	}
	// The watcher's stream ends with the share, and a new one is refused.
	ended := make(chan struct{})
	go func() {
		for {
			if _, err := watch.Receive(); err != nil {
				close(ended)
				return
			}
		}
	}()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the watcher still watches")
	}
	if out, err := client.AttachHostTerminal(bob, &inabav1.AttachHostTerminalRequest{Id: term.Id}); err == nil {
		if _, err = out.Receive(); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("watched after stopping: %v", err)
		}
	}

	// Its thread deleted, or the terminal closed, the share ends.
	if _, err := share(alice, mine.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DeleteThread(rpc.Trusted(ctx), &inabav1.DeleteThreadRequest{ThreadId: mine.Id}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for holder() != inabav1.TerminalHolder_TERMINAL_HOLDER_UNSPECIFIED || len(s.shared(mine.Id)) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the share outlived its thread")
		}
		time.Sleep(20 * time.Millisecond)
	}
	other, _ := h.CreateThread(rpc.Trusted(ctx), &inabav1.CreateThreadRequest{Provider: "idle", Cwd: testdir.New(t)})
	if _, err := share(alice, other.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CloseHostTerminal(alice, &inabav1.CloseHostTerminalRequest{Id: term.Id}); err != nil {
		t.Fatal(err)
	}
	if len(s.shared(other.Id)) != 0 || len(s.mcpFor(other, nil)) != 0 {
		t.Error("a closed terminal is still shared")
	}
}
