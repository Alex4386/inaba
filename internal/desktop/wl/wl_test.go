//go:build linux

package wl

import (
	"context"
	"encoding/binary"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Every kind of argument comes back as it was sent: strings and arrays padded to a word, fixed point to 1/256.
func TestArgumentsRoundTrip(t *testing.T) {
	b, fds, err := Marshal(7, 3, uint32(42), int32(-5), Fixed(-1.5), "héllo", []byte{1, 2, 3}, "", FD(9))
	if err != nil {
		t.Fatal(err)
	}
	if len(fds) != 1 || fds[0] != 9 || len(b)%4 != 0 {
		t.Fatalf("fds %v, %d bytes", fds, len(b))
	}
	if id, word := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:]); id != 7 || word&0xffff != 3 || int(word>>16) != len(b) {
		t.Fatalf("header %d %#x for %d bytes", id, word, len(b))
	}
	e := NewEvent(b[8:])
	if u, i, f, s, a, empty := e.Uint(), e.Int(), e.Fixed(), e.String(), e.Array(), e.String(); u != 42 || i != -5 || f != -1.5 || s != "héllo" || string(a) != "\x01\x02\x03" || empty != "" || e.Err() != nil {
		t.Fatalf("read back %v %v %v %q %v %q (%v)", u, i, f, s, a, empty, e.Err())
	}
	e.Uint()
	if e.Err() == nil {
		t.Fatal("reading past the end is not an error")
	}
	if _, _, err := Marshal(1, 0, 3.5); err == nil {
		t.Fatal("a float64 argument was taken")
	}
	if _, _, err := Marshal(1, 0, strings.Repeat("x", 5000)); err == nil {
		t.Fatal("a request past libwayland's limit was taken")
	}
}

// fakeServer is the other end of a connection, reading its requests and writing events.
type fakeServer struct {
	t *testing.T
	c *net.UnixConn
}

func pair(t *testing.T) (*Conn, *fakeServer) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	conn := func(fd int) *net.UnixConn {
		f := os.NewFile(uintptr(fd), "")
		defer f.Close()
		c, err := net.FileConn(f)
		if err != nil {
			t.Fatal(err)
		}
		return c.(*net.UnixConn)
	}
	w := New(conn(fds[0]))
	s := &fakeServer{t, conn(fds[1])}
	t.Cleanup(func() { w.Close(); s.c.Close() })
	return w, s
}

// request reads one request, and the fds that came with it.
func (s *fakeServer) request() (id uint32, op uint16, args *Event, fds []int) {
	s.t.Helper()
	b := make([]byte, 4096)
	oob := make([]byte, syscall.CmsgSpace(4))
	s.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, oobn, _, _, err := s.c.ReadMsgUnix(b[:8], oob)
	if err != nil || n != 8 {
		s.t.Fatalf("reading a request: %v", err)
	}
	if oobn > 0 {
		msgs, _ := syscall.ParseSocketControlMessage(oob[:oobn])
		fds, _ = syscall.ParseUnixRights(&msgs[0])
	}
	word := binary.LittleEndian.Uint32(b[4:])
	size := int(word >> 16)
	if _, err := s.c.Read(b[8:size]); size > 8 && err != nil {
		s.t.Fatal(err)
	}
	return binary.LittleEndian.Uint32(b), uint16(word), NewEvent(b[8:size]), fds
}

func (s *fakeServer) event(id uint32, op uint16, args ...any) {
	s.t.Helper()
	b, _, err := Marshal(id, op, args...)
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.c.Write(b); err != nil {
		s.t.Fatal(err)
	}
}

// A round trip waits for the compositor's done; an id the compositor deletes is given to the next object; events go to
// their object's handler, a message split over reads included.
func TestRoundtripEventsAndIDs(t *testing.T) {
	w, s := pair(t)
	got := make(chan string, 4)
	obj, _ := w.Create(func(op uint16, e *Event) { got <- e.String() }, 9, 0, NewObject)
	if obj != 2 {
		t.Fatalf("the first object is %d", obj)
	}
	done := make(chan error)
	if id, op, args, _ := s.request(); id != 9 || op != 0 || args.Uint() != obj {
		t.Fatalf("the request making it is %d.%d", id, op)
	}
	go func() { done <- w.Roundtrip(context.Background()) }()
	id, op, args, _ := s.request()
	if id != Display || op != 0 {
		t.Fatalf("sync is %d.%d", id, op)
	}
	cb := args.Uint()
	// An event for obj, its bytes in two writes.
	b, _, _ := Marshal(obj, 0, "split")
	s.c.Write(b[:6])
	time.Sleep(20 * time.Millisecond)
	s.c.Write(b[6:])
	s.event(cb, 0, uint32(1))
	s.event(Display, 1, cb)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if v := <-got; v != "split" {
		t.Fatalf("obj got %q", v)
	}
	// delete_id comes after done, so the id is given again by the next object once a second round trip is through.
	go func() { done <- w.Roundtrip(context.Background()) }()
	_, _, args, _ = s.request()
	cb2 := args.Uint()
	s.event(cb2, 0, uint32(2))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if again, _ := w.Create(nil, 9, 0, NewObject); cb2 != cb && again != cb {
		t.Fatalf("the deleted id %d was not used again", cb)
	}
}

// An fd sent with a request reaches the compositor, as a buffer's memory does.
func TestAnFDIsPassed(t *testing.T) {
	w, s := pair(t)
	fd, err := unix.MemfdCreate("test", unix.MFD_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	unix.Write(fd, []byte("pixels"))
	if err := w.Send(5, 0, uint32(9), FD(fd), int32(6)); err != nil {
		t.Fatal(err)
	}
	_, _, args, fds := s.request()
	if len(fds) != 1 || args.Uint() != 9 || args.Int() != 6 {
		t.Fatalf("fds %v", fds)
	}
	defer unix.Close(fds[0])
	b := make([]byte, 6)
	if n, err := unix.Pread(fds[0], b, 0); err != nil || string(b[:n]) != "pixels" {
		t.Fatalf("read %q (%v)", b[:n], err)
	}
}

// The compositor's error ends the connection, saying why, and a request after fails.
func TestTheCompositorsErrorEndsIt(t *testing.T) {
	w, s := pair(t)
	s.event(Display, 0, uint32(3), uint32(1), "bad buffer")
	select {
	case <-w.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the connection lasted")
	}
	if err := w.Err(); err == nil || !strings.Contains(err.Error(), "bad buffer") {
		t.Fatalf("err %v", err)
	}
	if err := w.Send(2, 0); err == nil {
		t.Fatal("a request after the end was sent")
	}
}

// A socket served by this process's own user is taken (another user's, refused, needs a second user to test).
func TestDialTakesOnesOwnUser(t *testing.T) {
	path := t.TempDir() + "/wayland-test"
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			defer c.Close()
			time.Sleep(time.Second)
		}
	}()
	w, err := Dial(path)
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
}
