package hostrun

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/config"
	"github.com/Alex4386/inaba/internal/control"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/internal/tunnel"
)

func options(t *testing.T) Options {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	dir := testdir.New(t)
	data, user := filepath.Join(dir, "inaba.db"), filepath.Join(dir, "config.json")
	return Options{Listen: "127.0.0.1:" + strconv.Itoa(port), DataPath: data, SocketPath: config.SocketPath(data), SettingsFiles: []string{user}, UserFile: user}
}

// up reports whether the host serves: its local API answers, as the control socket takes
// connections from the start, before the host is ready.
func up(o Options) bool {
	res, err := http.Get("http://" + o.Listen + "/v1/providers")
	if err != nil {
		return false
	}
	res.Body.Close()
	return true
}

// start runs a host and waits until it serves.
func start(t *testing.T, ctx context.Context, o Options) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- Run(ctx, o) }()
	for deadline := time.Now().Add(10 * time.Second); !up(o); time.Sleep(20 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatalf("the host stopped as it started: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the host did not start")
		}
	}
	return done
}

// A host that is stopped lets go of everything, for a process that goes on: it can be run again.
func TestRunStopsCleanlyAndRunsAgain(t *testing.T) {
	o := options(t)
	for range 2 {
		ctx, cancel := context.WithCancel(context.Background())
		done := start(t, ctx, o)
		res, err := http.Get("http://" + o.Listen + "/v1/providers")
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("the local API: %v %v", res, err)
		}
		res.Body.Close()
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("stopped with %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("the host did not stop")
		}
		if _, err := os.Stat(o.SocketPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the control socket is left: %v", err)
		}
		if c, err := net.DialTimeout("tcp", o.Listen, time.Second); err == nil {
			c.Close()
			t.Fatal("the local listener is still open")
		}
	}
}

// A restart asked of the host ends Run with ErrRestart.
func TestRunReturnsErrRestart(t *testing.T) {
	o := options(t)
	done := start(t, context.Background(), o)
	system := inabav1connect.NewSystemServiceClient(connect.NewClient(control.Dial(o.SocketPath)))
	if _, err := system.RestartHost(context.Background(), &inabav1.RestartHostRequest{}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrRestart) {
			t.Fatalf("stopped with %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the host did not stop for the restart")
	}
}

func TestRunWithoutASignInSaysSo(t *testing.T) {
	o := options(t)
	o.Listen = ""
	if err := Run(context.Background(), o); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("error: %v", err)
	}
}

// signedOutServer refuses every host's tunnel, and refreshes a sign-in only `good` times.
type signedOutServer struct {
	inabav1connect.UnimplementedHostServiceHandler
	good, refreshes atomic.Int32
}

func (f *signedOutServer) RefreshHostToken(context.Context, *inabav1.RefreshHostTokenRequest) (*inabav1.RefreshHostTokenResponse, error) {
	if f.refreshes.Add(1) > f.good.Load() {
		return nil, connect.NewError(connect.CodeUnauthenticated, "unknown refresh token")
	}
	return &inabav1.RefreshHostTokenResponse{AccessToken: "access", ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}, nil
}

func (f *signedOutServer) start(t *testing.T) string {
	t.Helper()
	server := connect.NewServer()
	inabav1connect.RegisterHostServiceHandler(server, f)
	mux := http.NewServeMux()
	if err := rpc.Mount(mux, server); err != nil {
		t.Fatal(err)
	}
	mux.HandleFunc(tunnel.Path, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func runSignedOut(t *testing.T, o Options) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- Run(context.Background(), o) }()
	select {
	case err := <-done:
		if !errors.Is(err, ErrSignedOut) || !strings.Contains(err.Error(), "inaba login --server "+o.Server) {
			t.Fatalf("stopped with %v", err)
		}
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("a signed-out host kept trying")
		return nil
	}
}

// A host the server no longer takes stops and says to sign in again, instead of knocking forever:
// a static token refused, or a sign-in whose refresh is refused once its access token was.
func TestASignedOutHostStops(t *testing.T) {
	f := &signedOutServer{}
	url := f.start(t)

	static := options(t)
	static.Server, static.Token = url, "inaba_host_x"
	runSignedOut(t, static)
	if f.refreshes.Load() != 0 {
		t.Fatal("a static token was refreshed")
	}

	// The access token it had is refused: it is dropped and bought again, which the server refuses.
	f.good.Store(1)
	signedIn := options(t)
	signedIn.Server = url
	if err := SaveCredentials(signedIn.DataPath, &Credentials{Server: url, HostID: "h", RefreshToken: "refresh"}); err != nil {
		t.Fatal(err)
	}
	runSignedOut(t, signedIn)
	if f.refreshes.Load() != 2 {
		t.Fatalf("refreshed %d times, want 2", f.refreshes.Load())
	}
}

// Retries wait from 3 s, doubling up to a minute, each less up to a quarter at random.
func TestRetryWaitsBackOff(t *testing.T) {
	step := retryMin
	for _, want := range []time.Duration{3 * time.Second, 6 * time.Second, 12 * time.Second, 24 * time.Second, 48 * time.Second, time.Minute, time.Minute} {
		if step != want {
			t.Fatalf("step %v, want %v", step, want)
		}
		var wait time.Duration
		wait, step = retryWait(step)
		if wait > want || wait < want*3/4 {
			t.Fatalf("waited %v at step %v", wait, want)
		}
	}
}

// A second host on the same data refuses before it opens the database or starts a module.
func TestASecondHostOnTheSameDataRefusesFirst(t *testing.T) {
	o := options(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := start(t, ctx, o)
	second := o
	second.Listen = ""
	second.Token = "x"
	// Data of its own, so its lock is free and the socket is what it trips on.
	second.DataPath = filepath.Join(t.TempDir(), "inaba.db")
	if err := Run(context.Background(), second); err == nil || !strings.Contains(err.Error(), "already listening") {
		t.Fatalf("second host: %v", err)
	}
	cancel()
	<-done
}

// A second host on the same data refuses while the first holds its lock; one on other data
// (another user's, say) runs beside it.
func TestASecondHostOnTheSameDataRefuses(t *testing.T) {
	o := options(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := start(t, ctx, o)
	same := options(t)
	same.DataPath = o.DataPath
	// Windows keeps the locked file's pid from being read, so who holds it may go unnamed there.
	if err := Run(context.Background(), same); err == nil || !strings.Contains(err.Error(), "another inaba host runs on this data (") {
		t.Fatalf("same data: %v", err)
	}
	// Other data is another host: it starts while the first runs.
	ctx2, cancel2 := context.WithCancel(context.Background())
	other := start(t, ctx2, options(t))
	cancel2()
	<-other
	cancel()
	<-done
	// Once the first has stopped, its lock is free again.
	ctx3, cancel3 := context.WithCancel(context.Background())
	done = start(t, ctx3, same)
	cancel3()
	<-done
}
