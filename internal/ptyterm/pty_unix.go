//go:build unix

package ptyterm

import (
	"errors"
	"os"
	"os/exec"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

type unixPTY struct {
	*os.File
	cmd  *exec.Cmd
	done chan struct{}
}

// endGrace is how long a hung-up process has to finish (an agent's CLI saving its session) before it is killed.
var endGrace = 3 * time.Second

func startPTY(argv []string, dir string, env []string, cols, rows uint16) (pseudo, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, err
	}
	return &unixPTY{f, cmd, make(chan struct{})}, nil
}

func (p *unixPTY) Resize(cols, rows uint16) error {
	// Through Control, which holds the fd open: Wait or End may close it meanwhile, and pty.Setsize's bare Fd() races that.
	rc, err := p.File.SyscallConn()
	if err != nil {
		return err
	}
	cerr := rc.Control(func(fd uintptr) {
		err = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: rows})
	})
	return errors.Join(cerr, err)
}

func (p *unixPTY) End() {
	// Hung up by hand: on macOS a close waits out the Read in progress, so it alone never reaches the
	// process. The group (its own session's, by Setsid) takes in an agent's CLI under a wrapper. Kill covers
	// one that ignores it or takes too long.
	_ = p.File.Close()
	_ = unix.Kill(-p.cmd.Process.Pid, unix.SIGHUP)
	select {
	case <-p.done:
	case <-time.After(endGrace):
		_ = p.cmd.Process.Kill()
	}
}

// Wait comes once Read has drained the output; closing here frees the master of a process
// that exited on its own, which End may never be called for. A second Close is harmless.
func (p *unixPTY) Wait() {
	_ = p.cmd.Wait()
	_ = p.File.Close()
	close(p.done)
}
