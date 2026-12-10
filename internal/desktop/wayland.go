//go:build linux

package desktop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/desktop/wl"
)

// A Wayland session's desktop, over the compositor's own protocols, which the wlroots family (Sway, Hyprland, river,
// labwc, niri, Wayfire, cage) offers any program of the session as X11 does: ext-image-copy-capture (with the pointer
// apart) or wlr-screencopy for the picture, wlr-virtual-pointer and virtual-keyboard for input. Which is used is told
// by the protocols the compositor offers, never by its name. GNOME, KDE and COSMIC offer none of them: a program shares
// their screen there through xdg-desktop-portal, which asks the person at the machine; inaba-desktop-helper does
// (internal/desktop/portal), standing in for this provider.

// The protocols' interfaces, as the compositor names its globals.
const (
	ifOutput      = "wl_output"
	ifSeat        = "wl_seat"
	ifShm         = "wl_shm"
	ifXDGOutput   = "zxdg_output_manager_v1"
	ifSource      = "ext_output_image_capture_source_manager_v1"
	ifCopy        = "ext_image_copy_capture_manager_v1"
	ifScreencopy  = "zwlr_screencopy_manager_v1"
	ifVirtPointer = "zwlr_virtual_pointer_manager_v1"
	ifVirtKeys    = "zwp_virtual_keyboard_manager_v1"
)

// wayland is the desktop of the user's Wayland session, connected on first use and again after the connection ends
// (the compositor started again, or the user signed in again).
type wayland struct {
	mu sync.Mutex
	s  *wlSession

	// keys is input: one at a time, as typing may send the keyboard's keymap again.
	keys sync.Mutex
}

// wlSession is one connection to the compositor and what is bound on it.
type wlSession struct {
	c   *wl.Conn
	reg uint32

	mu      sync.Mutex
	globals map[string]wlGlobal
	outputs map[uint32]*wlOutput
	bound   bool
	// cursors are where a capture's cursor session last saw the pointer, by display.
	cursors map[uint32]wlPoint
	// at is where inaba last put the pointer, by display.
	at map[uint32]wlPoint

	seat, shm, xdgOutputs, source, copy, screencopy, virtPointers, virtKeys uint32
	screencopyVersion, virtPointersVersion                                  uint32

	// Input's own, made on its first use; wayland.keys guards them.
	pointers map[uint32]uint32
	pointer  uint32 // the virtual pointer moved last, which buttons and the wheel go to
	keyboard uint32
	keymap   *xkbKeymap
	// mods is the modifiers' mask of the keys held down.
	mods uint32
	// wlPointer is the seat's wl_pointer, which cursor sessions follow.
	wlPointer uint32
	start     time.Time
}

type wlGlobal struct{ name, version uint32 }

type wlPoint struct{ x, y float64 }

// wlOutput is a wl_output, with what xdg-output says of its place in the layout.
type wlOutput struct {
	// name is the registry's name for it, which is the display's id; id is its object.
	name, id, version uint32
	label, model      string
	transform         int32
	modeW, modeH      int32
	lx, ly, lw, lh    int32
}

// size is the output's size in pixels, turned as it is shown.
func (o *wlOutput) size() (int, int) {
	w, h := int(o.modeW), int(o.modeH)
	if o.transform&1 == 1 {
		w, h = h, w
	}
	return w, h
}

// scale is pixels to a point of the layout, after the output's turn: 1.5 for a display scaled by 1.5.
func (o *wlOutput) scale() float64 {
	w, _ := o.size()
	if o.lw <= 0 || w <= 0 {
		return 1
	}
	return float64(w) / float64(o.lw)
}

var errNoWayland = errors.New("no Wayland session of this user's is running (none in XDG_RUNTIME_DIR): sign in at the machine, or turn on Headless in the desktop's settings")

// errNotDirect is a Wayland desktop that offers its screen and input to no program but through its portal.
var errNotDirect = errors.New("this Wayland desktop (GNOME, KDE, COSMIC, or another outside the wlroots family) shares its screen only through its screen-sharing portal, which inaba-desktop-helper serves while it runs")

