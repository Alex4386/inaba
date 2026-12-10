//go:build linux && !android

package desktop

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/desktophelper"
	"github.com/Alex4386/inaba/internal/version"
)

// On Linux the helper serves a Wayland session that shares its screen only through its portal (GNOME, KDE, COSMIC):
// the host starts it as a child of its own, run as the user, with its end of the wire on fd 3, a socket that also
// carries frames' memfds. It ends when the wire does: when the host lets go of it, or dies.

// helperFor is what the helper is run with: wanted whenever the host's own desktop is not a headless one it runs
// itself, which then stands for the machine's. Whether the session needs it is told when it is dialed.
func (s *service) helperFor(set *inabav1.DesktopSettings) []string {
	if set.GetHeadless() && !sharing(set) {
		return nil
	}
	args := []string{}
	if s.dataDir != "" {
		args = append(args, "--grant", filepath.Join(s.dataDir, "desktop-portal-grant"))
	}
	if set.GetGnomeDirect() {
		w, h, err := headlessSize(set.GetHeadlessSize())
		if err != nil {
			w, h = 1920, 1080
		}
		args = append(args, "--mutter", "--virtual", fmt.Sprintf("%dx%d", w, h))
	}
	return args
}

// helperExe is the helper: beside inaba, as released and installed, else on PATH.
func helperExe() (string, error) {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), desktophelper.Name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return exec.LookPath(desktophelper.Name)
}

// child is the helper's end of the wire as the host holds it: closed, the helper ends, or is ended.
type child struct {
	*net.UnixConn
	cmd    *exec.Cmd
	exited chan struct{}
}

// Socket is the socket, whose fds the wire takes frames in.
func (c *child) Socket() *net.UnixConn { return c.UnixConn }

func (c *child) Close() error {
	err := c.UnixConn.Close()
	go func() {
		select {
		case <-c.exited:
		case <-time.After(5 * time.Second):
			_ = c.cmd.Process.Kill()
		}
	}()
	return err
}

func dialHelper(args []string) (io.ReadWriteCloser, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if !desk.Portal(ctx) {
		return nil, errHelperIdle
	}
	exe, err := helperExe()
	if err != nil {
		return nil, fmt.Errorf("no %s beside inaba: install it from the same release", desktophelper.Name)
	}
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	ours, theirs := os.NewFile(uintptr(pair[0]), "desktop-helper"), os.NewFile(uintptr(pair[1]), "wire")
	defer theirs.Close()
	conn, err := net.FileConn(ours)
	ours.Close()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, append([]string{"serve"}, args...)...)
	cmd.ExtraFiles = []*os.File{theirs}
	log := slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug).Writer()
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		conn.Close()
		return nil, err
	}
	c := &child{UnixConn: conn.(*net.UnixConn), cmd: cmd, exited: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		slog.Debug("inaba-desktop-helper ended", "err", err)
		close(c.exited)
	}()
	return c, nil
}

func helperUnreachable(err error) string {
	return "inaba-desktop-helper, which shares this GNOME, KDE or COSMIC desktop through its screen-sharing portal, is not running (" + err.Error() + ")."
}

func helperStaleNote(build string) string {
	return fmt.Sprintf("inaba-desktop-helper is %s and the host %s: update inaba (inaba update), which updates both.", build, version.String())
}
