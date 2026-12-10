package sideshell

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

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

// serve runs the module on a host of its own, and returns the way to call that host's API.
func serve(t *testing.T) (*host.Host, connect.Transport) {
	h, transport, _, _ := serveAll(t)
	return h, transport
}

// serveAll is serve, with the module and the threads it reloads too.
func serveAll(t *testing.T) (*host.Host, connect.Transport, *service, *reloads) {
	t.Helper()
	// A plain shell, whatever the machine's login shell prints. PowerShell on Windows reads the
	// same lines below.
	t.Setenv("SHELL", "/bin/sh")
	h := host.New(idleAgent{})
	t.Cleanup(h.Close)
	r := &reloads{Host: h}
	s := newService(r, h)
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	if err := h.Contribute([]module.Contribution{{Services: func(server *connect.Server) { inabav1connect.RegisterShellServiceHandler(server, s) }}}); err != nil {
		t.Fatal(err)
	}
	handler, _ := h.Handler()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return h, connecthttp.NewTransport(srv.Client(), srv.URL), s, r
}

func TestAShellBesideEachThread(t *testing.T) {
	ctx, cancel := context.WithTimeout(rpc.Trusted(context.Background()), time.Minute)
	t.Cleanup(cancel)
	h, transport := serve(t)
	client := inabav1connect.NewShellServiceClient(connect.NewClient(transport))

	// The shell ends with the test, but Windows may not have let go of its folder yet.
	dir := testdir.New(t)
	// Windows may name the temp folder the short way, and the shell the long way.
	if long, err := filepath.EvalSymlinks(dir); err == nil && runtime.GOOS == "windows" {
		dir = long
	}
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "idle", Cwd: dir})
	if _, err := client.WriteShell(ctx, &inabav1.WriteShellRequest{ThreadId: th.Id, Data: []byte("x")}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("writing before the shell started: %v", err)
	}
	out, err := client.AttachShell(ctx, &inabav1.AttachShellRequest{ThreadId: th.Id, Cols: 250, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.WriteShell(ctx, &inabav1.WriteShellRequest{ThreadId: th.Id, Data: []byte("echo \"inaba-$((1+1)) $PWD\"\r")}); err != nil {
		t.Fatal(err)
	}
	var got string
	for !strings.Contains(got, "inaba-2 ") {
		chunk, err := out.Receive()
		if err != nil {
			t.Fatalf("output so far %q: %v", got, err)
		}
		got += string(chunk.Data)
	}
	// It runs in the thread's folder.
	if !strings.Contains(got, "inaba-2 "+dir) && !strings.Contains(got, "inaba-2 /private"+dir) {
		t.Fatalf("the shell is not in the thread's folder: %q", got)
	}

	// A second shell is a process of its own, and closing it leaves the first running.
	second, err := client.AttachShell(ctx, &inabav1.AttachShellRequest{ThreadId: th.Id, ShellId: "two", Cols: 132, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	size := "echo \"size-$(stty size)\"\r"
	if runtime.GOOS == "windows" {
		size = "echo \"size-$([Console]::WindowHeight) $([Console]::WindowWidth)\"\r"
	}
	if _, err := client.WriteShell(ctx, &inabav1.WriteShellRequest{ThreadId: th.Id, ShellId: "two", Data: []byte(size)}); err != nil {
		t.Fatal(err)
	}
	// It started at the viewer's size, not 80 by 24.
	for got = ""; !strings.Contains(got, "size-40 132"); {
		chunk, err := second.Receive()
		if err != nil {
			t.Fatalf("second shell so far %q: %v", got, err)
		}
		got += string(chunk.Data)
	}
	if _, err := client.CloseShell(ctx, &inabav1.CloseShellRequest{ThreadId: th.Id, ShellId: "two"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.WriteShell(ctx, &inabav1.WriteShellRequest{ThreadId: th.Id, ShellId: "two", Data: []byte("x")}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("writing to a closed shell: %v", err)
	}
	if _, err := client.WriteShell(ctx, &inabav1.WriteShellRequest{ThreadId: th.Id, Data: []byte("\n")}); err != nil {
		t.Fatalf("the first shell went with the second: %v", err)
	}
	if bad, err := client.AttachShell(ctx, &inabav1.AttachShellRequest{ThreadId: th.Id, ShellId: "../x"}); err == nil {
		if _, err := bad.Receive(); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("a shell id with a slash: %v", err)
		}
	}

	// Its thread deleted, the shell ends and its stream with it.
	if _, err := h.DeleteThread(ctx, &inabav1.DeleteThreadRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		for {
			if _, err := out.Receive(); err != nil {
				ended <- err
				return
			}
		}
	}()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the shell outlived its thread")
	}
}

// On a thread someone else drives, a person watches its running shells as they are, but does not start one or
// size it to their own screen.
func TestADrivenThreadsShellIsWatched(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	// Before the server closes, which waits on the streams.
	defer cancel()
	h, transport := serve(t)
	client := inabav1connect.NewShellServiceClient(connect.NewClient(transport))
	as := func(user, permissions string) context.Context {
		cctx, info := connect.NewClientContext(ctx)
		info.RequestHeader().Set(rpc.UserHeader, user)
		info.RequestHeader().Set(rpc.PermissionsHeader, permissions)
		return cctx
	}
	th, _ := h.CreateThread(rpc.Trusted(ctx), &inabav1.CreateThreadRequest{Provider: "idle", Cwd: testdir.New(t)})
	alerts := inabav1connect.NewAlertServiceClient(connect.NewClient(transport))
	if _, err := alerts.SetSeats(ctx, &inabav1.SetSeatsRequest{Seq: 1, Drivers: map[string]string{th.Id: "alice"}}); err != nil {
		t.Fatal(err)
	}
	// The first chunk of an attach says the shell's size.
	attach := func(user, permissions string, cols uint32) (*inabav1.TerminalOutput, error) {
		out, err := client.AttachShell(as(user, permissions), &inabav1.AttachShellRequest{ThreadId: th.Id, Cols: cols, Rows: 30})
		if err != nil {
			return nil, err
		}
		return out.Receive()
	}

	if _, err := attach("bob", "", 100); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("someone else started a shell on the driven thread: %v", err)
	}
	if first, err := attach("alice", "", 120); err != nil || first.Cols != 120 {
		t.Fatalf("the driver's shell: %v %v", first, err)
	}
	if first, err := attach("bob", "", 100); err != nil || first.Cols != 120 {
		t.Fatalf("someone else watching the running shell: %v %v", first, err)
	}
	if first, err := attach("carol", rpc.PermDriveAny, 90); err != nil || first.Cols != 90 {
		t.Fatalf("an administrator's attach: %v %v", first, err)
	}
}

// Only a shell's thread's driver hands it to an agent, and only to a thread they may drive; the agent gets the
// shell tools then, and loses the shell when either thread goes.
func TestHandingAShellToAnAgent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	h, transport, s, reloaded := serveAll(t)
	client := inabav1connect.NewShellServiceClient(connect.NewClient(transport))
	as := func(user string) context.Context {
		cctx, info := connect.NewClientContext(ctx)
		info.RequestHeader().Set(rpc.UserHeader, user)
		return cctx
	}
	thread := func() *inabav1.Thread {
		th, _ := h.CreateThread(rpc.Trusted(ctx), &inabav1.CreateThreadRequest{Provider: "idle", Cwd: testdir.New(t)})
		return th
	}
	alices, bobs, open, gone := thread(), thread(), thread(), thread()
	alerts := inabav1connect.NewAlertServiceClient(connect.NewClient(transport))
	if _, err := alerts.SetSeats(ctx, &inabav1.SetSeatsRequest{Seq: 1, Drivers: map[string]string{alices.Id: "alice", bobs.Id: "bob"}}); err != nil {
		t.Fatal(err)
	}
	alice := as("alice")
	out, err := client.AttachShell(alice, &inabav1.AttachShellRequest{ThreadId: alices.Id, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	if first, err := out.Receive(); err != nil || first.Share == nil || first.Share.ThreadId != "" {
		t.Fatalf("the first message is not the share: %v, %v", first, err)
	}
	hand := func(who context.Context, to string) (*inabav1.ShareShellResponse, error) {
		return client.ShareShell(who, &inabav1.ShareShellRequest{ThreadId: alices.Id, AgentThreadId: to})
	}
	if _, err := hand(as("bob"), bobs.Id); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("bob handed alice's thread's shell over: %v", err)
	}
	if _, err := hand(alice, bobs.Id); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("alice handed it to the thread bob drives: %v", err)
	}
	if _, err := hand(alice, "nope"); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("handed to no thread: %v", err)
	}
	if reloaded.count() != 0 || len(s.mcpFor(open, nil)) != 0 {
		t.Fatal("tools before any share")
	}
	if got, err := hand(alice, open.Id); err != nil || got.Share.ThreadId != open.Id || got.Share.OwnerId != "alice" {
		t.Fatalf("handed to a thread no one drives: %v, %v", got, err)
	}
	if reloaded.count() != 1 || len(s.mcpFor(open, nil)) != 1 || len(s.mcpFor(alices, nil)) != 0 {
		t.Fatalf("after handing over: %d reloads", reloaded.count())
	}
	// Beside another thread, the shell is named with its thread.
	if got := s.shared(open.Id); len(got) != 1 || got[0].ID != alices.Id+"/main" {
		t.Errorf("shared with the other thread: %+v", got)
	}
	// Typing takes it back from the agent; the stream says so.
	if _, err := client.WriteShell(alice, &inabav1.WriteShellRequest{ThreadId: alices.Id, Data: []byte("\r")}); err != nil {
		t.Fatal(err)
	}
	// Its agent's thread gone, the shell is no longer handed to it.
	if _, err := hand(alice, gone.Id); err != nil || reloaded.count() != 2 {
		t.Fatalf("moved to another: %v, %d reloads", err, reloaded.count())
	}
	if _, err := h.DeleteThread(rpc.Trusted(ctx), &inabav1.DeleteThreadRequest{ThreadId: gone.Id}); err != nil {
		t.Fatal(err)
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	waitFor("the share outlived the agent's thread", func() bool { return len(s.shared(gone.Id)) == 0 })
	// Its own thread gone, the shell ends and the share with it.
	if got, err := hand(alice, alices.Id); err != nil || got.Share.ThreadId != alices.Id {
		t.Fatalf("handed to its own thread: %v, %v", got, err)
	}
	if got := s.shared(alices.Id); len(got) != 1 || got[0].ID != "main" {
		t.Errorf("shared with its own thread: %+v", got)
	}
	if _, err := h.DeleteThread(rpc.Trusted(ctx), &inabav1.DeleteThreadRequest{ThreadId: alices.Id}); err != nil {
		t.Fatal(err)
	}
	waitFor("the share outlived the shell's thread", func() bool { return len(s.shared(alices.Id)) == 0 })
}