// direct says whether the compositor offers what inaba needs to see and drive it.
func (s *wlSession) direct() bool {
	return s.shm != 0 && s.seat != 0 && (s.screencopy != 0 || s.source != 0 && s.copy != 0) && s.virtPointersVersion >= 2 && s.virtKeys != 0
}

// open is the session's connection, made when there is none or the last one ended.
func (w *wayland) open(ctx context.Context) (*wlSession, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.s != nil {
		select {
		case <-w.s.c.Done():
			w.s = nil
		default:
			return w.s, nil
		}
	}
	path := waylandSocket()
	if path == "" {
		return nil, errNoWayland
	}
	c, err := wl.Dial(path)
	if err != nil {
		return nil, fmt.Errorf("could not reach the Wayland session at %s: %w", path, err)
	}
	s := &wlSession{c: c, globals: map[string]wlGlobal{}, outputs: map[uint32]*wlOutput{}, cursors: map[uint32]wlPoint{},
		at: map[uint32]wlPoint{}, pointers: map[uint32]uint32{}, start: time.Now()}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.setup(ctx); err != nil {
		c.Close()
		return nil, fmt.Errorf("could not reach the Wayland session at %s: %w", path, err)
	}
	w.s = s
	return s, nil
}

// drop forgets a connection that failed, so the next call opens another.
func (w *wayland) drop(s *wlSession) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.s == s {
		s.c.Close()
		w.s = nil
	}
}

// directly is the session, when it can be seen and driven.
func (w *wayland) directly(ctx context.Context) (*wlSession, error) {
	s, err := w.open(ctx)
	if err != nil {
		return nil, err
	}
	if !s.direct() {
		return nil, errNotDirect
	}
	return s, nil
}

func (s *wlSession) setup(ctx context.Context) error {
	var err error
	if s.reg, err = s.c.Create(s.registry, wl.Display, 1, wl.NewObject); err != nil {
		return err
	}
	if err := s.c.Roundtrip(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	bind := func(iface string, upTo uint32) (uint32, uint32) {
		g, ok := s.globals[iface]
		if !ok {
			return 0, 0
		}
		v := min(g.version, upTo)
		id, _ := s.c.Create(nil, s.reg, 0, g.name, iface, v, wl.NewObject)
		return id, v
	}
	s.seat, _ = bind(ifSeat, 1)
	s.shm, _ = bind(ifShm, 1)
	s.xdgOutputs, _ = bind(ifXDGOutput, 3)
	s.source, _ = bind(ifSource, 1)
	s.copy, _ = bind(ifCopy, 1)
	s.screencopy, s.screencopyVersion = bind(ifScreencopy, 3)
	s.virtPointers, s.virtPointersVersion = bind(ifVirtPointer, 2)
	s.virtKeys, _ = bind(ifVirtKeys, 1)
	for _, o := range s.outputs {
		s.bindOutput(o)
	}
	s.bound = true
	s.mu.Unlock()
	// The outputs' events, and in the same answer their xdg-outputs', asked for with them.
	return s.c.Roundtrip(ctx)
}

// registry takes the compositor's globals: the interfaces it offers, and its outputs coming and going.
func (s *wlSession) registry(op uint16, e *wl.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch op {
	case 0:
		name, iface, version := e.Uint(), e.String(), e.Uint()
		if iface == ifOutput {
			o := &wlOutput{name: name, version: version}
			s.outputs[name] = o
			if s.bound {
				s.bindOutput(o)
			}
			return
		}
		if _, ok := s.globals[iface]; !ok {
			s.globals[iface] = wlGlobal{name, version}
		}
	case 1:
		delete(s.outputs, e.Uint())
	}
}

// bindOutput binds an output, and its xdg-output; s.mu is held.
func (s *wlSession) bindOutput(o *wlOutput) {
	o.id, _ = s.c.Create(func(op uint16, e *wl.Event) { s.outputEvent(o, op, e) }, s.reg, 0, o.name, ifOutput, min(4, o.version), wl.NewObject)
	if s.xdgOutputs != 0 {
		s.c.Create(func(op uint16, e *wl.Event) { s.xdgOutputEvent(o, op, e) }, s.xdgOutputs, 1, wl.NewObject, o.id)
	}
}

func (s *wlSession) outputEvent(o *wlOutput, op uint16, e *wl.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch op {
	case 0: // geometry
		e.Int()
		e.Int()
		e.Int()
		e.Int()
		e.Int()
		mk, model := e.String(), e.String()
		o.transform = e.Int()
		o.model = strings.TrimSpace(mk + " " + model)
	case 1: // mode
		if flags, w, h := e.Uint(), e.Int(), e.Int(); flags&1 != 0 {
			o.modeW, o.modeH = w, h
		}
	case 4: // name
		o.label = e.String()
	}
}

func (s *wlSession) xdgOutputEvent(o *wlOutput, op uint16, e *wl.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch op {
	case 0:
		o.lx, o.ly = e.Int(), e.Int()
	case 1:
		o.lw, o.lh = e.Int(), e.Int()
	case 3:
		o.label = cmp.Or(o.label, e.String())
	}
}

// displays are the outputs, in the order the compositor made them, which puts the first first.
func (s *wlSession) displays() []*wlOutput {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*wlOutput, 0, len(s.outputs))
	for _, o := range s.outputs {
		if o.modeW > 0 {
			c := *o
			out = append(out, &c)
		}
	}
	slices.SortFunc(out, func(a, b *wlOutput) int { return cmp.Compare(a.name, b.name) })
	return out
}

