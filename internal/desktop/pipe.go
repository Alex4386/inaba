package desktop

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// The wire between the host and inaba-desktop-helper's agent, the desktop of the console session
// served as SYSTEM. Each side first sends a hello line, "inaba-desktop-helper <protocol> <build>",
// the host's first (a pipe's server can only check who the client is once it has read from it);
// then messages, each [u32 length][u8 kind][u64 id][i32 op][body], little-endian, length
// counting what follows it. A call's body is the op's request as Remote sends it, an ok's its
// answer, an err's the reason in text, a frame's a DesktopFrame. Over a Unix socket (the Linux
// helper's) a BGRA frame's pixels cross in a sealed memfd passed with its message (kindShm), its
// DesktopFrame without data; over Windows' pipe they cross in the message.
// shortcut: on Windows frames cross as raw BGRA (8 MB at 1080p); a shared section is the way once that is too slow.

// PipeProtocol is the wire's version; it only gains ops, as Remote's fallbacks expect.
const PipeProtocol = 1

const (
	kindCall  byte = 1
	kindOK    byte = 2
	kindErr   byte = 3
	kindFrame byte = 4
	// kindShm is a frame whose BGRA pixels, stride × height bytes, are in the memfd sent with it.
	kindShm byte = 5
)

const (
	hello = "inaba-desktop-helper"
	// headerSize is what follows the length before the body.
	headerSize = 1 + 8 + 4
	// maxCall is the most the agent reads of one message: calls are small, and it runs as SYSTEM.
	maxCall = 1 << 20
	// maxAnswer is the most the host reads: a BGRA frame of an 8K display, with room.
	maxAnswer = 1 << 28
)

// WriteHello sends this side's hello line.
func WriteHello(w io.Writer, build string) error {
	_, err := fmt.Fprintf(w, "%s %d %s\n", hello, PipeProtocol, strings.Join(strings.Fields(build), "_"))
	return err
}

// ReadHello reads the other side's hello line: its protocol and build.
func ReadHello(r io.Reader) (protocol int, build string, err error) {
	var line []byte
	b := make([]byte, 1)
	// Byte by byte, so nothing after the line is read ahead.
	for len(line) < 256 {
		if _, err := io.ReadFull(r, b); err != nil {
			return 0, "", err
		}
		if b[0] == '\n' {
			f := strings.Fields(string(line))
			if len(f) != 3 || f[0] != hello {
				return 0, "", errors.New("not the desktop helper's pipe")
			}
			p, err := strconv.Atoi(f[1])
			if err != nil || p < 1 {
				return 0, "", errors.New("not the desktop helper's pipe")
			}
			return p, f[2], nil
		}
		line = append(line, b[0])
	}
	return 0, "", errors.New("not the desktop helper's pipe")
}

// wire writes messages, one at a time.
type wire struct {
	mu sync.Mutex
	w  io.Writer
}

func (w *wire) send(kind byte, id uint64, op int32, body []byte) error {
	var h [4 + headerSize]byte
	binary.LittleEndian.PutUint32(h[0:], uint32(headerSize+len(body)))
	h[4] = kind
	binary.LittleEndian.PutUint64(h[5:], id)
	binary.LittleEndian.PutUint32(h[13:], uint32(op))
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := w.w.Write(h[:]); err != nil {
		return err
	}
	_, err := w.w.Write(body)
	return err
}

