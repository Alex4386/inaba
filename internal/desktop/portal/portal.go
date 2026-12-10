//go:build linux && !android

// Package portal is the desktop of a Wayland session that shares its screen only through its screen-sharing portal
// (GNOME, KDE, COSMIC): xdg-desktop-portal's RemoteDesktop and ScreenCast, which ask the person at the machine once,
// or, when the host opts into it, GNOME's own org.gnome.Mutter.RemoteDesktop and ScreenCast, which ask no one.
// inaba-desktop-helper serves it to the host; frames come from PipeWire through the Stream it is given, so this package
// needs no C library itself.
//
// Only a person's action in inaba (opening or driving the desktop in a client, which the host passes on as Share)
// starts the portal's session, and with it the system's dialog: an agent's call before then fails, saying the desktop
// has to be shared at the machine first. Displays and Permissions never start it: the displays are the session's
// outputs, which any program of the session may read.
package portal

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"strings"
	"sync"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/desktop/spa"
)

// Options are how the desktop is shared.
type Options struct {
	// Grant is the file the person at the machine's answer is kept in (grant.go); "" keeps none.
	Grant string
	// Mutter shares through GNOME's own API, without the system's dialog, as the host's settings opted into.
	Mutter bool
	// VirtualWidth and VirtualHeight are the size of the monitor made, with Mutter, for a GNOME session that has none
	// (started headless).
	VirtualWidth, VirtualHeight int
	// Stream hands each buffer of a PipeWire stream to each until ctx ends or the stream does
	// (internal/desktophelper/pipewire.Stream).
	Stream func(ctx context.Context, req spa.Stream, each func(*spa.Buffer)) error
}

// backend is what shares the screen: the portal's, or Mutter's own.
type backend interface {
	// available says why it cannot share, or nil; it asks no one.
	available(ctx context.Context) error
	// start shares the screen, with the token of an earlier grant; it returns errRefused when the person at the
	// machine said no.
	start(ctx context.Context, token string, outs []desk.Output) (*session, error)
	// asks is whether starting asks the person at the machine.
	asks() bool
}

// session is the screen shared.
type session struct {
	streams []*stream
	// token shares it again without asking, once this one ends.
	token string
	// fd is the PipeWire remote the streams are on: the portal's, or -1 for the user's own.
	fd int
	// metadata is whether the pointer comes apart, in SPA_META_Cursor, rather than drawn in.
	metadata bool
	// closed is closed once the session ends: stopped at the machine, or its connection gone.
	closed <-chan struct{}
	input  input
	close  func()
}

// stream is one display shared: its PipeWire node and its place in the layout's points.
type stream struct {
	node uint32
	// display is the display it shows; out is that display as the session's outputs told it.
	display uint32
	out     desk.Output
	// path names it to Mutter's input calls.
	path string
	// width and height ask for a size, for a virtual monitor.
	width, height int
}

// input drives the session, in a stream's points.
type input interface {
	motion(st *stream, x, y float64) error
	button(code uint32, down bool) error
	axis(horizontal bool, steps int32) error
	keysym(sym uint32, down bool) error
}

// errRefused is the person at the machine saying no.
var errRefused = errors.New("refused at the machine")

// errDismissed is the dialog closed without an answer (the portal's response 2).
var errDismissed = errors.New("the screen-sharing portal ended the request (the dialog was closed, or the screen is locked)")

type state int

const (
	idle state = iota
	asking
	shared
	refused
	locked
)

// askAgain is how soon after a refusal, a dismissed dialog or a stop at the machine a person opening the desktop asks
// again: never sooner, so a viewer trying again by itself does not put the dialog up again and again.
const askAgain = time.Minute

// waitTimeout is how long a call waits for the person at the machine to answer, under the wire's 30 s.
var waitTimeout = 25 * time.Second

// Desktop is the session's desktop, shared through its portal.
type Desktop struct {
	opt     Options
	b       backend
	outputs func(context.Context) ([]desk.Output, error)
	locked  func(context.Context) bool

	mu      sync.Mutex
	state   state
	note    string
	s       *session
	changed chan struct{}
	// refusedAt is when the person at the machine last said no, closed the dialog or stopped sharing; zero once shared.
	refusedAt time.Time
	// reask is set once a display not shared was asked for: the next Share asks for all of them again.
	reask bool
	// at is where the pointer was last seen or put, by display.
	at map[uint32][2]float64
}

