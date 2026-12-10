//go:build linux

package desktop

import (
	"errors"
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// Frames in shared memory, for the wire over a Unix socket (the Linux helper's): each frame's pixels go in a memfd of
// their own, sealed so they cannot change or shrink under the host, and only the fd crosses the socket.

// fdConn is rw as a socket fds cross, or nil: a *net.UnixConn, or what wraps one and gives it by Socket().
func fdConn(rw any) *net.UnixConn {
	switch c := rw.(type) {
	case *net.UnixConn:
		return c
	case interface{ Socket() *net.UnixConn }:
		return c.Socket()
	}
	return nil
}

// frameMemfd is a sealed memfd holding data, padded to size.
func frameMemfd(data []byte, size int) (int, error) {
	fd, err := unix.MemfdCreate("inaba-frame", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
	if err != nil {
		return -1, err
	}
	fail := func(err error) (int, error) {
		unix.Close(fd)
		return -1, err
	}
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		return fail(err)
	}
	m, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return fail(err)
	}
	copy(m, data)
	if err := unix.Munmap(m); err != nil {
		return fail(err)
	}
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_ADD_SEALS, unix.F_SEAL_SHRINK|unix.F_SEAL_GROW|unix.F_SEAL_WRITE|unix.F_SEAL_SEAL); err != nil {
		return fail(err)
	}
	return fd, nil
}

// mapFrame maps a frame's memfd, read only, once it is sealed and holds size bytes: the helper can then neither change
// it nor cut it short under the host, which would crash it.
func mapFrame(fd int, size int) ([]byte, error) {
	seals, err := unix.FcntlInt(uintptr(fd), unix.F_GET_SEALS, 0)
	if err != nil {
		return nil, err
	}
	const want = unix.F_SEAL_SHRINK | unix.F_SEAL_WRITE
	if seals&want != want {
		return nil, errors.New("a frame's memory is not sealed")
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return nil, err
	}
	if size <= 0 || st.Size < int64(size) {
		return nil, fmt.Errorf("a frame's memory holds %d bytes, not %d", st.Size, size)
	}
	return unix.Mmap(fd, 0, size, unix.PROT_READ, unix.MAP_SHARED)
}

func unmapFrame(m []byte) { _ = unix.Munmap(m) }

func closeFd(fd int) { _ = unix.Close(fd) }

// sendFd writes b with fd passed alongside it.
func sendFd(c *net.UnixConn, b []byte, fd int) error {
	n, _, err := c.WriteMsgUnix(b, unix.UnixRights(fd), nil)
	if err == nil && n < len(b) {
		_, err = c.Write(b[n:])
	}
	return err
}

// fdReader reads a socket, keeping the fds that come with its bytes, in order.
type fdReader struct {
	c   *net.UnixConn
	fds []int
}

func (r *fdReader) Read(p []byte) (int, error) {
	oob := make([]byte, unix.CmsgSpace(4*16))
	n, oobn, flags, _, err := r.c.ReadMsgUnix(p, oob)
	if oobn > 0 {
		msgs, _ := unix.ParseSocketControlMessage(oob[:oobn])
		for i := range msgs {
			fds, _ := unix.ParseUnixRights(&msgs[i])
			for _, fd := range fds {
				unix.CloseOnExec(fd)
			}
			r.fds = append(r.fds, fds...)
		}
	}
	if err == nil && flags&unix.MSG_CTRUNC != 0 {
		err = errors.New("more fds came than the desktop helper's wire takes")
	}
	return n, err
}

// next is the fd that came first and is not taken yet, or -1.
func (r *fdReader) next() int {
	if len(r.fds) == 0 {
		return -1
	}
	fd := r.fds[0]
	r.fds = r.fds[1:]
	return fd
}

func (r *fdReader) close() {
	for _, fd := range r.fds {
		unix.Close(fd)
	}
	r.fds = nil
}
