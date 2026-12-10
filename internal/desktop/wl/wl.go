//go:build linux

// Package wl is a Wayland client's wire, and no more: a connection to a compositor, objects on it, requests sent and
// events handed to each object's handler. What the interfaces mean is the caller's: the desktop's Wayland provider
// speaks the few it needs over it.
// shortcut: hand-written for the dozen interfaces internal/desktop uses; a client generated from the protocols' XML
// is the way once many more are needed.
package wl

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"slices"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

// Handler takes an object's events: the event's opcode and its arguments. It runs on the connection's reader, so it
// must not wait for another event.
type Handler func(op uint16, e *Event)

// Fixed is a wl_fixed_t argument: a number in 24.8 fixed point.
type Fixed float64

// FD is a file descriptor argument, sent with the request; the caller keeps its own and closes it.
type FD int

// Conn is a connection to a Wayland compositor. Requests may be sent from any goroutine; events are read on one
// goroutine of its own, which calls the handlers.
type Conn struct {
	c *net.UnixConn

	wmu sync.Mutex

	mu      sync.Mutex
	objects map[uint32]Handler
	next    uint32
	free    []uint32
	err     error
	done    chan struct{}
}

// Display is the wl_display, the object every connection starts with.
const Display = 1

// Dial connects to the Wayland socket at path, which must be served by this process's own user: a compositor run by
// another (root's, or another person's) is refused, as reaching it would show and drive their session.
func Dial(path string) (*Conn, error) {
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := sameUser(c, path); err != nil {
		c.Close()
		return nil, err
	}
	return New(c), nil
}

// sameUser refuses a peer run by a user other than this process's.
func sameUser(c *net.UnixConn, path string) error {
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) { cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) }); err != nil {
		return err
	}
	if cerr != nil {
		return cerr
	}
	if int(cred.Uid) != os.Geteuid() {
		return fmt.Errorf("the Wayland compositor at %s runs as user %d, not as this one (%d): inaba shows only its own user's session", path, cred.Uid, os.Geteuid())
	}
	return nil
}

// New speaks Wayland over c, which it then owns.
func New(c *net.UnixConn) *Conn {
	w := &Conn{c: c, objects: map[uint32]Handler{}, next: 2, done: make(chan struct{})}
	w.objects[Display] = w.display
	go w.read()
	return w
}

// Done is closed once the connection has ended; Err then says why.
func (w *Conn) Done() <-chan struct{} { return w.done }

// Err is why the connection ended, or nil while it lasts.
func (w *Conn) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

// Close ends the connection.
func (w *Conn) Close() error {
	w.fail(net.ErrClosed)
	return nil
}

func (w *Conn) fail(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return
	}
	w.err = err
	w.c.Close()
	close(w.done)
}

// newID is an id for a new object whose events h takes (nil drops them).
func (w *Conn) newID(h Handler) uint32 {
	w.mu.Lock()
	defer w.mu.Unlock()
	var id uint32
	// An id the compositor gave back is used again, as libwayland does: the compositor keeps a table up to the
	// highest id, which ids made forever by a capture's frames would grow forever.
	if n := len(w.free); n > 0 {
		id, w.free = w.free[n-1], w.free[:n-1]
	} else {
		id = w.next
		w.next++
	}
	if h == nil {
		h = func(uint16, *Event) {}
	}
	w.objects[id] = h
	return id
}

// NewObject stands, in the arguments of a request sent with Create, for the new object's id.
var NewObject = newObject{}

type newObject struct{}

// Create sends a request that makes an object: args hold NewObject, sent as the id it is given; h takes the object's
// events (nil drops them). The id is given and sent in one go, as a compositor takes new ids only in the order they
// were given.
func (w *Conn) Create(h Handler, id uint32, op uint16, args ...any) (uint32, error) {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	nid := w.newID(h)
	args = slices.Clone(args)
	for i, a := range args {
		if a == NewObject {
			args[i] = nid
		}
	}
	return nid, w.send(id, op, args...)
}

// Send sends a request: object id's opcode op with args, each a uint32 (uint or object), int32, Fixed, string, []byte
// (array) or FD. A request that makes an object is sent with Create.
func (w *Conn) Send(id uint32, op uint16, args ...any) error {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	return w.send(id, op, args...)
}

func (w *Conn) send(id uint32, op uint16, args ...any) error {
	msg, fds, err := Marshal(id, op, args...)
	if err != nil {
		return err
	}
	if err := w.Err(); err != nil {
		return err
	}
	var oob []byte
	if len(fds) > 0 {
		oob = syscall.UnixRights(fds...)
	}
	if _, _, err := w.c.WriteMsgUnix(msg, oob, nil); err != nil {
		w.fail(err)
		return err
	}
	return nil
}

