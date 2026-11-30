//go:build windows

package desktop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// Windows' own desktop, through GDI for the picture and SendInput for input: no app is needed,
// so any Windows host has one.
// shortcut: GDI copies the screen on the CPU, about 30 frames a second at 1080p; the Desktop
// Duplication API is the faster way once that is too slow.

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")
	shcore = windows.NewLazySystemDLL("shcore.dll")

	setDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	enumDisplayMonitors    = user32.NewProc("EnumDisplayMonitors")
	getMonitorInfo         = user32.NewProc("GetMonitorInfoW")
	getDC                  = user32.NewProc("GetDC")
	releaseDC              = user32.NewProc("ReleaseDC")
	getCursorInfo          = user32.NewProc("GetCursorInfo")
	getIconInfo            = user32.NewProc("GetIconInfo")
	drawIconEx             = user32.NewProc("DrawIconEx")
	sendInput              = user32.NewProc("SendInput")
	getSystemMetrics       = user32.NewProc("GetSystemMetrics")
	vkKeyScan              = user32.NewProc("VkKeyScanW")
	getDpiForMonitor       = shcore.NewProc("GetDpiForMonitor")
	createCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	createDIBSection       = gdi32.NewProc("CreateDIBSection")
	selectObject           = gdi32.NewProc("SelectObject")
	deleteObject           = gdi32.NewProc("DeleteObject")
	deleteDC               = gdi32.NewProc("DeleteDC")
	stretchBlt             = gdi32.NewProc("StretchBlt")
	setStretchBltMode      = gdi32.NewProc("SetStretchBltMode")
	setBrushOrgEx          = gdi32.NewProc("SetBrushOrgEx")
	gdiFlush               = gdi32.NewProc("GdiFlush")
)

func init() {
	// Per-monitor DPI aware, the process sees displays and the pointer in real pixels, not scaled ones.
	setDpiAwarenessContext.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, -4
	Register(gdi{})
}

type gdi struct{}

type rect struct{ Left, Top, Right, Bottom int32 }

type monitorInfoEx struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
	Device        [32]uint16
}

type monitor struct {
	id      uint32
	r       rect
	primary bool
	dpi     uint32
}

func (m monitor) size() (int, int) { return int(m.r.Right - m.r.Left), int(m.r.Bottom - m.r.Top) }

var (
	monMu    sync.Mutex
	monFound []monitor
	// One callback for the process: Windows has room for only so many.
	monCallback = windows.NewCallback(func(h, _, _, _ uintptr) uintptr {
		mi := monitorInfoEx{Size: uint32(unsafe.Sizeof(monitorInfoEx{}))}
		if r, _, _ := getMonitorInfo.Call(h, uintptr(unsafe.Pointer(&mi))); r == 0 {
			return 1
		}
		// \\.\DISPLAY2 is display 2, for as long as it stays connected.
		name := windows.UTF16ToString(mi.Device[:])
		id, _ := strconv.Atoi(strings.TrimLeftFunc(name, func(r rune) bool { return r < '0' || r > '9' }))
		if id <= 0 {
			id = len(monFound) + 1
		}
		dpiX, dpiY := uint32(96), uint32(96)
		getDpiForMonitor.Call(h, 0, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY)))
		monFound = append(monFound, monitor{id: uint32(id), r: mi.Monitor, primary: mi.Flags&1 != 0, dpi: dpiX})
		return 1
	})
)

func monitors() ([]monitor, error) {
	monMu.Lock()
	defer monMu.Unlock()
	monFound = nil
	if r, _, err := enumDisplayMonitors.Call(0, 0, monCallback, 0); r == 0 {
		return nil, fmt.Errorf("listing the displays: %w", err)
	}
	if len(monFound) == 0 {
		return nil, errors.New("this Windows session shows no display")
	}
	return monFound, nil
}

// find is the display with id, or the primary one, as the macOS app does.
func find(id uint32) (monitor, error) {
	ms, err := monitors()
	if err != nil {
		return monitor{}, err
	}
	for _, m := range ms {
		if m.id == id {
			return m, nil
		}
	}
	for _, m := range ms {
		if m.primary {
			return m, nil
		}
	}
	return ms[0], nil
}

func (gdi) Displays(context.Context) ([]*inabav1.DesktopDisplay, error) {
	ms, err := monitors()
	if err != nil {
		return nil, err
	}
	out := make([]*inabav1.DesktopDisplay, len(ms))
	for i, m := range ms {
		w, h := m.size()
		out[i] = &inabav1.DesktopDisplay{
			Id: m.id, Name: fmt.Sprintf("Display %d", m.id), Width: uint32(w), Height: uint32(h),
			Scale: float64(m.dpi) / 96, X: m.r.Left, Y: m.r.Top, Primary: m.primary,
		}
	}
	return out, nil
}