// New is the session's desktop.
func New(opt Options) *Desktop {
	var b backend = &xdp{}
	if opt.Mutter {
		b = &mutter{width: opt.VirtualWidth, height: opt.VirtualHeight}
	}
	return newDesktop(opt, b, desk.Outputs, screenLocked)
}

func newDesktop(opt Options, b backend, outputs func(context.Context) ([]desk.Output, error), locked func(context.Context) bool) *Desktop {
	d := &Desktop{opt: opt, b: b, outputs: outputs, locked: locked, changed: make(chan struct{}), at: map[uint32][2]float64{}}
	if g := loadGrant(opt.Grant); g.Token == "" && !g.RefusedAt.IsZero() {
		d.state, d.refusedAt = refused, g.RefusedAt
	}
	return d
}

// set changes the state, telling those waiting; d.mu is held.
func (d *Desktop) set(st state, note string) {
	d.state, d.note = st, note
	close(d.changed)
	d.changed = make(chan struct{})
}

// system is the desktop's name, as the person at the machine knows it.
func system() string {
	if name, _, _ := strings.Cut(os.Getenv("XDG_CURRENT_DESKTOP"), ":"); name != "" {
		return name
	}
	return "the system"
}

// The hints, which the host's permissions carry to every client.
func notShared() string {
	return "The desktop has to be shared at the machine first: open it in inaba, and " + system() + " asks the person there once."
}

func waiting() string {
	return "Waiting at the machine: " + system() + " asks whether to share this screen and allow control. Someone there answers once; inaba keeps the grant."
}

const (
	refusedNote = "Sharing was refused at the machine; opening the desktop in inaba asks again."
	lockedNote  = "The screen is locked: unlock it at the machine, then open the desktop in inaba again."
	stoppedNote = "Sharing was stopped at the machine; opening the desktop in inaba asks again."
)

// Share is a person in inaba asking for the screen: it starts the session, the system asking the person at the
// machine, unless it is shared or being asked for already. After a refusal, a dismissed dialog or a stop at the machine
// it asks again only once askAgain passed.
func (d *Desktop) Share(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch d.state {
	case asking:
		return nil
	case shared:
		if !d.reask {
			return nil
		}
		// A display was asked for that is not shared: the person at the machine picks again, from no grant.
		d.s.close()
		d.s = nil
		_ = grant{}.save(d.opt.Grant)
	default:
		if time.Since(d.refusedAt) < askAgain {
			return errors.New(d.hintLocked())
		}
	}
	d.reask = false
	d.set(asking, "")
	go d.start()
	return nil
}

// start shares the screen, as Share or (with Mutter, which asks no one) the first call that needs it asked.
func (d *Desktop) start() {
	// The person at the machine may take minutes to answer.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	// GNOME's portal refuses while the screen is locked, and throws the grant away doing so.
	if d.b.asks() && d.locked(ctx) {
		d.mu.Lock()
		d.set(locked, lockedNote)
		d.mu.Unlock()
		return
	}
	g := loadGrant(d.opt.Grant)
	outs, _ := d.outputs(ctx)
	s, err := d.b.start(ctx, g.Token, outs)
	if err == nil {
		// Asked again: a monitor made for the session (Mutter's virtual one) is among them now.
		if again, err := d.outputs(ctx); err == nil && len(again) > 0 {
			outs = again
		}
		match(s.streams, outs)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case errors.Is(err, errRefused):
		d.refusedAt = time.Now()
		_ = grant{RefusedAt: d.refusedAt}.save(d.opt.Grant)
		d.set(refused, refusedNote)
	case errors.Is(err, errDismissed):
		d.refusedAt = time.Now()
		d.set(idle, err.Error())
	case err != nil:
		d.set(idle, err.Error())
	default:
		_ = grant{Token: s.token}.save(d.opt.Grant)
		d.s, d.refusedAt = s, time.Time{}
		d.set(shared, "")
		go d.follow(s)
	}
}

