//go:build linux

package desktop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// An X11 display's desktop, over the X protocol itself: GetImage for the picture, XTEST for
// input, RandR for the monitors and XFIXES for the pointer. No cgo or library is needed, so
// it also serves Xvfb and a VNC server's display.
// shortcut: Wayland has no such protocol; its sessions need xdg-desktop-portal's ScreenCast and
// RemoteDesktop with PipeWire, built when a Wayland host asks.
// shortcut: GetImage copies each frame through the X socket, about 15 frames a second at 4K;
// MIT-SHM is the faster way once that is too slow.

func init() {
	if os.Getenv("DISPLAY") != "" {
		Register(&x11{})
	}
}

// X11 is the desktop of an X display, such as ":7"; "" is the one DISPLAY names.
func X11(display string) Desktop { return &x11{display: display} }

func (x *x11) wayland() bool {
	return x.display == "" && (os.Getenv("XDG_SESSION_TYPE") == "wayland" || os.Getenv("WAYLAND_DISPLAY") != "")
}

type x11 struct {
	// display is the X display to reach; "" is DISPLAY's.
	display string

	mu                  sync.Mutex
	conn                *xgb.Conn
	root                xproto.Window
	minKey, maxKey      xproto.Keycode
	randr, xtest, fixes bool

	// keys is the keyboard: one input at a time, as typing remaps a spare key.
	keys sync.Mutex
	per  int
	syms []xproto.Keysym
}

func (x *x11) open() (*xgb.Conn, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.conn != nil {
		return x.conn, nil
	}
	c, err := xgb.NewConnDisplay(x.display)
	if err != nil {
		return nil, fmt.Errorf("could not reach the X display %s: %w", cmp.Or(x.display, os.Getenv("DISPLAY")), err)
	}
	setup := xproto.Setup(c)
	x.root, x.minKey, x.maxKey = setup.DefaultScreen(c).Root, setup.MinKeycode, setup.MaxKeycode
	x.randr = randr.Init(c) == nil
	if x.randr {
		_, err := randr.QueryVersion(c, 1, 5).Reply()
		x.randr = err == nil
	}
	x.xtest = xtest.Init(c) == nil
	x.fixes = xfixes.Init(c) == nil
	if x.fixes {
		_, err := xfixes.QueryVersion(c, 4, 0).Reply()
		x.fixes = err == nil
	}
	x.conn, x.syms = c, nil
	return c, nil
}

// drop forgets a connection that failed, so the next call opens another.
func (x *x11) drop(c *xgb.Conn) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.conn == c {
		c.Close()
		x.conn = nil
	}
}

type monitorX struct {
	id         uint32
	name       string
	x, y, w, h int
	primary    bool
}

func (x *x11) monitors(c *xgb.Conn) ([]monitorX, error) {
	var out []monitorX
	if x.randr {
		if r, err := randr.GetMonitors(c, x.root, true).Reply(); err == nil {
			for i, m := range r.Monitors {
				name := fmt.Sprintf("Display %d", i+1)
				if a, err := xproto.GetAtomName(c, m.Name).Reply(); err == nil && a.Name != "" {
					name = a.Name
				}
				out = append(out, monitorX{uint32(i + 1), name, int(m.X), int(m.Y), int(m.Width), int(m.Height), m.Primary})
			}
		}
	}
	if len(out) == 0 {
		s := xproto.Setup(c).DefaultScreen(c)
		out = []monitorX{{1, "Screen", 0, 0, int(s.WidthInPixels), int(s.HeightInPixels), true}}
	}
	if !slices.ContainsFunc(out, func(m monitorX) bool { return m.primary }) {
		out[0].primary = true
	}
	return out, nil
}

// find is the display with id, or the primary one, as the other systems do.
func (x *x11) find(c *xgb.Conn, id uint32) (monitorX, error) {
	ms, err := x.monitors(c)
	if err != nil {
		return monitorX{}, err
	}
	if i := slices.IndexFunc(ms, func(m monitorX) bool { return m.id == id }); i >= 0 {
		return ms[i], nil
	}
	return ms[slices.IndexFunc(ms, func(m monitorX) bool { return m.primary })], nil
}

func (x *x11) Displays(context.Context) ([]*inabav1.DesktopDisplay, error) {
	c, err := x.open()
	if err != nil {
		return nil, err
	}
	ms, err := x.monitors(c)
	if err != nil {
		x.drop(c)
		return nil, err
	}
	out := make([]*inabav1.DesktopDisplay, len(ms))
	for i, m := range ms {
		out[i] = &inabav1.DesktopDisplay{Id: m.id, Name: m.name, Width: uint32(m.w), Height: uint32(m.h), Scale: 1, X: int32(m.x), Y: int32(m.y), Primary: m.primary}
	}
	return out, nil
}