// sendFrame sends a frame: its pixels in shared memory where the wire takes fds, else in the message.
func (w *wire) sendFrame(f *Frame) {
	m := &inabav1.DesktopFrame{DisplayId: f.DisplayID, Width: uint32(f.Width), Height: uint32(f.Height), Stride: uint32(f.Stride), Format: f.Format, TimestampNs: f.TimestampNS, Cursor: f.Cursor}
	size := f.Stride * f.Height
	if c := fdConn(w.w); c != nil && f.Format == inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA && len(f.Data) > 0 && size >= len(f.Data) {
		if fd, err := frameMemfd(f.Data, size); err == nil {
			defer closeFd(fd)
			b, err := proto.Marshal(m)
			if err != nil {
				return
			}
			var h [4 + headerSize]byte
			binary.LittleEndian.PutUint32(h[0:], uint32(headerSize+len(b)))
			h[4] = kindShm
			w.mu.Lock()
			defer w.mu.Unlock()
			_ = sendFd(c, append(h[:], b...), fd)
			return
		}
	}
	m.Data = f.Data
	if b, err := proto.Marshal(m); err == nil {
		_ = w.send(kindFrame, 0, 0, b)
	}
}

// answer sends a call's answer: res, or err.
func (w *wire) answer(id uint64, res proto.Message, err error) {
	if err != nil {
		_ = w.send(kindErr, id, 0, []byte(err.Error()))
		return
	}
	var body []byte
	if res != nil {
		if body, err = proto.Marshal(res); err != nil {
			_ = w.send(kindErr, id, 0, []byte(err.Error()))
			return
		}
	}
	_ = w.send(kindOK, id, 0, body)
}

func readMessage(r io.Reader, most int) (kind byte, id uint64, op int32, body []byte, err error) {
	var n [4]byte
	if _, err = io.ReadFull(r, n[:]); err != nil {
		return
	}
	size := int(binary.LittleEndian.Uint32(n[:]))
	if size < headerSize || size > most {
		return 0, 0, 0, nil, fmt.Errorf("a message of %d bytes, which the desktop helper's wire does not take", size)
	}
	msg := make([]byte, size)
	if _, err = io.ReadFull(r, msg); err != nil {
		return
	}
	return msg[0], binary.LittleEndian.Uint64(msg[1:]), int32(binary.LittleEndian.Uint32(msg[9:])), msg[headerSize:], nil
}

// DialRemote is the host's side of the wire, its hello sent and the agent's read: a Remote whose
// calls go over rw, the agent's build, and what is sent why once the wire breaks.
func DialRemote(rw io.ReadWriter, build string) (*Remote, string, <-chan error, error) {
	if err := WriteHello(rw, build); err != nil {
		return nil, "", nil, err
	}
	// Over a socket, the fds that come with frames are kept as they come.
	var rd io.Reader = rw
	fds := &fdReader{}
	if c := fdConn(rw); c != nil {
		fds.c = c
		rd = fds
	}
	_, theirs, err := ReadHello(rd)
	if err != nil {
		fds.close()
		return nil, "", nil, err
	}
	w := &wire{w: rw}
	r := &Remote{}
	r.Call = func(id uint64, op int32, req []byte) {
		if err := w.send(kindCall, id, op, req); err != nil {
			r.Reply(id, nil, "the desktop helper is not reachable: "+err.Error())
		}
	}
	done := make(chan error, 1)
	go func() {
		defer fds.close()
		for {
			kind, id, _, body, err := readMessage(rd, maxAnswer)
			if err != nil {
				r.fail("the desktop helper went away: " + err.Error())
				done <- err
				return
			}
			switch kind {
			case kindOK:
				r.Reply(id, body, "")
			case kindErr:
				r.Reply(id, nil, string(body))
			case kindFrame:
				f := &inabav1.DesktopFrame{}
				if proto.Unmarshal(body, f) == nil {
					r.Frame(&Frame{DisplayID: f.DisplayId, Width: int(f.Width), Height: int(f.Height), Stride: int(f.Stride), Format: f.Format, Data: f.Data, TimestampNS: f.TimestampNs, Cursor: f.Cursor})
				}
			case kindShm:
				fd := fds.next()
				f := &inabav1.DesktopFrame{}
				if fd < 0 || proto.Unmarshal(body, f) != nil {
					closeFd(fd)
					continue
				}
				// The pixels are the frame's only while it is handed on, as Frame.Data may be.
				if m, err := mapFrame(fd, int(f.Stride)*int(f.Height)); err == nil {
					r.Frame(&Frame{DisplayID: f.DisplayId, Width: int(f.Width), Height: int(f.Height), Stride: int(f.Stride), Format: f.Format, Data: m, TimestampNS: f.TimestampNs, Cursor: f.Cursor})
					unmapFrame(m)
				}
				closeFd(fd)
			}
		}
	}()
	return r, theirs, done, nil
}

