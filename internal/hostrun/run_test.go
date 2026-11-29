package hostrun

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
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
	return Options{Listen: "127.0.0.1:" + strconv.Itoa(port), DataPath: data, SocketPath: config.SocketPath(data), SettingsFiles: []string{user}, UserFile: user, NoSelfUpdate: "updated with its app"}
}

// start runs a host and waits until its control socket answers.
func start(t *testing.T, ctx context.Context, o Options) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- Run(ctx, o) }()
	for deadline := time.Now().Add(10 * time.Second); control.Dial(o.SocketPath) == nil; time.Sleep(20 * time.Millisecond) {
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

// A restart asked of the host ends Run with ErrRestart, and an update is refused with the reason given.
func TestRunReturnsErrRestartAndRefusesSelfUpdate(t *testing.T) {
	o := options(t)
	done := start(t, context.Background(), o)
	system := inabav1connect.NewSystemServiceClient(connect.NewClient(control.Dial(o.SocketPath)))
	if _, err := system.UpgradeHost(context.Background(), &inabav1.UpgradeHostRequest{}); connect.CodeOf(err) != connect.CodeFailedPrecondition || control.Plain(err).Error() != "updated with its app" {
		t.Fatalf("update: %v", err)
	}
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