// find is the output with id, or the first, as the other systems do.
func (s *wlSession) find(id uint32) (*wlOutput, error) {
	ds := s.displays()
	if len(ds) == 0 {
		return nil, errors.New("the Wayland session has no display")
	}
	if i := slices.IndexFunc(ds, func(o *wlOutput) bool { return o.name == id }); i >= 0 {
		return ds[i], nil
	}
	return ds[0], nil
}

func (w *wayland) Displays(ctx context.Context) ([]*inabav1.DesktopDisplay, error) {
	s, err := w.directly(ctx)
	if err != nil {
		return nil, err
	}
	var out []*inabav1.DesktopDisplay
	for _, o := range outputsOf(s) {
		out = append(out, o.DesktopDisplay)
	}
	return out, nil
}

func (w *wayland) Permissions(ctx context.Context) (*inabav1.DesktopPermissions, error) {
	denied := inabav1.DesktopPermission_DESKTOP_PERMISSION_DENIED
	if _, err := w.directly(ctx); err != nil {
		return &inabav1.DesktopPermissions{Capture: denied, Input: denied, Hint: err.Error()}, nil
	}
	granted := inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED
	return &inabav1.DesktopPermissions{Capture: granted, Input: granted}, nil
}

func (w *wayland) Pointer(ctx context.Context, display uint32) (float64, float64, error) {
	s, err := w.directly(ctx)
	if err != nil {
		return 0, 0, err
	}
	o, err := s.find(display)
	if err != nil {
		return 0, 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.cursors[o.name]; ok {
		return p.x, p.y, nil
	}
	if p, ok := s.at[o.name]; ok {
		return p.x, p.y, nil
	}
	return 0, 0, errors.New("the Wayland session does not say where the pointer is until it is watched apart or moved by inaba")
}

// Input, through a virtual pointer and keyboard.

func (w *wayland) Input(ctx context.Context, in *inabav1.DesktopInput) error {
	s, err := w.directly(ctx)
	if err != nil {
		return err
	}
	w.keys.Lock()
	defer w.keys.Unlock()
	if err := drive(wlInput{s}, in); err != nil {
		return err
	}
	// A round trip, so the input is in before the call returns.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.c.Roundtrip(ctx); err != nil {
		w.drop(s)
		return err
	}
	return nil
}