// ServeRemote is the agent's side of the wire, the hellos done: it answers the host's calls with d
// until rw ends, then lets go of what the host left held. sas, if set, is called for Ctrl+Alt+Del
// in place of typing it, which Windows ignores from a program.
func ServeRemote(rw io.ReadWriter, d Desktop, sas func() error) error {
	w := &wire{w: rw}
	life, end := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var keys pressed
	defer func() {
		end()
		wg.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, in := range keys.release() {
			_ = d.Input(ctx, in)
		}
	}()
	var mu sync.Mutex
	type capture struct{ stop context.CancelFunc }
	captures := map[uint32]*capture{}
	for {
		kind, id, op, body, err := readMessage(rw, maxCall)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if kind != kindCall {
			return fmt.Errorf("a message of kind %d where calls come", kind)
		}
		switch op {
		case OpInput:
			// In order, as typed: inputs are not raced against each other.
			in := &inabav1.DesktopInput{}
			if err := proto.Unmarshal(body, in); err != nil {
				w.answer(id, nil, err)
				continue
			}
			if sas != nil && isSAS(keys.keys, in) {
				w.answer(id, nil, sas())
				continue
			}
			keys.note(in)
			w.answer(id, nil, d.Input(life, in))
		case OpCaptureStart:
			req := &inabav1.DesktopCaptureStart{}
			if err := proto.Unmarshal(body, req); err != nil {
				w.answer(id, nil, err)
				continue
			}
			mu.Lock()
			if captures[req.DisplayId] != nil {
				mu.Unlock()
				w.answer(id, nil, fmt.Errorf("display %d is being captured already", req.DisplayId))
				continue
			}
			ctx, stop := context.WithCancel(life)
			c := &capture{stop: stop}
			captures[req.DisplayId] = c
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				// Started once a frame came; a capture that fails before then fails the call.
				var once sync.Once
				started := func(err error) { once.Do(func() { w.answer(id, nil, err) }) }
				err := d.Capture(ctx, req, func(f *Frame) {
					started(nil)
					w.sendFrame(f)
				})
				started(err)
				mu.Lock()
				if captures[req.DisplayId] == c {
					delete(captures, req.DisplayId)
				}
				mu.Unlock()
				stop()
			}()
		case OpCaptureStop:
			req := &inabav1.DesktopCaptureStop{}
			if err := proto.Unmarshal(body, req); err != nil {
				w.answer(id, nil, err)
				continue
			}
			mu.Lock()
			if c := captures[req.DisplayId]; c != nil {
				delete(captures, req.DisplayId)
				c.stop()
			}
			mu.Unlock()
			w.answer(id, nil, nil)
		case OpDisplays, OpPermissions, OpScreenshot, OpPointer, OpShare:
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := serveCall(life, d, op, body)
				w.answer(id, res, err)
			}()
		default:
			w.answer(id, nil, fmt.Errorf("the desktop helper does not know call %d: update it", op))
		}
	}
}

