//go:build !linux

package desktop

import (
	"errors"
	"net"
)

// Frames cross in shared memory on Linux alone (shm_linux.go); elsewhere the wire is a pipe that carries no fds.

func fdConn(any) *net.UnixConn { return nil }

var errNoShm = errors.New("frames in shared memory are for Linux")

func frameMemfd([]byte, int) (int, error)     { return -1, errNoShm }
func mapFrame(int, int) ([]byte, error)       { return nil, errNoShm }
func unmapFrame([]byte)                       {}
func closeFd(int)                             {}
func sendFd(*net.UnixConn, []byte, int) error { return errNoShm }

type fdReader struct{ c *net.UnixConn }

func (r *fdReader) Read(p []byte) (int, error) { return r.c.Read(p) }
func (r *fdReader) next() int                  { return -1 }
func (r *fdReader) close()                     {}
