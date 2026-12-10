//go:build linux

package desktop

import (
	"context"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// Over a socket, as the Linux helper's wire is, a frame's pixels come in a sealed memfd, and the call to share is
// passed on.
func TestFramesCrossInSharedMemory(t *testing.T) {
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	conn := func(fd int) *net.UnixConn {
		f := os.NewFile(uintptr(fd), "wire")
		defer f.Close()
		c, err := net.FileConn(f)
		if err != nil {
			t.Fatal(err)
		}
		return c.(*net.UnixConn)
	}
	host, agent := conn(pair[0]), conn(pair[1])
	defer host.Close()
	d := &sharing{fake: &fake{}}
	go func() {
		defer agent.Close()
		if _, _, err := ReadHello(agent); err != nil {
			return
		}
		_ = WriteHello(agent, "v1")
		_ = ServeRemote(agent, d, nil)
	}()
	r, _, _, err := DialRemote(host, "v1")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if err := r.Share(ctx); err != nil || !d.shared.Load() {
		t.Fatalf("share: %v", err)
	}
	got := make(chan []byte, 1)
	go func() {
		_ = r.Capture(ctx, &inabav1.DesktopCaptureStart{DisplayId: 1}, func(f *Frame) {
			select {
			case got <- append([]byte(nil), f.Data...):
			default:
			}
		})
	}()
	select {
	case b := <-got:
		if string(b) != "\x09\x09\x09\x09" {
			t.Fatalf("pixels %v", b)
		}
	case <-ctx.Done():
		t.Fatal("no frame came")
	}
}

// An unsealed memfd is not mapped: the helper could cut it short under the host.
func TestAnUnsealedFrameIsRefused(t *testing.T) {
	fd, err := unix.MemfdCreate("x", unix.MFD_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	_ = unix.Ftruncate(fd, 16)
	if _, err := mapFrame(fd, 16); err == nil {
		t.Fatal("mapped")
	}
	sealed, err := frameMemfd([]byte{1, 2, 3}, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(sealed)
	if _, err := mapFrame(sealed, 32); err == nil {
		t.Fatal("mapped past its end")
	}
	m, err := mapFrame(sealed, 16)
	if err != nil || m[2] != 3 {
		t.Fatalf("%v %v", m, err)
	}
	unmapFrame(m)
}

type sharing struct {
	*fake
	shared atomic.Bool
}

func (s *sharing) Share(context.Context) error { s.shared.Store(true); return nil }