// serveCall answers a call that only asks.
func serveCall(ctx context.Context, d Desktop, op int32, body []byte) (proto.Message, error) {
	switch op {
	case OpDisplays:
		ds, err := d.Displays(ctx)
		return &inabav1.DesktopDisplays{Displays: ds}, err
	case OpPermissions:
		return d.Permissions(ctx)
	case OpScreenshot:
		req := &inabav1.DesktopScreenshot{}
		if err := proto.Unmarshal(body, req); err != nil {
			return nil, err
		}
		f, err := d.Screenshot(ctx, req)
		if err != nil {
			return nil, err
		}
		return &inabav1.DesktopFrame{DisplayId: f.DisplayID, Width: uint32(f.Width), Height: uint32(f.Height), Stride: uint32(f.Stride), Format: f.Format, Data: f.Data, TimestampNs: f.TimestampNS}, nil
	case OpShare:
		sh, ok := d.(Sharer)
		if !ok {
			return nil, errors.New("this desktop is shared without asking")
		}
		return nil, sh.Share(ctx)
	}
	req := &inabav1.DesktopPointer{}
	if err := proto.Unmarshal(body, req); err != nil {
		return nil, err
	}
	p, ok := d.(Pointer)
	if !ok {
		return nil, errors.New("this desktop does not tell where the pointer is")
	}
	x, y, err := p.Pointer(ctx, req.DisplayId)
	return &inabav1.DesktopPointer{DisplayId: req.DisplayId, X: x, Y: y}, err
}

// pressed is what the host holds down on the agent's desktop: keys and modifiers by keyName, each
// with the name it was pressed by, and buttons.
type pressed struct {
	keys    map[string]string
	buttons map[inabav1.DesktopButton]bool
	display uint32
}

// keyName is a key or modifier's name, the same for each of its spellings.
func keyName(k string) string {
	switch k = strings.ToLower(k); k {
	case "ctrl":
		return "control"
	case "option":
		return "alt"
	case "command", "cmd", "win":
		return "meta"
	case "del":
		return "delete"
	}
	return k
}

func (p *pressed) note(in *inabav1.DesktopInput) {
	if p.keys == nil {
		p.keys, p.buttons = map[string]string{}, map[inabav1.DesktopButton]bool{}
	}
	p.display = in.DisplayId
	switch e := in.Event.(type) {
	case *inabav1.DesktopInput_Key:
		down := e.Key.Action == inabav1.DesktopKey_ACTION_DOWN
		if e.Key.Action == inabav1.DesktopKey_ACTION_PRESS {
			return
		}
		for _, k := range append([]string{e.Key.Key}, e.Key.Modifiers...) {
			if down {
				p.keys[keyName(k)] = k
			} else {
				delete(p.keys, keyName(k))
			}
		}
	case *inabav1.DesktopInput_Click:
		switch e.Click.Action {
		case inabav1.DesktopKey_ACTION_DOWN:
			p.buttons[e.Click.Button] = true
		case inabav1.DesktopKey_ACTION_UP:
			delete(p.buttons, e.Click.Button)
		}
	}
}

// release is the inputs that let go of everything held.
func (p *pressed) release() []*inabav1.DesktopInput {
	var out []*inabav1.DesktopInput
	for _, k := range p.keys {
		out = append(out, &inabav1.DesktopInput{DisplayId: p.display, Event: &inabav1.DesktopInput_Key{Key: &inabav1.DesktopKey{Key: k, Action: inabav1.DesktopKey_ACTION_UP}}})
	}
	for b := range p.buttons {
		out = append(out, &inabav1.DesktopInput{DisplayId: p.display, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{Button: b, Action: inabav1.DesktopKey_ACTION_UP}}})
	}
	p.keys, p.buttons = nil, nil
	return out
}

// isSAS is whether in is Ctrl+Alt+Del: Delete pressed with Control and Alt, given with it or held
// from before, as Chrome Remote Desktop tells it.
func isSAS(held map[string]string, in *inabav1.DesktopInput) bool {
	k := in.GetKey()
	if k == nil || keyName(k.Key) != "delete" || k.Action == inabav1.DesktopKey_ACTION_UP {
		return false
	}
	with := map[string]bool{}
	for _, m := range k.Modifiers {
		with[keyName(m)] = true
	}
	return (with["control"] || held["control"] != "") && (with["alt"] || held["alt"] != "")
}