func (x *x11) Permissions(context.Context) (*inabav1.DesktopPermissions, error) {
	denied := inabav1.DesktopPermission_DESKTOP_PERMISSION_DENIED
	if x.wayland() {
		return &inabav1.DesktopPermissions{Capture: denied, Input: denied,
			Hint: "This is a Wayland session, which inaba cannot see or drive yet: sign in to an X11 (Xorg) session."}, nil
	}
	if _, err := x.open(); err != nil {
		return &inabav1.DesktopPermissions{Capture: denied, Input: denied, Hint: err.Error()}, nil
	}
	p := &inabav1.DesktopPermissions{Capture: inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED, Input: inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED}
	if !x.xtest {
		p.Input, p.Hint = denied, "The X server has no XTEST extension, which input needs."
	}
	return p, nil
}

func (x *x11) grab(c *xgb.Conn, m monitorX, limit int, cursor bool) (*Frame, error) {
	img, err := xproto.GetImage(c, xproto.ImageFormatZPixmap, xproto.Drawable(x.root), int16(m.x), int16(m.y), uint16(m.w), uint16(m.h), math.MaxUint32).Reply()
	if err != nil {
		return nil, fmt.Errorf("could not copy the screen: %w", err)
	}
	// shortcut: takes the 24- and 32-bit little-endian layout every desktop X server uses.
	if len(img.Data) < m.w*m.h*4 {
		return nil, fmt.Errorf("the X display is %d bits deep: inaba needs 24 or 32", img.Depth)
	}
	data := img.Data[:m.w*m.h*4]
	if cursor && x.fixes {
		x.drawCursor(c, data, m)
	}
	w, h := scaled(m.w, m.h, limit)
	if w != m.w || h != m.h {
		data = shrink(data, m.w, m.h, w, h)
	}
	return &Frame{DisplayID: m.id, Width: w, Height: h, Stride: w * 4, Format: inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA,
		Data: data, TimestampNS: uint64(time.Now().UnixNano())}, nil
}

// drawCursor lays the pointer over the picture, as GetImage leaves it out.
func (x *x11) drawCursor(c *xgb.Conn, data []byte, m monitorX) {
	cur, err := xfixes.GetCursorImage(c).Reply()
	if err != nil {
		return
	}
	cw, ch := int(cur.Width), int(cur.Height)
	ox, oy := int(cur.X)-int(cur.Xhot)-m.x, int(cur.Y)-int(cur.Yhot)-m.y
	for cy := range ch {
		for cx := range cw {
			px, dx, dy := cur.CursorImage[cy*cw+cx], ox+cx, oy+cy
			a := px >> 24
			if a == 0 || dx < 0 || dy < 0 || dx >= m.w || dy >= m.h {
				continue
			}
			// The cursor's ARGB is premultiplied.
			o := (dy*m.w + dx) * 4
			for i, s := range []uint32{px & 0xff, px >> 8 & 0xff, px >> 16 & 0xff} {
				data[o+i] = byte(s + uint32(data[o+i])*(255-a)/255)
			}
		}
	}
}

func (x *x11) Screenshot(_ context.Context, req *inabav1.DesktopScreenshot) (*Frame, error) {
	c, err := x.open()
	if err != nil {
		return nil, err
	}
	m, err := x.find(c, req.DisplayId)
	if err == nil {
		var f *Frame
		if f, err = x.grab(c, m, int(req.MaxDimension), true); err == nil {
			return f, nil
		}
	}
	x.drop(c)
	return nil, err
}