// A service runs in session 0, which has no desktop to see or drive.
func (gdi) Permissions(context.Context) (*inabav1.DesktopPermissions, error) {
	var session uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) == nil && session == 0 {
		return &inabav1.DesktopPermissions{
			Capture: inabav1.DesktopPermission_DESKTOP_PERMISSION_DENIED, Input: inabav1.DesktopPermission_DESKTOP_PERMISSION_DENIED,
			Hint: "inaba runs as a service, which has no desktop: run it signed in, as the user whose desktop it shows.",
		}, nil
	}
	return &inabav1.DesktopPermissions{Capture: inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED, Input: inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED}, nil
}

// scaled is w by h with its long side at most limit, which zero leaves as it is.
func scaled(w, h, limit int) (int, int) {
	long := max(w, h)
	if limit <= 0 || long <= limit {
		return w, h
	}
	k := float64(limit) / float64(long)
	return max(1, int(math.Round(float64(w)*k))), max(1, int(math.Round(float64(h)*k)))
}

type bitmapInfoHeader struct {
	Size                        uint32
	Width, Height               int32
	Planes, BitCount            uint16
	Compression, SizeImage      uint32
	XPerMeter, YPerMeter        int32
	ColorsUsed, ColorsImportant uint32
}

type cursorInfo struct {
	Size, Flags uint32
	Cursor      uintptr
	X, Y        int32
}

type iconInfo struct {
	Icon        int32
	XHot, YHot  uint32
	Mask, Color uintptr
}

// grabber copies a display into a bitmap of its own, kept between frames of one size.
type grabber struct {
	screen, mem, bmp, old uintptr
	bits                  unsafe.Pointer
	w, h                  int
}

func newGrabber() (*grabber, error) {
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		return nil, errors.New("could not open the screen: this Windows session has no desktop")
	}
	mem, _, _ := createCompatibleDC.Call(screen)
	if mem == 0 {
		releaseDC.Call(0, screen)
		return nil, errors.New("could not open the screen")
	}
	setStretchBltMode.Call(mem, 4) // HALFTONE, which scales down without dropping lines
	setBrushOrgEx.Call(mem, 0, 0, 0)
	return &grabber{screen: screen, mem: mem}, nil
}

func (g *grabber) close() {
	g.free()
	deleteDC.Call(g.mem)
	releaseDC.Call(0, g.screen)
}

func (g *grabber) free() {
	if g.bmp != 0 {
		selectObject.Call(g.mem, g.old)
		deleteObject.Call(g.bmp)
		g.bmp, g.bits, g.w, g.h = 0, nil, 0, 0
	}
}

func (g *grabber) grab(m monitor, limit int, cursor bool) (*Frame, error) {
	sw, sh := m.size()
	w, h := scaled(sw, sh, limit)
	if w != g.w || h != g.h {
		g.free()
		bi := bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32} // top-down BGRA
		bi.Size = uint32(unsafe.Sizeof(bi))
		var bits unsafe.Pointer
		bmp, _, err := createDIBSection.Call(g.screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
		if bmp == 0 {
			return nil, fmt.Errorf("could not make a %dx%d picture: %w", w, h, err)
		}
		g.old, _, _ = selectObject.Call(g.mem, bmp)
		g.bmp, g.bits, g.w, g.h = bmp, bits, w, h
	}
	const srcCopy = 0x00CC0020
	if r, _, err := stretchBlt.Call(g.mem, 0, 0, uintptr(w), uintptr(h), g.screen, uintptr(m.r.Left), uintptr(m.r.Top), uintptr(sw), uintptr(sh), srcCopy); r == 0 {
		return nil, fmt.Errorf("could not copy the screen (locked, or a secure prompt is up): %w", err)
	}
	if cursor {
		g.cursor(m, float64(w)/float64(sw))
	}
	gdiFlush.Call()
	return &Frame{
		DisplayID: m.id, Width: w, Height: h, Stride: w * 4, Format: inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA,
		Data: unsafe.Slice((*byte)(g.bits), w*h*4), TimestampNS: uint64(time.Now().UnixNano()),
	}, nil
}

// cursor draws the pointer where it is, as the screen copy leaves it out.
func (g *grabber) cursor(m monitor, k float64) {
	ci := cursorInfo{Size: uint32(unsafe.Sizeof(cursorInfo{}))}
	if r, _, _ := getCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r == 0 || ci.Flags&1 == 0 {
		return
	}
	var ii iconInfo
	if r, _, _ := getIconInfo.Call(ci.Cursor, uintptr(unsafe.Pointer(&ii))); r != 0 {
		for _, b := range []uintptr{ii.Mask, ii.Color} {
			if b != 0 {
				deleteObject.Call(b)
			}
		}
	}
	x := int32(float64(ci.X-m.r.Left)*k) - int32(ii.XHot)
	y := int32(float64(ci.Y-m.r.Top)*k) - int32(ii.YHot)
	drawIconEx.Call(g.mem, uintptr(x), uintptr(y), ci.Cursor, 0, 0, 0, 0, 3) // DI_NORMAL
}