// match tells which display each stream shows: Mutter's by its connector, the portal's by its place and size in the
// layout, which the portal says and the session's outputs say too. A stream no output matches (none could be read) is
// a display of its own, in its points.
func match(streams []*stream, outs []desk.Output) {
	used := map[uint32]bool{}
	for i, st := range streams {
		for _, o := range outs {
			same := st.out.Connector != "" && o.Connector == st.out.Connector ||
				st.out.Connector == "" && o.LX == st.out.LX && o.LY == st.out.LY && o.LW == st.out.LW && o.LH == st.out.LH
			if !used[o.Id] && (same || len(streams) == 1 && len(outs) == 1) {
				st.display, st.out, used[o.Id] = o.Id, o, true
				break
			}
		}
		if st.display == 0 {
			// Above the compositor's names for its outputs, which are small numbers.
			st.display = 0x10000 + uint32(i)
			st.out.DesktopDisplay = &inabav1.DesktopDisplay{Id: st.display, Name: fmt.Sprintf("Display %d", i+1),
				Width: uint32(st.out.LW), Height: uint32(st.out.LH), Scale: 1, X: int32(st.out.LX), Y: int32(st.out.LY), Primary: i == 0}
		}
	}
}

// follow forgets the session once it ends. Stopped at the machine, its grant goes with it: sharing again asks there
// again, and inaba never takes back by itself a screen the person there stopped sharing.
func (d *Desktop) follow(s *session) {
	<-s.closed
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.s != s {
		return
	}
	d.s, d.refusedAt = nil, time.Now()
	_ = grant{RefusedAt: d.refusedAt}.save(d.opt.Grant)
	d.set(idle, stoppedNote)
}

// shared is the session, once shared. A call before then fails, saying so; while the person at the machine is asked,
// it waits a while for the answer. With Mutter, which asks no one, the first call starts it, unless the person at the
// machine stopped it: then only a person's Share starts it again.
func (d *Desktop) shared(ctx context.Context) (*session, error) {
	deadline := time.After(waitTimeout)
	started := false
	for {
		d.mu.Lock()
		if d.state == shared {
			s := d.s
			d.mu.Unlock()
			return s, nil
		}
		if d.state != asking {
			if d.b.asks() || started || !d.refusedAt.IsZero() {
				err := errors.New(d.hintLocked())
				d.mu.Unlock()
				return nil, err
			}
			started = true
			d.set(asking, "")
			go d.start()
		}
		changed := d.changed
		d.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline:
			return nil, errors.New(waiting())
		}
	}
}

// hintLocked is what the state says to do; d.mu is held.
func (d *Desktop) hintLocked() string {
	switch d.state {
	case asking:
		return waiting()
	case refused:
		return refusedNote
	case locked:
		return lockedNote
	case idle:
		if d.note != "" {
			if !d.b.asks() {
				return d.note
			}
			if d.note == stoppedNote {
				return d.note
			}
			return d.note + " " + notShared()
		}
	}
	return notShared()
}

