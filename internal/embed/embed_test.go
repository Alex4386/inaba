package embed

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/config"
	"github.com/Alex4386/inaba/internal/control"
	"github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/hostrun"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
)

func status(t *testing.T, b []byte) *inabav1.EmbedStatus {
	t.Helper()
	st := &inabav1.EmbedStatus{}
	if err := proto.Unmarshal(b, st); err != nil {
		t.Fatal(err)
	}
	return st
}

// waitState waits until the library says it is in state.
func waitState(t *testing.T, l *Lib, want inabav1.EmbedState) *inabav1.EmbedStatus {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		st := status(t, l.Status())
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("state %v, want %v (%s)", st.State, want, st.Error)
		}
	}
}

func config_(t *testing.T, dir string) []byte {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	b, _ := proto.Marshal(&inabav1.EmbedConfig{DataDir: dir, Listen: "127.0.0.1:" + strconv.Itoa(port), SettingsFiles: []string{filepath.Join(dir, "config.json")}})
	return b
}

// The host starts, says so through the state callback, stops when told, and starts again;
// a restart asked of it is left to the program that carries it.
func TestStartStopAndRestart(t *testing.T) {
	dir := testdir.New(t)
	var mu sync.Mutex
	var seen []inabav1.EmbedState
	l := &Lib{OnState: func(b []byte) {
		mu.Lock()
		seen = append(seen, status(t, b).State)
		mu.Unlock()
	}}
	cfg := config_(t, dir)
	if err := l.Start(cfg); err != nil {
		t.Fatal(err)
	}
	if err := l.Start(cfg); err == nil {
		t.Fatal("a second start of a running host went through")
	}
	if st := waitState(t, l, inabav1.EmbedState_EMBED_STATE_RUNNING); st.Version == "" {
		t.Fatalf("status: %v", st)
	}
	l.Stop()
	if st := status(t, l.Status()); st.State != inabav1.EmbedState_EMBED_STATE_STOPPED {
		t.Fatalf("after stop: %v", st)
	}
	l.Stop() // one not running is left alone

	if err := l.Start(cfg); err != nil {
		t.Fatal(err)
	}
	waitState(t, l, inabav1.EmbedState_EMBED_STATE_RUNNING)
	// The program that carries it sets the host up through Call; a wrong one is told why.
	b, err := l.Call(context.Background(), "/inaba.v1.ModuleService/ListModules", nil)
	modules := &inabav1.ListModulesResponse{}
	if err != nil || proto.Unmarshal(b, modules) != nil {
		t.Fatalf("call: %v", err)
	}
	if _, err := l.Call(context.Background(), "/inaba.v1.ModuleService/SetModule", mustMarshal(&inabav1.SetModuleRequest{Name: "nope"})); err == nil || strings.Contains(err.Error(), "404") {
		t.Fatalf("a bad call: %v", err)
	}
	if _, err := l.Call(context.Background(), "/other.Service/Method", nil); err == nil {
		t.Fatal("a call outside inaba went through")
	}
	socket := config.SocketPath(filepath.Join(dir, "inaba.db"))
	system := inabav1connect.NewSystemServiceClient(connect.NewClient(control.Dial(socket)))
	if _, err := system.RestartHost(context.Background(), &inabav1.RestartHostRequest{}); err != nil {
		t.Fatal(err)
	}
	waitState(t, l, inabav1.EmbedState_EMBED_STATE_RESTART)
	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 4 || seen[0] != inabav1.EmbedState_EMBED_STATE_STARTING || seen[len(seen)-1] != inabav1.EmbedState_EMBED_STATE_RESTART {
		t.Fatalf("states told: %v", seen)
	}
}

func TestStartRefusesABadConfigAndSaysWhenSignedOut(t *testing.T) {
	l := &Lib{}
	for _, cfg := range []*inabav1.EmbedConfig{{DataDir: "relative"}, {DataDir: t.TempDir(), Server: "ftp://inaba.example.com"}, {DataDir: t.TempDir(), Environment: []string{"NOEQUALS"}}} {
		b, _ := proto.Marshal(cfg)
		if err := l.Start(b); err == nil {
			t.Errorf("%v started", cfg)
		}
	}
	if err := l.Start([]byte{0xff, 0xff}); err == nil {
		t.Error("bytes that are no message started")
	}
	// No token, no sign-in, nothing to listen on.
	none := testdir.New(t)
	// The app's environment reaches the host's process, which setenv in the app would not.
	t.Setenv("INABA_EMBED_TEST", "")
	b, _ := proto.Marshal(&inabav1.EmbedConfig{DataDir: none, SettingsFiles: []string{filepath.Join(none, "config.json")}, Environment: []string{"INABA_EMBED_TEST=/opt/homebrew/bin:/usr/bin"}})
	if err := l.Start(b); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("INABA_EMBED_TEST"); got != "/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("environment: %q", got)
	}
	// The app learns the CLI's folder from the library, not by working it out again.
	if st := waitState(t, l, inabav1.EmbedState_EMBED_STATE_FAILED); !st.SignedOut || st.DefaultDataDir != filepath.Dir(config.Host.DataPath()) {
		t.Fatalf("status: %v", st)
	}
}