func (gdi) Screenshot(_ context.Context, req *inabav1.DesktopScreenshot) (*Frame, error) {
	m, err := find(req.DisplayId)
	if err != nil {
		return nil, err
	}
	g, err := newGrabber()
	if err != nil {
		return nil, err
	}
	defer g.close()
	f, err := g.grab(m, int(req.MaxDimension), true)
	if err != nil {
		return nil, err
	}
	f.Data = append([]byte(nil), f.Data...)
	return f, nil
}

func (gdi) Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*Frame)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g, err := newGrabber()
	if err != nil {
		return err
	}
	defer g.close()
	fps := time.Duration(req.MaxFps)
	if fps == 0 {
		fps = 30
	}
	tick := time.NewTicker(time.Second / fps)
	defer tick.Stop()
	shown := false
	for {
		m, err := find(req.DisplayId)
		if err == nil {
			var f *Frame
			if f, err = g.grab(m, int(req.MaxDimension), req.ShowCursor); err == nil {
				sink(f)
				shown = true
			}
		}
		// The lock screen and UAC's prompt cannot be copied: the stream waits them out once it has shown the screen.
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

// Input, as SendInput takes it.

const (
	inputMouse, inputKeyboard = 0, 1

	mMove, mWheel, mHWheel, mVirtualDesk, mAbsolute = 0x0001, 0x0800, 0x1000, 0x4000, 0x8000

	kExtended, kUp, kUnicode = 0x1, 0x2, 0x4
)

type mouseInput struct {
	DX, DY            int32
	Data, Flags, Time uint32
	Extra             uintptr
}

type keyInput struct {
	VK, Scan    uint16
	Flags, Time uint32
	Extra       uintptr
}

// input is Windows' INPUT: its union is as big as its largest member, the mouse's.
type input struct {
	Type uint32
	M    mouseInput
}

func mouse(dx, dy int32, data, flags uint32) input {
	return input{Type: inputMouse, M: mouseInput{DX: dx, DY: dy, Data: data, Flags: flags}}
}

func key(vk, scan uint16, flags uint32) input {
	in := input{Type: inputKeyboard}
	*(*keyInput)(unsafe.Pointer(&in.M)) = keyInput{VK: vk, Scan: scan, Flags: flags}
	return in
}

func send(ins ...input) error {
	if len(ins) == 0 {
		return nil
	}
	if n, _, err := sendInput.Call(uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0])); int(n) != len(ins) {
		return fmt.Errorf("Windows took no input: %w", err)
	}
	return nil
}

// at moves the pointer to a place on a display, in its pixels.
func at(display uint32, x, y float64) (input, error) {
	m, err := find(display)
	if err != nil {
		return input{}, err
	}
	metric := func(i uintptr) float64 { r, _, _ := getSystemMetrics.Call(i); return float64(int32(r)) }
	vx, vy, vw, vh := metric(76), metric(77), max(2, metric(78)), max(2, metric(79)) // the virtual screen
	nx := (float64(m.r.Left) + x - vx) * 65535 / (vw - 1)
	ny := (float64(m.r.Top) + y - vy) * 65535 / (vh - 1)
	return mouse(int32(math.Round(nx)), int32(math.Round(ny)), 0, mMove|mAbsolute|mVirtualDesk), nil
}

func buttons(b inabav1.DesktopButton) (down, up uint32) {
	switch b {
	case inabav1.DesktopButton_DESKTOP_BUTTON_RIGHT:
		return 0x0008, 0x0010
	case inabav1.DesktopButton_DESKTOP_BUTTON_MIDDLE:
		return 0x0020, 0x0040
	default:
		return 0x0002, 0x0004
	}
}

// held presses the named modifiers, and gives what lets them go again.
func held(names []string) (down, up []input) {
	for _, n := range names {
		var vk uint16
		switch strings.ToLower(n) {
		case "shift":
			vk = 0x10
		case "control", "ctrl":
			vk = 0x11
		case "alt", "option":
			vk = 0x12
		case "meta", "command", "cmd", "win":
			vk = 0x5B
		default:
			continue
		}
		down = append(down, key(vk, 0, 0))
		up = append([]input{key(vk, 0, kUp)}, up...)
	}
	return down, up
}