// Displays are the session's outputs, which any of its programs may read: it never starts the session. A GNOME session
// with no monitor shared through Mutter has the virtual one made for it.
func (d *Desktop) Displays(ctx context.Context) ([]*inabav1.DesktopDisplay, error) {
	outs, err := d.outputs(ctx)
	if err != nil || len(outs) == 0 {
		// No output to read: the session's streams, once it is shared. With Mutter, which asks no one, it is started,
		// which makes a monitor for a session that has none.
		d.mu.Lock()
		s := d.s
		d.mu.Unlock()
		if s == nil && !d.b.asks() {
			s, _ = d.shared(ctx)
		}
		if s != nil {
			outs, err = nil, nil
			for _, st := range s.streams {
				outs = append(outs, st.out)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	ds := make([]*inabav1.DesktopDisplay, len(outs))
	for i, o := range outs {
		ds[i] = o.DesktopDisplay
	}
	return ds, nil
}

func (d *Desktop) Permissions(ctx context.Context) (*inabav1.DesktopPermissions, error) {
	if err := d.b.available(ctx); err != nil {
		denied := inabav1.DesktopPermission_DESKTOP_PERMISSION_DENIED
		return &inabav1.DesktopPermissions{Capture: denied, Input: denied, Hint: err.Error()}, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case d.state == shared:
		granted := inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED
		return &inabav1.DesktopPermissions{Capture: granted, Input: granted}, nil
	case d.state == refused:
		denied := inabav1.DesktopPermission_DESKTOP_PERMISSION_DENIED
		return &inabav1.DesktopPermissions{Capture: denied, Input: denied, Hint: refusedNote}, nil
	case !d.b.asks() && d.state == idle && d.note == "":
		// Mutter asks no one: shared as soon as it is used.
		granted := inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED
		return &inabav1.DesktopPermissions{Capture: granted, Input: granted}, nil
	}
	return &inabav1.DesktopPermissions{Hint: d.hintLocked()}, nil
}

// find is the shared stream of a display; a display not shared (one added since the person at the machine picked)
// makes the next Share ask again.
func (d *Desktop) find(s *session, display uint32) (*stream, error) {
	for _, st := range s.streams {
		if st.display == display {
			return st, nil
		}
	}
	if len(s.streams) > 0 && display == 0 {
		return s.streams[0], nil
	}
	d.mu.Lock()
	d.reask = true
	d.mu.Unlock()
	return nil, fmt.Errorf("display %d is not shared: open the desktop in inaba again to ask at the machine for it", display)
}

// Capture hands the display's frames to sink until ctx ends, the stream does, or the session does.
func (d *Desktop) Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*desk.Frame)) error {
	s, err := d.shared(ctx)
	if err != nil {
		return err
	}
	st, err := d.find(s, req.DisplayId)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		select {
		case <-s.closed:
			stop()
		case <-ctx.Done():
		}
	}()
	c := &capture{d: d, st: st, req: req, metadata: s.metadata, sink: sink}
	fps := time.Duration(cmp.Or(req.MaxFps, 30))
	c.every = time.Second / fps
	err = d.opt.Stream(ctx, spa.Stream{Fd: s.fd, Node: st.node, Cursor: s.metadata, Width: st.width, Height: st.height}, c.each)
	c.end()
	select {
	case <-s.closed:
		return errors.New(stoppedNote)
	default:
	}
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// Screenshot is the display's next frame, with the pointer drawn in when the stream says where it is.
func (d *Desktop) Screenshot(ctx context.Context, req *inabav1.DesktopScreenshot) (*desk.Frame, error) {
	s, err := d.shared(ctx)
	if err != nil {
		return nil, err
	}
	st, err := d.find(s, req.DisplayId)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	var got *desk.Frame
	c := &capture{d: d, st: st, req: &inabav1.DesktopCaptureStart{DisplayId: st.display, ShowCursor: true, MaxDimension: req.MaxDimension}, metadata: s.metadata}
	c.sink = func(f *desk.Frame) {
		if got == nil && f.Data != nil {
			got = f
			// Its pixels are PipeWire's only during the call.
			got.Data = append([]byte(nil), f.Data...)
			stop()
		}
	}
	err = d.opt.Stream(ctx, spa.Stream{Fd: s.fd, Node: st.node, Cursor: s.metadata, Width: st.width, Height: st.height}, c.each)
	if got != nil {
		return got, nil
	}
	return nil, cmp.Or(err, errors.New("the screen sent no picture"))
}

// Pointer is where the pointer was last seen on the display, or put there by inaba.
func (d *Desktop) Pointer(_ context.Context, display uint32) (float64, float64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p, ok := d.at[display]; ok {
		return p[0], p[1], nil
	}
	return 0, 0, errors.New("the screen does not say where the pointer is until it is watched or moved by inaba")
}

func (d *Desktop) Input(ctx context.Context, in *inabav1.DesktopInput) error {
	s, err := d.shared(ctx)
	if err != nil {
		return err
	}
	return desk.Drive(driver{d, s}, in)
}

// driver is input in displays' pixels, put into the session's streams' points.
type driver struct {
	d *Desktop
	s *session
}

func (v driver) Move(display uint32, x, y float64) error {
	st, err := v.d.find(v.s, display)
	if err != nil {
		return err
	}
	w, h := int(st.out.Width), int(st.out.Height)
	x, y = max(0, min(x, float64(w-1))), max(0, min(y, float64(h-1)))
	v.d.mu.Lock()
	v.d.at[st.display] = [2]float64{x, y}
	v.d.mu.Unlock()
	lx, ly := toPoints(st.out, x, y)
	return v.s.input.motion(st, lx, ly)
}

// toPoints is a place in a display's pixels in its points, which the portal's and Mutter's input take.
func toPoints(o desk.Output, x, y float64) (float64, float64) {
	if o.Width == 0 || o.Height == 0 || o.LW <= 0 || o.LH <= 0 {
		return x, y
	}
	return x * float64(o.LW) / float64(o.Width), y * float64(o.LH) / float64(o.Height)
}

func (v driver) Button(b inabav1.DesktopButton, down bool) error {
	return v.s.input.button(desk.EvdevButton(b), down)
}

func (v driver) Wheel(dx, dy int) error {
	if dy != 0 {
		if err := v.s.input.axis(false, int32(dy)); err != nil {
			return err
		}
	}
	if dx != 0 {
		return v.s.input.axis(true, int32(dx))
	}
	return nil
}

// Key presses a keysym. shortcut: the portal finds a key only for what the session's keyboard layout types (not CJK
// or emoji on a Latin layout); libei's text, through ConnectToEIS, is the way once compositors have it.
func (v driver) Key(sym uint32, down bool) error {
	if err := v.s.input.keysym(sym, down); err != nil {
		return fmt.Errorf("the machine took no key %#x (a character not on its keyboard layout cannot be typed there): %w", sym, err)
	}
	return nil
}

// capture is one display's frames as they come, and its pointer.
type capture struct {
	d        *Desktop
	st       *stream
	req      *inabav1.DesktopCaptureStart
	metadata bool
	sink     func(*desk.Frame)
	every    time.Duration
	last     time.Time

	// mu keeps each and a held-back picture sent later apart.
	mu sync.Mutex
	// held is the newest picture dropped for coming too soon, sent once every passed: GNOME and KDE send a buffer only
	// on damage, so the last of a burst, dropped, would otherwise not be seen until something else changes.
	held    spa.Buffer
	holding bool
	timer   *time.Timer
	ended   bool

	// The pointer: its image (premultiplied BGRA), where its hot spot is in it, where it is in the buffer's pixels.
	image          []byte
	imageW, imageH int
	hotX, hotY     int
	x, y           int
	visible, known bool
	hash           uint64
	serial, sent   uint64
	png            []byte
	moved          bool
}

// each takes one buffer of the stream.
func (c *capture) each(b *spa.Buffer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b.Cursor != nil {
		c.pointer(spa.ParseCursor(b.Cursor), b.Width, b.Height)
	}
	apart := c.req.CursorApart && c.metadata
	wait := c.every - time.Since(c.last)
	if b.Data == nil || c.every > 0 && wait > 0 {
		if b.Data != nil {
			// Copied: the buffer is PipeWire's only during this call.
			c.held = spa.Buffer{Format: b.Format, Width: b.Width, Height: b.Height, Stride: b.Stride, Data: append(c.held.Data[:0], b.Data...)}
			c.holding = true
			if c.timer == nil {
				c.timer = time.AfterFunc(wait, c.late)
			}
		}
		if apart && c.moved {
			c.moved = false
			c.sink(&desk.Frame{DisplayID: c.st.display, Cursor: c.cursor(b.Width, b.Height)})
		}
		return
	}
	c.send(b)
}

// late sends the picture held back, unless a newer one went meanwhile or the capture ended.
func (c *capture) late() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timer = nil
	if !c.holding || c.ended {
		return
	}
	// A picture sent since the timer was set: wait out its every.
	if wait := c.every - time.Since(c.last); wait > 0 {
		c.timer = time.AfterFunc(wait, c.late)
		return
	}
	c.send(&c.held)
}