// A host the server no longer takes stops as signed out, and says from where.
func TestAHostRemovedFromItsServerIsSignedOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	dir := testdir.New(t)
	cfg := &inabav1.EmbedConfig{}
	if err := proto.Unmarshal(config_(t, dir), cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Server, cfg.Token = srv.URL, "inaba_host_x"
	l := &Lib{}
	if err := l.Start(mustMarshal(cfg)); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, l, inabav1.EmbedState_EMBED_STATE_FAILED)
	if want := "This Mac was removed from " + strings.TrimPrefix(srv.URL, "http://") + " or its sign-in was revoked."; !st.SignedOut || st.Error != want {
		t.Fatalf("status: %v, want the error %q", st, want)
	}
}

// fakeServer approves a sign-in on its second poll.
type fakeServer struct {
	inabav1connect.UnimplementedHostServiceHandler
	polls atomic.Int32
}

func (f *fakeServer) StartHostLogin(_ context.Context, req *inabav1.StartHostLoginRequest) (*inabav1.StartHostLoginResponse, error) {
	return &inabav1.StartHostLoginResponse{DeviceCode: "dev", UserCode: "ABCD-EFGH", VerificationUriComplete: "/ui/device?code=ABCD-EFGH", IntervalSeconds: 2, ExpiresAt: timestamppb.New(time.Now().Add(time.Minute))}, nil
}

func (f *fakeServer) PollHostLogin(_ context.Context, req *inabav1.PollHostLoginRequest) (*inabav1.PollHostLoginResponse, error) {
	if f.polls.Add(1) < 2 {
		return &inabav1.PollHostLoginResponse{Pending: true}, nil
	}
	return &inabav1.PollHostLoginResponse{RefreshToken: "refresh", Host: &inabav1.Host{Id: "h1", Name: "mini"}}, nil
}

func TestLoginSavesTheSignIn(t *testing.T) {
	server := connect.NewServer()
	inabav1connect.RegisterHostServiceHandler(server, &fakeServer{})
	mux := http.NewServeMux()
	if err := rpc.Mount(mux, server); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	dir := t.TempDir()
	l := &Lib{}
	ctx := context.Background()
	// A web UI page's address, pasted, signs in at its server.
	req, _ := proto.Marshal(&inabav1.EmbedLoginRequest{Server: srv.URL + "/ui/hosts?x=1", DataDir: dir, Name: "mini"})
	b, err := l.LoginBegin(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	begun := &inabav1.EmbedLogin{}
	if err := proto.Unmarshal(b, begun); err != nil || begun.UserCode != "ABCD-EFGH" || begun.VerificationUri != srv.URL+"/ui/device?code=ABCD-EFGH" || begun.IntervalSeconds != 2 {
		t.Fatalf("begun: %v %v", begun, err)
	}
	if _, err := l.LoginPoll(ctx, "other"); err == nil {
		t.Fatal("a code never begun was polled")
	}
	for i, pending := range []bool{true, false} {
		b, err := l.LoginPoll(ctx, begun.DeviceCode)
		res := &inabav1.EmbedLoginResult{}
		if err != nil || proto.Unmarshal(b, res) != nil || res.Pending != pending {
			t.Fatalf("poll %d: %v %v", i, res, err)
		}
	}
	creds, err := hostrun.LoadCredentials(filepath.Join(dir, "inaba.db"))
	if err != nil || creds.RefreshToken != "refresh" || creds.HostName != "mini" || creds.Server != srv.URL {
		t.Fatalf("saved: %v %v", creds, err)
	}
	if fi, err := os.Stat(hostrun.CredentialsPath(filepath.Join(dir, "inaba.db"))); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("the sign-in's file: %v %v", fi, err)
	}
}

func TestLogLinesAreSerialized(t *testing.T) {
	was := slog.Default()
	defer slog.SetDefault(was)
	var got []*inabav1.EmbedLog
	LogTo(func(b []byte) {
		line := &inabav1.EmbedLog{}
		if proto.Unmarshal(b, line) == nil {
			got = append(got, line)
		}
	})
	slog.Debug("hidden")
	slog.With("module", "devices").WithGroup("hub").Warn("stopped", "port", 12)
	if len(got) != 1 || got[0].Level != "WARN" || got[0].Message != "stopped" || got[0].Attrs["module"] != "devices" || got[0].Attrs["hub.port"] != "12" || got[0].TimeUnixMs == 0 {
		t.Fatalf("lines: %v", got)
	}
}

