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
// A Wayland session is not shown through XWayland, which sees only its X programs: wayland_linux.go drives the
// wlroots desktops over their own protocols, and linux.go picks between the two.
// shortcut: GetImage copies each frame through the X socket, about 15 frames a second at 4K;
// MIT-SHM is the faster way once that is too slow.

// X11 is the desktop of an X display, such as ":7"; "" is the one DISPLAY names.
func X11(display string) Desktop { return &x11{display: display} }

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
		data = Resize(data, m.w, m.h, w, h)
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

// cursor is the pointer apart from the picture, its image only when its serial is not sent's, which it then becomes;
// nil when the server does not say.
func (x *x11) cursor(c *xgb.Conn, m monitorX, sent *uint64) *inabav1.DesktopCursor {
	cur, err := xfixes.GetCursorImageAndName(c).Reply()
	if err != nil {
		return nil
	}
	px, py := int(cur.X)-m.x, int(cur.Y)-m.y
	out := &inabav1.DesktopCursor{Serial: uint64(cur.CursorSerial), HotX: uint32(cur.Xhot), HotY: uint32(cur.Yhot), Css: xCursorCSS(cur.Name),
		X: float64(px), Y: float64(py), Visible: px >= 0 && py >= 0 && px < m.w && py < m.h}
	if out.Serial != *sent {
		w, h := int(cur.Width), int(cur.Height)
		rgba := make([]byte, 0, w*h*4)
		for _, p := range cur.CursorImage[:min(len(cur.CursorImage), w*h)] {
			// XFIXES' ARGB is premultiplied; PNG's is not.
			a, r, g, b := p>>24, p>>16&0xff, p>>8&0xff, p&0xff
			if a > 0 {
				r, g, b = min(255, r*255/a), min(255, g*255/a), min(255, b*255/a)
			}
			rgba = append(rgba, byte(r), byte(g), byte(b), byte(a))
		}
		if out.Image = cursorPNG(w, h, rgba); out.Image != nil {
			*sent = out.Serial
		}
	}
	return out
}

// xCursorNames are the X cursor names (the cursor font's, and those themes give the same shapes) that are not CSS
// keywords themselves, as the CSS keyword each is; a theme's cursor named by its CSS keyword is that keyword.
var xCursorNames = map[string]string{
	"left_ptr": "default", "arrow": "default", "top_left_arrow": "default", "left_arrow": "default",
	"xterm": "text", "ibeam": "text", "hand1": "pointer", "hand2": "pointer", "hand": "pointer", "pointing_hand": "pointer",
	"watch": "wait", "left_ptr_watch": "progress", "half-busy": "progress", "cross": "crosshair", "tcross": "crosshair",
	"cross_reverse": "crosshair", "diamond_cross": "crosshair", "fleur": "move", "size_all": "move",
	"crossed_circle": "not-allowed", "circle": "not-allowed", "forbidden": "not-allowed", "dnd-no-drop": "no-drop",
	"question_arrow": "help", "whats_this": "help", "left_ptr_help": "help", "openhand": "grab", "closedhand": "grabbing",
	"dnd-copy": "copy", "dnd-link": "alias", "link": "alias", "dnd-move": "move", "plus": "cell",
	"sb_h_double_arrow": "ew-resize", "h_double_arrow": "ew-resize", "size_hor": "ew-resize",
	"sb_v_double_arrow": "ns-resize", "v_double_arrow": "ns-resize", "size_ver": "ns-resize",
	"size_fdiag": "nwse-resize", "bd_double_arrow": "nwse-resize", "size_bdiag": "nesw-resize", "fd_double_arrow": "nesw-resize",
	"split_h": "col-resize", "split_v": "row-resize",
	"top_side": "n-resize", "bottom_side": "s-resize", "right_side": "e-resize", "left_side": "w-resize",
	"top_left_corner": "nw-resize", "top_right_corner": "ne-resize", "bottom_left_corner": "sw-resize", "bottom_right_corner": "se-resize",
}