// Marshal is a request's bytes on the wire, and the fds sent with it.
func Marshal(id uint32, op uint16, args ...any) ([]byte, []int, error) {
	b := make([]byte, 8, 64)
	var fds []int
	for _, a := range args {
		switch v := a.(type) {
		case uint32:
			b = binary.LittleEndian.AppendUint32(b, v)
		case int32:
			b = binary.LittleEndian.AppendUint32(b, uint32(v))
		case Fixed:
			b = binary.LittleEndian.AppendUint32(b, uint32(int32(math.Round(float64(v)*256))))
		case string:
			b = binary.LittleEndian.AppendUint32(b, uint32(len(v)+1))
			b = pad(append(append(b, v...), 0))
		case []byte:
			b = binary.LittleEndian.AppendUint32(b, uint32(len(v)))
			b = pad(append(b, v...))
		case FD:
			fds = append(fds, int(v))
		default:
			return nil, nil, fmt.Errorf("wl: an argument of type %T", a)
		}
	}
	if len(b) > 4096 {
		// libwayland's own limit for a message.
		return nil, nil, errors.New("wl: a request longer than 4096 bytes")
	}
	binary.LittleEndian.PutUint32(b, id)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b))<<16|uint32(op))
	return b, fds, nil
}

func pad(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// Event is an event's arguments, read in order. Reading past its end gives zeros, and Err says so.
type Event struct {
	data []byte
	err  error
}

// NewEvent is an event of the arguments in data, as they came on the wire after its header.
func NewEvent(data []byte) *Event { return &Event{data: data} }

func (e *Event) word() uint32 {
	if len(e.data) < 4 {
		e.err = errors.New("wl: an event shorter than its arguments")
		return 0
	}
	v := binary.LittleEndian.Uint32(e.data)
	e.data = e.data[4:]
	return v
}

// Uint is a uint, object or new_id argument.
func (e *Event) Uint() uint32 { return e.word() }

// Int is an int argument.
func (e *Event) Int() int32 { return int32(e.word()) }

// Fixed is a 24.8 fixed-point argument.
func (e *Event) Fixed() float64 { return float64(int32(e.word())) / 256 }

// Array is an array argument, which is the event's memory: good only until the handler returns.
func (e *Event) Array() []byte {
	n := int(e.word())
	if n > len(e.data) {
		e.err = errors.New("wl: an array longer than its event")
		return nil
	}
	v := e.data[:n]
	e.data = e.data[min(len(e.data), (n+3)&^3):]
	return v
}

// String is a string argument.
func (e *Event) String() string {
	b := e.Array()
	if len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	return string(b)
}

// Err is set once an argument was read that the event does not have.
func (e *Event) Err() error { return e.err }

// wl_display's events: error and delete_id.
func (w *Conn) display(op uint16, e *Event) {
	switch op {
	case 0:
		obj, code, msg := e.Uint(), e.Uint(), e.String()
		w.fail(fmt.Errorf("the Wayland compositor ended the connection: object %d, error %d: %s", obj, code, msg))
	case 1:
		id := e.Uint()
		w.mu.Lock()
		if _, ok := w.objects[id]; ok {
			delete(w.objects, id)
			w.free = append(w.free, id)
		}
		w.mu.Unlock()
	}
}

func (w *Conn) read() {
	var buf []byte
	chunk := make([]byte, 1<<16)
	oob := make([]byte, syscall.CmsgSpace(4*28))
	for {
		n, oobn, _, _, err := w.c.ReadMsgUnix(chunk, oob)
		if oobn > 0 {
			closeRights(oob[:oobn])
		}
		if err != nil {
			w.fail(err)
			return
		}
		if n == 0 {
			w.fail(errors.New("the Wayland compositor closed the connection"))
			return
		}
		buf = append(buf, chunk[:n]...)
		for len(buf) >= 8 {
			id := binary.LittleEndian.Uint32(buf)
			word := binary.LittleEndian.Uint32(buf[4:])
			size, op := int(word>>16), uint16(word)
			if size < 8 || size%4 != 0 {
				w.fail(fmt.Errorf("wl: a message of %d bytes", size))
				return
			}
			if len(buf) < size {
				break
			}
			w.mu.Lock()
			h := w.objects[id]
			w.mu.Unlock()
			if h != nil {
				h(op, NewEvent(buf[8:size]))
			}
			buf = buf[size:]
		}
		if len(buf) == 0 {
			buf = buf[:0:0]
		}
	}
}

// closeRights closes the fds that came with a read: no event this package's users ask for carries one (a
// wl_keyboard's keymap would), so any that come are closed rather than leaked.
func closeRights(oob []byte) {
	msgs, err := syscall.ParseSocketControlMessage(oob)
	if err != nil {
		return
	}
	for _, m := range msgs {
		if fds, err := syscall.ParseUnixRights(&m); err == nil {
			for _, fd := range fds {
				syscall.Close(fd)
			}
		}
	}
}

// Roundtrip waits until the compositor has handled every request sent before it, and so has sent the events they
// cause.
func (w *Conn) Roundtrip(ctx context.Context) error {
	done := make(chan struct{})
	if _, err := w.Create(func(op uint16, _ *Event) {
		if op == 0 {
			close(done)
		}
	}, Display, 0, NewObject); err != nil {
		return err
	}
	select {
	case <-done:
		return nil
	case <-w.done:
		return w.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}