type wlInput struct{ *wlSession }

func (s wlInput) now() uint32 { return uint32(time.Since(s.start).Milliseconds()) }

// virtualPointer is the display's own virtual pointer, which moves in its pixels.
func (s wlInput) virtualPointer(o *wlOutput) uint32 {
	if id, ok := s.pointers[o.name]; ok {
		return id
	}
	id, _ := s.c.Create(nil, s.virtPointers, 2, s.seat, o.id, wl.NewObject)
	s.pointers[o.name] = id
	return id
}

func (s wlInput) move(display uint32, x, y float64) error {
	o, err := s.find(display)
	if err != nil {
		return err
	}
	w, h := o.size()
	x, y = max(0, min(x, float64(w-1))), max(0, min(y, float64(h-1)))
	p := s.virtualPointer(o)
	s.pointer = p
	s.mu.Lock()
	s.at[o.name] = wlPoint{x, y}
	s.mu.Unlock()
	// A pointer given an output is taken in the output's own pixels, before its turn, as a tablet's would be.
	px, py := onPanel(x, y, int(o.modeW), int(o.modeH), o.transform)
	return errors.Join(s.c.Send(p, 1, s.now(), uint32(math.Round(px)), uint32(math.Round(py)), uint32(o.modeW), uint32(o.modeH)), s.c.Send(p, 4))
}

// onPanel is a point of an output as shown, turned by transform, in the output's own w by h pixels: the turn undone,
// then the mirror, as orient does for each pixel.
func onPanel(x, y float64, w, h int, transform int32) (float64, float64) {
	dw, dh := float64(w), float64(h)
	if transform&1 == 1 {
		dw, dh = dh, dw
	}
	// Pixels' centres, so a pixel turns into the pixel orient takes it from.
	x, y = x+0.5, y+0.5
	var sx, sy float64
	switch transform & 3 {
	case 0:
		sx, sy = x, y
	case 1:
		sx, sy = y, dw-x
	case 2:
		sx, sy = dw-x, dh-y
	case 3:
		sx, sy = dh-y, x
	}
	if transform&4 != 0 {
		sx = float64(w) - sx
	}
	return sx - 0.5, sy - 0.5
}

// thePointer is the virtual pointer moved last, else the first display's.
func (s wlInput) thePointer() (uint32, error) {
	if s.pointer != 0 {
		return s.pointer, nil
	}
	o, err := s.find(0)
	if err != nil {
		return 0, err
	}
	s.pointer = s.virtualPointer(o)
	return s.pointer, nil
}

// evdev's buttons: BTN_LEFT, BTN_RIGHT, BTN_MIDDLE.
func evdevButton(b inabav1.DesktopButton) uint32 {
	switch b {
	case inabav1.DesktopButton_DESKTOP_BUTTON_MIDDLE:
		return 0x112
	case inabav1.DesktopButton_DESKTOP_BUTTON_RIGHT:
		return 0x111
	}
	return 0x110
}

func (s wlInput) button(b inabav1.DesktopButton, down bool) error {
	p, err := s.thePointer()
	if err != nil {
		return err
	}
	state := uint32(0)
	if down {
		state = 1
	}
	return errors.Join(s.c.Send(p, 2, s.now(), evdevButton(b), state), s.c.Send(p, 4))
}

func (s wlInput) wheel(dx, dy int) error {
	p, err := s.thePointer()
	if err != nil {
		return err
	}
	var errs []error
	errs = append(errs, s.c.Send(p, 5, uint32(0))) // the wheel
	for axis, n := range []int{dy, dx} {
		if n != 0 {
			// A line is 15 of a wheel's units, as libinput gives.
			errs = append(errs, s.c.Send(p, 7, s.now(), uint32(axis), wl.Fixed(15*n), int32(n)))
		}
	}
	errs = append(errs, s.c.Send(p, 4))
	return errors.Join(errs...)
}

