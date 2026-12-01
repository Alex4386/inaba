package hostrun

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/config"
	"github.com/Alex4386/inaba/internal/control"
	"github.com/Alex4386/inaba/internal/testdir"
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