func (x *x11) Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*Frame)) error {
	fps := time.Duration(req.MaxFps)
	if fps == 0 {
		fps = 30
	}
	tick := time.NewTicker(time.Second / fps)
	defer tick.Stop()
	shown := false
	for {
		c, err := x.open()
		if err == nil {
			var m monitorX
			if m, err = x.find(c, req.DisplayId); err == nil {
				var f *Frame
				if f, err = x.grab(c, m, int(req.MaxDimension), req.ShowCursor); err == nil {
					sink(f)
					shown = true
				}
			}
			if err != nil {
				x.drop(c)
			}
		}
		// Once the screen was shown, a frame that fails (the display restarting) is waited out.
		if err != nil && !shown {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// Input, through XTEST.

const (
	xKeyPress, xKeyRelease, xButtonPress, xButtonRelease, xMotion = 2, 3, 4, 5, 6
)

// Named keys' keysyms.
var keysyms = map[string]xproto.Keysym{
	"Enter": 0xff0d, "Return": 0xff0d, "Tab": 0xff09, "Space": 0x20, "Backspace": 0xff08, "Escape": 0xff1b,
	"Delete": 0xffff, "Insert": 0xff63, "ArrowLeft": 0xff51, "ArrowUp": 0xff52, "ArrowRight": 0xff53, "ArrowDown": 0xff54,
	"Home": 0xff50, "End": 0xff57, "PageUp": 0xff55, "PageDown": 0xff56,
	"F1": 0xffbe, "F2": 0xffbf, "F3": 0xffc0, "F4": 0xffc1, "F5": 0xffc2, "F6": 0xffc3,
	"F7": 0xffc4, "F8": 0xffc5, "F9": 0xffc6, "F10": 0xffc7, "F11": 0xffc8, "F12": 0xffc9,
}

func modifierSym(name string) (xproto.Keysym, bool) {
	switch strings.ToLower(name) {
	case "shift":
		return 0xffe1, true
	case "control", "ctrl":
		return 0xffe3, true
	case "alt", "option":
		return 0xffe9, true
	case "meta", "command", "cmd", "super", "win":
		return 0xffeb, true
	}
	return 0, false
}

// keysym is the keysym of a character: Latin-1 as it is, the rest of Unicode above 0x1000000.
func keysym(r rune) xproto.Keysym {
	switch {
	case r == '\n':
		return 0xff0d
	case r == '\t':
		return 0xff09
	case r >= 0x20 && r <= 0x7e, r >= 0xa0 && r <= 0xff:
		return xproto.Keysym(r)
	}
	return xproto.Keysym(0x01000000 | r)
}

type inputX struct {
	*x11
	c *xgb.Conn
}

func (x *x11) Input(_ context.Context, in *inabav1.DesktopInput) error {
	c, err := x.open()
	if err != nil {
		return err
	}
	if !x.xtest {
		return errors.New("the X server has no XTEST extension, which input needs")
	}
	x.keys.Lock()
	defer x.keys.Unlock()
	if err := (inputX{x, c}).do(in); err != nil {
		x.drop(c)
		return err
	}
	// A round trip, so the input is in before the call returns.
	_, err = xproto.GetInputFocus(c).Reply()
	return err
}

func (i inputX) fake(typ, detail byte, rx, ry int) {
	xtest.FakeInput(i.c, typ, detail, 0, i.root, int16(rx), int16(ry), 0)
}

func (i inputX) move(display uint32, x, y float64) error {
	m, err := i.find(i.c, display)
	if err != nil {
		return err
	}
	i.fake(xMotion, 0, m.x+int(math.Round(x)), m.y+int(math.Round(y)))
	return nil
}

func button(b inabav1.DesktopButton) byte {
	switch b {
	case inabav1.DesktopButton_DESKTOP_BUTTON_MIDDLE:
		return 2
	case inabav1.DesktopButton_DESKTOP_BUTTON_RIGHT:
		return 3
	}
	return 1
}

func (i inputX) do(in *inabav1.DesktopInput) error {
	d := in.DisplayId
	switch e := in.Event.(type) {
	case *inabav1.DesktopInput_Move:
		return i.move(d, e.Move.X, e.Move.Y)
	case *inabav1.DesktopInput_Click:
		c := e.Click
		if err := i.move(d, c.X, c.Y); err != nil {
			return err
		}
		release, err := i.hold(c.Modifiers)
		if err != nil {
			return err
		}
		b := button(c.Button)
		for range max(1, c.Count) {
			i.fake(xButtonPress, b, 0, 0)
			i.fake(xButtonRelease, b, 0, 0)
		}
		release()
		return nil
	case *inabav1.DesktopInput_Drag:
		g := e.Drag
		if err := i.move(d, g.FromX, g.FromY); err != nil {
			return err
		}
		b := button(g.Button)
		i.fake(xButtonPress, b, 0, 0)
		for k := 1; k <= 10; k++ {
			t := float64(k) / 10
			_ = i.move(d, g.FromX+(g.ToX-g.FromX)*t, g.FromY+(g.ToY-g.FromY)*t)
			_, _ = xproto.GetInputFocus(i.c).Reply()
			time.Sleep(8 * time.Millisecond)
		}
		i.fake(xButtonRelease, b, 0, 0)
		return nil
	case *inabav1.DesktopInput_Key:
		return i.key(e.Key)
	case *inabav1.DesktopInput_Type:
		for _, r := range e.Type.Text {
			if r == '\r' {
				continue
			}
			if err := i.tap(keysym(r), nil, inabav1.DesktopKey_ACTION_PRESS); err != nil {
				return err
			}
		}
		return nil
	case *inabav1.DesktopInput_Scroll:
		s := e.Scroll
		if err := i.move(d, s.X, s.Y); err != nil {
			return err
		}
		// The wheel is buttons: 4 up, 5 down, 6 left, 7 right, a line each.
		for _, w := range []struct {
			n        float64
			neg, pos byte
		}{{s.Dy, 4, 5}, {s.Dx, 6, 7}} {
			b := w.pos
			if w.n < 0 {
				b = w.neg
			}
			for range int(math.Round(math.Abs(w.n))) {
				i.fake(xButtonPress, b, 0, 0)
				i.fake(xButtonRelease, b, 0, 0)
			}
		}
		return nil
	}
	return errors.New("no input given")
}

func (i inputX) key(k *inabav1.DesktopKey) error {
	if sym, ok := keysyms[k.Key]; ok {
		return i.tap(sym, k.Modifiers, k.Action)
	}
	if r := []rune(k.Key); len(r) == 1 {
		return i.tap(keysym(r[0]), k.Modifiers, k.Action)
	}
	return fmt.Errorf("no key %s", k.Key)
}

// keymap reads the keyboard's mapping once a connection.
func (i inputX) keymap() error {
	if i.syms != nil {
		return nil
	}
	r, err := xproto.GetKeyboardMapping(i.c, i.minKey, byte(i.maxKey-i.minKey+1)).Reply()
	if err != nil {
		return err
	}
	i.per, i.syms = int(r.KeysymsPerKeycode), r.Keysyms
	return nil
}

// code is the key that gives sym, and whether it takes shift.
func (i inputX) code(sym xproto.Keysym) (xproto.Keycode, bool, bool) {
	for k := 0; (k+1)*i.per <= len(i.syms); k++ {
		for level := range min(i.per, 2) {
			if i.syms[k*i.per+level] == sym {
				return i.minKey + xproto.Keycode(k), level == 1, true
			}
		}
	}
	return 0, false, false
}

// spare is a key that gives nothing, to lend a character the layout lacks.
func (i inputX) spare() (xproto.Keycode, bool) {
	for k := len(i.syms)/i.per - 1; k >= 0; k-- {
		if !slices.ContainsFunc(i.syms[k*i.per:(k+1)*i.per], func(s xproto.Keysym) bool { return s != 0 }) {
			return i.minKey + xproto.Keycode(k), true
		}
	}
	return 0, false
}

// hold presses the named modifiers, and gives what lets them go again.
func (i inputX) hold(names []string) (func(), error) {
	if err := i.keymap(); err != nil {
		return nil, err
	}
	var held []xproto.Keycode
	for _, n := range names {
		if sym, ok := modifierSym(n); ok {
			if code, _, ok := i.code(sym); ok {
				i.fake(xKeyPress, byte(code), 0, 0)
				held = append(held, code)
			}
		}
	}
	return func() {
		for _, code := range slices.Backward(held) {
			i.fake(xKeyRelease, byte(code), 0, 0)
		}
	}, nil
}

// tap presses the key that gives sym. A character the layout lacks is lent a spare key for the
// press, as xdotool does.
// shortcut: an app that has not caught up with the lent mapping may see the key it had; a
// short wait covers most, an input method is the sure way.
func (i inputX) tap(sym xproto.Keysym, mods []string, action inabav1.DesktopKey_Action) error {
	if err := i.keymap(); err != nil {
		return err
	}
	code, shift, ok := i.code(sym)
	lent := false
	if !ok {
		if code, ok = i.spare(); !ok {
			return fmt.Errorf("no key gives %#x, and none is spare to lend", sym)
		}
		syms := make([]xproto.Keysym, i.per)
		syms[0] = sym
		if i.per > 1 {
			syms[1] = sym
		}
		if err := xproto.ChangeKeyboardMappingChecked(i.c, 1, code, byte(i.per), syms).Check(); err != nil {
			return err
		}
		lent = true
		time.Sleep(10 * time.Millisecond)
	}
	if shift && !slices.ContainsFunc(mods, func(m string) bool { return strings.EqualFold(m, "shift") }) {
		mods = append(slices.Clone(mods), "shift")
	}
	release, err := i.hold(mods)
	if err != nil {
		return err
	}
	if action != inabav1.DesktopKey_ACTION_UP {
		i.fake(xKeyPress, byte(code), 0, 0)
	}
	if action != inabav1.DesktopKey_ACTION_DOWN {
		i.fake(xKeyRelease, byte(code), 0, 0)
		release()
	}
	if lent {
		_, _ = xproto.GetInputFocus(i.c).Reply()
		time.Sleep(10 * time.Millisecond)
		return xproto.ChangeKeyboardMappingChecked(i.c, 1, code, byte(i.per), make([]xproto.Keysym, i.per)).Check()
	}
	return nil
}