// end stops a held-back picture from being sent after the capture returned.
func (c *capture) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ended = true
	if c.timer != nil {
		c.timer.Stop()
	}
}

// send sends a picture now; c.mu is held.
func (c *capture) send(b *spa.Buffer) {
	c.holding = false
	apart := c.req.CursorApart && c.metadata
	c.last = time.Now()
	f := c.frame(b, c.req.ShowCursor && !apart && c.metadata)
	if apart {
		c.moved = false
		f.Cursor = c.cursor(b.Width, b.Height)
	}
	c.sink(f)
}

// pointer takes what SPA_META_Cursor says of the pointer.
func (c *capture) pointer(m spa.Cursor, w, h int) {
	if !m.Valid {
		return
	}
	c.known, c.moved = true, true
	c.x, c.y = m.X, m.Y
	if m.Hidden {
		c.image = nil
	} else if m.Image != nil {
		c.image, c.imageW, c.imageH, c.hotX, c.hotY = m.Image, m.ImageW, m.ImageH, m.HotX, m.HotY
		h := fnv.New64a()
		h.Write(m.Image)
		if sum := h.Sum64(); sum != c.hash {
			c.hash, c.png = sum, desk.CursorImage(m.ImageW, m.ImageH, m.Image)
			c.serial++
		}
	}
	// Where it is is known with no image yet (GNOME sends none for a virtual monitor's until the pointer's shape
	// changes): told to Pointer, not drawn.
	inside := !m.Hidden && m.X >= 0 && m.Y >= 0 && m.X < w && m.Y < h
	c.visible = inside && c.image != nil
	if inside {
		x, y := c.inDisplay(w, h)
		c.d.mu.Lock()
		c.d.at[c.st.display] = [2]float64{x, y}
		c.d.mu.Unlock()
	}
}