// xCursorCSS is the CSS keyword of an X cursor's name; "" for a name that is none, or none at all (a cursor an app
// made of its own picture).
func xCursorCSS(name string) string {
	if CursorKeywords[name] {
		return name
	}
	return xCursorNames[name]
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
	// The serial of the pointer's image last sent, so it is sent again only once it changes.
	var sent uint64
	for {
		c, err := x.open()
		if err == nil {
			var m monitorX
			if m, err = x.find(c, req.DisplayId); err == nil {
				var f *Frame
				if f, err = x.grab(c, m, int(req.MaxDimension), req.ShowCursor && !req.CursorApart); err == nil {
					if req.CursorApart && x.fixes {
						f.Cursor = x.cursor(c, m, &sent)
					}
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
	if err := drive(inputX{x, c}, in); err != nil {
		x.drop(c)
		return err
	}
	// A round trip, so the input is in before the call returns.
	_, err = xproto.GetInputFocus(c).Reply()
	return err
}

func (x *x11) Pointer(_ context.Context, display uint32) (float64, float64, error) {
	c, err := x.open()
	if err != nil {
		return 0, 0, err
	}
	m, err := x.find(c, display)
	if err != nil {
		x.drop(c)
		return 0, 0, err
	}
	p, err := xproto.QueryPointer(c, x.root).Reply()
	if err != nil {
		x.drop(c)
		return 0, 0, err
	}
	return float64(int(p.RootX) - m.x), float64(int(p.RootY) - m.y), nil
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

func xButton(b inabav1.DesktopButton) byte {
	switch b {
	case inabav1.DesktopButton_DESKTOP_BUTTON_MIDDLE:
		return 2
	case inabav1.DesktopButton_DESKTOP_BUTTON_RIGHT:
		return 3
	}
	return 1
}

func (i inputX) button(b inabav1.DesktopButton, down bool) error {
	typ := byte(xButtonRelease)
	if down {
		typ = xButtonPress
	}
	i.fake(typ, xButton(b), 0, 0)
	return nil
}

// wheel presses the wheel's buttons: 4 up, 5 down, 6 left, 7 right, a line each.
func (i inputX) wheel(dx, dy int) error {
	for _, w := range []struct {
		n        int
		neg, pos byte
	}{{dy, 4, 5}, {dx, 6, 7}} {
		b := w.pos
		if w.n < 0 {
			b = w.neg
		}
		for range max(w.n, -w.n) {
			i.fake(xButtonPress, b, 0, 0)
			i.fake(xButtonRelease, b, 0, 0)
		}
	}
	return nil
}

func (i inputX) text(syms []uint32) error {
	for _, sym := range syms {
		if err := i.tap(sym, nil, inabav1.DesktopKey_ACTION_PRESS); err != nil {
			return err
		}
	}
	return nil
}

func (i inputX) flush() error {
	_, err := xproto.GetInputFocus(i.c).Reply()
	return err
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
func (i inputX) hold(names []string) (func() error, error) {
	if err := i.keymap(); err != nil {
		return nil, err
	}
	var held []xproto.Keycode
	for _, n := range names {
		if sym, ok := modifierSym(n); ok {
			if code, _, ok := i.code(xproto.Keysym(sym)); ok {
				i.fake(xKeyPress, byte(code), 0, 0)
				held = append(held, code)
			}
		}
	}
	return func() error {
		for _, code := range slices.Backward(held) {
			i.fake(xKeyRelease, byte(code), 0, 0)
		}
		return nil
	}, nil
}

// tap presses the key that gives sym. A character the layout lacks is lent a spare key for the
// press, as xdotool does.
// shortcut: an app that has not caught up with the lent mapping may see the key it had; a
// short wait covers most, an input method is the sure way.
func (i inputX) tap(key uint32, mods []string, action inabav1.DesktopKey_Action) error {
	if err := i.keymap(); err != nil {
		return err
	}
	sym := xproto.Keysym(key)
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