// Named keys' virtual-key codes; extended ones are the arrows and the block above them.
var named = map[string]struct {
	vk  uint16
	ext bool
}{
	"Enter": {0x0D, false}, "Return": {0x0D, false}, "Tab": {0x09, false}, "Space": {0x20, false},
	"Backspace": {0x08, false}, "Escape": {0x1B, false}, "Delete": {0x2E, true}, "Insert": {0x2D, true},
	"ArrowLeft": {0x25, true}, "ArrowUp": {0x26, true}, "ArrowRight": {0x27, true}, "ArrowDown": {0x28, true},
	"Home": {0x24, true}, "End": {0x23, true}, "PageUp": {0x21, true}, "PageDown": {0x22, true},
	"F1": {0x70, false}, "F2": {0x71, false}, "F3": {0x72, false}, "F4": {0x73, false}, "F5": {0x74, false}, "F6": {0x75, false},
	"F7": {0x76, false}, "F8": {0x77, false}, "F9": {0x78, false}, "F10": {0x79, false}, "F11": {0x7A, false}, "F12": {0x7B, false},
}

func (gdi) Input(_ context.Context, in *inabav1.DesktopInput) error {
	d := in.DisplayId
	switch e := in.Event.(type) {
	case *inabav1.DesktopInput_Move:
		mv, err := at(d, e.Move.X, e.Move.Y)
		if err != nil {
			return err
		}
		return send(mv)
	case *inabav1.DesktopInput_Click:
		c := e.Click
		mv, err := at(d, c.X, c.Y)
		if err != nil {
			return err
		}
		down, up := buttons(c.Button)
		hold, release := held(c.Modifiers)
		ins := append([]input{mv}, hold...)
		for range max(1, c.Count) {
			ins = append(ins, mouse(0, 0, 0, down), mouse(0, 0, 0, up))
		}
		return send(append(ins, release...)...)
	case *inabav1.DesktopInput_Drag:
		g := e.Drag
		from, err := at(d, g.FromX, g.FromY)
		if err != nil {
			return err
		}
		down, up := buttons(g.Button)
		if err := send(from, mouse(0, 0, 0, down)); err != nil {
			return err
		}
		for k := 1; k <= 10; k++ {
			t := float64(k) / 10
			mv, _ := at(d, g.FromX+(g.ToX-g.FromX)*t, g.FromY+(g.ToY-g.FromY)*t)
			_ = send(mv)
			time.Sleep(8 * time.Millisecond)
		}
		return send(mouse(0, 0, 0, up))
	case *inabav1.DesktopInput_Key:
		return pressKey(e.Key)
	case *inabav1.DesktopInput_Type:
		return typeText(e.Type.Text)
	case *inabav1.DesktopInput_Scroll:
		s := e.Scroll
		mv, err := at(d, s.X, s.Y)
		if err != nil {
			return err
		}
		ins := []input{mv}
		// A notch is 120; Windows' wheel turns up for positive, so down is negative.
		if s.Dy != 0 {
			ins = append(ins, mouse(0, 0, uint32(int32(-s.Dy*120)), mWheel))
		}
		if s.Dx != 0 {
			ins = append(ins, mouse(0, 0, uint32(int32(s.Dx*120)), mHWheel))
		}
		return send(ins...)
	}
	return errors.New("no input given")
}

func pressKey(k *inabav1.DesktopKey) error {
	mods := k.Modifiers
	var vk uint16
	var flags uint32
	if n, ok := named[k.Key]; ok {
		vk = n.vk
		if n.ext {
			flags = kExtended
		}
	} else if r := []rune(k.Key); len(r) == 1 {
		// The key that types the character on this layout, with the shift it needs.
		res, _, _ := vkKeyScan.Call(uintptr(r[0]))
		if int16(res) == -1 {
			if len(mods) == 0 {
				return typeText(k.Key)
			}
			return fmt.Errorf("no key types %q on this keyboard layout", k.Key)
		}
		vk = uint16(res & 0xFF)
		if res&0x100 != 0 {
			mods = append(mods, "shift")
		}
	} else {
		return fmt.Errorf("no key %s", k.Key)
	}
	hold, release := held(mods)
	switch k.Action {
	case inabav1.DesktopKey_ACTION_DOWN:
		return send(append(hold, key(vk, 0, flags))...)
	case inabav1.DesktopKey_ACTION_UP:
		return send(append([]input{key(vk, 0, flags|kUp)}, release...)...)
	}
	ins := append(hold, key(vk, 0, flags), key(vk, 0, flags|kUp))
	return send(append(ins, release...)...)
}

// typeText types text as it is, whatever the layout; a line break is Enter, which more apps take.
func typeText(text string) error {
	var ins []input
	for _, u := range utf16.Encode([]rune(text)) {
		switch u {
		case '\r':
			continue
		case '\n':
			ins = append(ins, key(0x0D, 0, 0), key(0x0D, 0, kUp))
		default:
			ins = append(ins, key(0, u, kUnicode), key(0, u, kUnicode|kUp))
		}
	}
	return send(ins...)
}