// inDisplay is where the pointer is in the display's pixels, from the buffer's, w by h.
func (c *capture) inDisplay(w, h int) (float64, float64) {
	dw, dh := float64(cmp.Or(int(c.st.out.Width), w)), float64(cmp.Or(int(c.st.out.Height), h))
	return float64(c.x) * dw / float64(max(1, w)), float64(c.y) * dh / float64(max(1, h))
}

// cursor is the pointer as a frame carries it apart, its image only with a serial not sent before.
func (c *capture) cursor(w, h int) *inabav1.DesktopCursor {
	if !c.known || c.serial == 0 {
		return nil
	}
	x, y := c.inDisplay(w, h)
	k := float64(cmp.Or(int(c.st.out.Width), w)) / float64(max(1, w))
	out := &inabav1.DesktopCursor{Serial: c.serial, HotX: uint32(max(0, int(float64(c.hotX)*k))), HotY: uint32(max(0, int(float64(c.hotY)*k))),
		X: x, Y: y, Visible: c.visible}
	if c.serial != c.sent {
		out.Image, c.sent = c.png, c.serial
	}
	return out
}

// frame is a buffer as a BGRA frame, rows packed, the pointer drawn in when draw, scaled to MaxDimension.
func (c *capture) frame(b *spa.Buffer, draw bool) *desk.Frame {
	w, h := b.Width, b.Height
	data, stride := b.Data, b.Stride
	bgr := b.Format == spa.FormatBGRx || b.Format == spa.FormatBGRA
	draw = draw && c.visible && c.image != nil
	dw, dh := desk.Scaled(w, h, int(c.req.MaxDimension))
	if !bgr || stride != w*4 || draw || dw != w {
		packed := make([]byte, w*h*4)
		for y := range h {
			spa.ToBGRA(packed[y*w*4:(y+1)*w*4], data[y*stride:y*stride+w*4], b.Format)
		}
		data, stride = packed, w*4
	}
	if draw {
		blend(data, w, h, c.image, c.imageW, c.imageH, c.x-c.hotX, c.y-c.hotY)
	}
	if dw != w || dh != h {
		data, stride = desk.Resize(data, w, h, dw, dh), dw*4
	}
	return &desk.Frame{DisplayID: c.st.display, Width: dw, Height: dh, Stride: stride, Format: inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA,
		Data: data, TimestampNS: uint64(time.Now().UnixNano())}
}

// blend lays a premultiplied BGRA image, iw by ih, over dst, w by h, its top left at ox, oy.
func blend(dst []byte, w, h int, img []byte, iw, ih, ox, oy int) {
	for y := range ih {
		dy := oy + y
		if dy < 0 || dy >= h {
			continue
		}
		for x := range iw {
			dx := ox + x
			s := img[(y*iw+x)*4:]
			a := uint32(s[3])
			if dx < 0 || dx >= w || a == 0 {
				continue
			}
			o := (dy*w + dx) * 4
			for i := range 3 {
				dst[o+i] = byte(min(255, uint32(s[i])+uint32(dst[o+i])*(255-a)/255))
			}
		}
	}
}