// A provider across the boundary answers calls by number, later and from another
// goroutine, and its frames reach the display's capture alone.
func TestRemoteDesktop(t *testing.T) {
	var r *Remote
	var ops []int32
	var mu sync.Mutex
	r = &Remote{Call: func(id uint64, op int32, req []byte) {
		mu.Lock()
		ops = append(ops, op)
		mu.Unlock()
		go func() {
			switch op {
			case OpDisplays:
				b, _ := proto.Marshal(&inabav1.DesktopDisplays{Displays: []*inabav1.DesktopDisplay{{Id: 1, Width: 3840, Height: 2160, Scale: 2, Primary: true}}})
				r.Reply(id, b, "")
			case OpInput:
				in := &inabav1.DesktopInput{}
				if proto.Unmarshal(req, in) != nil || in.GetClick().GetX() != 10 {
					r.Reply(id, nil, "not the click sent")
					return
				}
				r.Reply(id, nil, "")
				r.Reply(id, nil, "a second answer is dropped")
			case OpPermissions:
				r.Reply(id, nil, "the app is not allowed to look")
			default:
				r.Reply(id, nil, "")
			}
		}()
	}}
	ctx := context.Background()
	displays, err := r.Displays(ctx)
	if err != nil || len(displays) != 1 || displays[0].Width != 3840 {
		t.Fatalf("displays: %v %v", displays, err)
	}
	if err := r.Input(ctx, &inabav1.DesktopInput{DisplayId: 1, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: 10, Y: 20}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Permissions(ctx); err == nil || err.Error() != "the app is not allowed to look" {
		t.Fatalf("a failed call: %v", err)
	}

	capture, stop := context.WithCancel(ctx)
	var frames atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- r.Capture(capture, &inabav1.DesktopCaptureStart{DisplayId: 1}, func(f *desktop.Frame) { frames.Add(1) })
	}()
	for deadline := time.Now().Add(5 * time.Second); frames.Load() == 0 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		r.Frame(&desktop.Frame{DisplayID: 1, Width: 2, Height: 1, Stride: 8, Data: make([]byte, 8)})
		r.Frame(&desktop.Frame{DisplayID: 2})
	}
	if err := r.Capture(ctx, &inabav1.DesktopCaptureStart{DisplayId: 1}, func(*desktop.Frame) {}); err == nil {
		t.Fatal("a display was captured twice at once")
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	n := frames.Load()
	r.Frame(&desktop.Frame{DisplayID: 1})
	if n == 0 || frames.Load() != n {
		t.Fatalf("frames: %d then %d", n, frames.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ops) != 5 || ops[3] != OpCaptureStart || ops[4] != OpCaptureStop {
		t.Fatalf("calls: %v", ops)
	}

	// An answer that never comes fails the call rather than hold it for good.
	callTimeout = 50 * time.Millisecond
	defer func() { callTimeout = 30 * time.Second }()
	silent := &Remote{Call: func(uint64, int32, []byte) {}}
	if _, err := silent.Displays(ctx); err == nil {
		t.Fatal("a call with no answer returned")
	}
}

func mustMarshal(m proto.Message) []byte {
	b, err := proto.Marshal(m)
	if err != nil {
		panic(err)
	}
	return b
}

// A host that runs already, as the CLI's, is controlled rather than started again: calls reach it,
// and stopping lets go of it while it runs on.
func TestAttachesToARunningHost(t *testing.T) {
	dir := testdir.New(t)
	cfg := config_(t, dir)
	owner := &Lib{}
	if err := owner.Start(cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Stop)
	waitState(t, owner, inabav1.EmbedState_EMBED_STATE_RUNNING)

	l := &Lib{}
	if err := l.Start(cfg); err != nil {
		t.Fatal(err)
	}
	if st := status(t, l.Status()); st.State != inabav1.EmbedState_EMBED_STATE_RUNNING || !st.Attached {
		t.Fatalf("attached: %v", st)
	}
	if _, err := l.Call(context.Background(), "/inaba.v1.ModuleService/ListModules", nil); err != nil {
		t.Fatal(err)
	}
	l.Stop()
	if st := status(t, l.Status()); st.State != inabav1.EmbedState_EMBED_STATE_STOPPED || st.Attached {
		t.Fatalf("let go: %v", st)
	}
	if _, err := owner.Call(context.Background(), "/inaba.v1.ModuleService/ListModules", nil); err != nil {
		t.Fatalf("the host stopped with the one attached: %v", err)
	}

	// One gone is taken over: the host runs here instead.
	attachCheck = 50 * time.Millisecond
	if err := l.Start(cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Stop)
	owner.Stop()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := status(t, l.Status())
		if st.State == inabav1.EmbedState_EMBED_STATE_RUNNING && !st.Attached {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not taken over: %v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestCallsLeaveNoConnectionOpen(t *testing.T) {
	l := &Lib{}
	if err := l.Start(config_(t, testdir.New(t))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Stop)
	waitState(t, l, inabav1.EmbedState_EMBED_STATE_RUNNING)
	open := func() int { e, _ := os.ReadDir("/dev/fd"); return len(e) }
	call := func() {
		if _, err := l.Call(context.Background(), "/inaba.v1.ModuleService/ListModules", nil); err != nil {
			t.Fatal(err)
		}
	}
	call()
	before := open()
	for range 50 {
		call()
	}
	// The host closes its end once it reads the client's gone: a moment later.
	deadline := time.Now().Add(5 * time.Second)
	for open() > before+10 {
		if time.Now().After(deadline) {
			t.Fatalf("%d descriptors open after 50 calls, %d before", open(), before)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