// keys makes sure the keyboard has keys for syms, sending its keymap again when it had not. That is done before a
// text or key, never in the middle of one, as programs (XWayland's most) take a new keymap late.
func (s wlInput) keys(syms []uint32) error {
	first := s.keyboard == 0
	if first {
		s.keymap = newXKBKeymap()
	}
	if !s.keymap.add(syms) && !first {
		return nil
	}
	text := s.keymap.text()
	fd, err := unix.MemfdCreate("inaba-keymap", unix.MFD_CLOEXEC)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	// XKB's text format, ended by a NUL, as the keymap's size counts it.
	if _, err := unix.Write(fd, append([]byte(text), 0)); err != nil {
		return err
	}
	// A new keyboard gets its keymap right after it is made, as programs that see it come before that are told it has
	// none.
	if first {
		if s.keyboard, err = s.c.Create(nil, s.virtKeys, 0, s.seat, wl.NewObject); err != nil {
			return err
		}
	}
	if err := s.c.Send(s.keyboard, 0, uint32(1), wl.FD(fd), uint32(len(text)+1)); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err = s.c.Roundtrip(ctx)
	// A program takes a new keymap a moment after it comes (XWayland's the latest).
	time.Sleep(20 * time.Millisecond)
	return err
}

// key presses or releases the key that gives sym, which the keymap has.
func (s wlInput) key(sym uint32, down bool) error {
	code, _ := s.keymap.code(sym)
	state := uint32(0)
	if down {
		state = 1
	}
	if err := s.c.Send(s.keyboard, 1, s.now(), code, state); err != nil {
		return err
	}
	for _, m := range xkbModifiers {
		if m.sym == sym {
			if down {
				s.mods |= m.mask
			} else {
				s.mods &^= m.mask
			}
			return s.c.Send(s.keyboard, 2, s.mods, uint32(0), uint32(0), uint32(0))
		}
	}
	return nil
}

func (s wlInput) hold(mods []string) (func() error, error) {
	if err := s.keys(nil); err != nil {
		return nil, err
	}
	var held []uint32
	for _, n := range mods {
		if sym, ok := modifierSym(n); ok && !slices.Contains(held, sym) {
			if err := s.key(sym, true); err != nil {
				return nil, err
			}
			held = append(held, sym)
		}
	}
	return func() error {
		var errs []error
		for _, sym := range slices.Backward(held) {
			errs = append(errs, s.key(sym, false))
		}
		return errors.Join(errs...)
	}, nil
}

func (s wlInput) tap(sym uint32, mods []string, action inabav1.DesktopKey_Action) error {
	if err := s.keys([]uint32{sym}); err != nil {
		return err
	}
	release, err := s.hold(mods)
	if err != nil {
		return err
	}
	if action != inabav1.DesktopKey_ACTION_UP {
		if err := s.key(sym, true); err != nil {
			return err
		}
	}
	if action != inabav1.DesktopKey_ACTION_DOWN {
		return errors.Join(s.key(sym, false), release())
	}
	return nil
}

func (s wlInput) text(syms []uint32) error {
	for len(syms) > 0 {
		// As many as the keymap holds without starting over in the middle of them.
		n := len(syms)
		for n > 1 && !newXKBKeymap().fits(syms[:n]) {
			n /= 2
		}
		if !s.keymapHas(syms[:n]) {
			if err := s.keys(syms[:n]); err != nil {
				return err
			}
		}
		for _, sym := range syms[:n] {
			if err := errors.Join(s.key(sym, true), s.key(sym, false)); err != nil {
				return err
			}
		}
		syms = syms[n:]
	}
	return nil
}

func (s wlInput) keymapHas(syms []uint32) bool {
	if s.keymap == nil {
		return false
	}
	for _, sym := range syms {
		if _, ok := s.keymap.code(sym); !ok {
			return false
		}
	}
	return true
}

func (s wlInput) flush() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return s.c.Roundtrip(ctx)
}
