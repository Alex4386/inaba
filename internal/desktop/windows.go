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
	getCursorPos           = user32.NewProc("GetCursorPos")
	getIconInfo            = user32.NewProc("GetIconInfo")
	loadCursor             = user32.NewProc("LoadCursorW")
	drawIconEx             = user32.NewProc("DrawIconEx")
	sendInput              = user32.NewProc("SendInput")
	getSystemMetrics       = user32.NewProc("GetSystemMetrics")
	vkKeyScan              = user32.NewProc("VkKeyScanW")
	openInputDesktop       = user32.NewProc("OpenInputDesktop")
	getThreadDesktop       = user32.NewProc("GetThreadDesktop")
	setThreadDesktop       = user32.NewProc("SetThreadDesktop")
	closeDesktop           = user32.NewProc("CloseDesktop")
	getUserObjectInfo      = user32.NewProc("GetUserObjectInformationW")
	getDpiForMonitor       = shcore.NewProc("GetDpiForMonitor")
	createCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	createDIBSection       = gdi32.NewProc("CreateDIBSection")
	selectObject           = gdi32.NewProc("SelectObject")
	deleteObject           = gdi32.NewProc("DeleteObject")
	deleteDC               = gdi32.NewProc("DeleteDC")
	getObject              = gdi32.NewProc("GetObjectW")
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

// sysCursors are the system's own pointers by handle, as the CSS keyword each is: GetCursorInfo gives the handle
// LoadCursor does for each.
var sysCursors = sync.OnceValue(func() map[uintptr]string {
	out := map[uintptr]string{}
	for id, css := range map[uintptr]string{32512: "default", 32513: "text", 32514: "wait", 32515: "crosshair", 32642: "nwse-resize",
		32643: "nesw-resize", 32644: "ew-resize", 32645: "ns-resize", 32646: "move", 32648: "not-allowed", 32649: "pointer",
		32650: "progress", 32651: "help"} { // IDC_ARROW, IDC_IBEAM, ...
		if h, _, _ := loadCursor.Call(0, id); h != 0 {
			out[h] = css
		}
	}
	return out
})

// pointerSent is the pointer a capture sent last: its handle, which stands for its image, and that image's serial
// and hot spot.
type pointerSent struct {
	handle     uintptr
	serial     uint64
	hotX, hotY uint32
}

// pointer is the pointer apart from the picture, with its image only when it is not the one sent before; nil when
// Windows does not say.
// shortcut: an animated pointer (the busy one) is sent as its first frame.
func (s *pointerSent) pointer(m monitor) *inabav1.DesktopCursor {
	ci := cursorInfo{Size: uint32(unsafe.Sizeof(cursorInfo{}))}
	if r, _, _ := getCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r == 0 {
		return nil
	}
	w, h := m.size()
	x, y := int(ci.X-m.r.Left), int(ci.Y-m.r.Top)
	out := &inabav1.DesktopCursor{X: float64(x), Y: float64(y), Visible: ci.Flags&1 != 0 && ci.Cursor != 0 && x >= 0 && y >= 0 && x < w && y < h}
	if ci.Cursor != 0 && ci.Cursor != s.handle {
		if img, hx, hy := cursorImage(ci.Cursor); img != nil {
			s.handle, s.hotX, s.hotY = ci.Cursor, hx, hy
			s.serial++
			out.Image = img
		}
	}
	out.Serial, out.HotX, out.HotY, out.Css = s.serial, s.hotX, s.hotY, sysCursors()[s.handle]
	return out
}

type bitmapObject struct {
	Type, Width, Height, WidthBytes int32
	Planes, BitsPixel               uint16
	Bits                            uintptr
}

// cursorImage is a pointer's image as PNG, and its hot spot. It is drawn twice, on black and on white, as DrawIconEx
// draws any kind of pointer: what of the background shows through is its alpha.
func cursorImage(cur uintptr) (img []byte, hotX, hotY uint32) {
	var ii iconInfo
	if r, _, _ := getIconInfo.Call(cur, uintptr(unsafe.Pointer(&ii))); r == 0 {
		return nil, 0, 0
	}
	defer func() {
		for _, b := range []uintptr{ii.Mask, ii.Color} {
			if b != 0 {
				deleteObject.Call(b)
			}
		}
	}()
	var bm bitmapObject
	b := ii.Color
	if b == 0 {
		b = ii.Mask
	}
	if r, _, _ := getObject.Call(b, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 {
		return nil, 0, 0
	}
	w, h := int(bm.Width), int(bm.Height)
	if ii.Color == 0 {
		// A monochrome pointer's mask is its AND half over its XOR half.
		h /= 2
	}
	if w <= 0 || h <= 0 || w > 256 || h > 256 {
		return nil, 0, 0
	}
	dc, _, _ := createCompatibleDC.Call(0)
	if dc == 0 {
		return nil, 0, 0
	}
	defer deleteDC.Call(dc)
	bi := bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := createDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		return nil, 0, 0
	}
	defer deleteObject.Call(bmp)
	old, _, _ := selectObject.Call(dc, bmp)
	defer selectObject.Call(dc, old)
	pix := unsafe.Slice((*byte)(bits), w*h*4)
	on := func(bg byte) []byte {
		for i := range pix {
			pix[i] = bg
		}
		drawIconEx.Call(dc, 0, 0, cur, uintptr(w), uintptr(h), 0, 0, 3) // DI_NORMAL
		gdiFlush.Call()
		return append([]byte(nil), pix...)
	}
	black, white := on(0), on(255)
	return cursorPNG(w, h, unblend(black, white)), ii.XHot, ii.YHot
}

// unblend is the straight-alpha RGBA of a picture drawn on black and on white (BGRA each): a pixel's alpha is how
// little of the background shows through. One that inverts what is under it, as the old I-beam does, is black.
func unblend(black, white []byte) []byte {
	out := make([]byte, len(black))
	for i := 0; i+3 < len(black); i += 4 {
		through := int(white[i+1]) - int(black[i+1])
		if through < 0 {
			out[i+3] = 255
			continue
		}
		a := 255 - through
		out[i+3] = byte(a)
		if a > 0 {
			for c := range 3 {
				out[i+c] = byte(min(255, int(black[i+2-c])*255/a))
			}
		}
	}
	return out
}

// onInput keeps a locked thread on the desktop taking input, as Chrome Remote Desktop's
// ScopedThreadDesktop does. A process allowed to open it (inaba-desktop-helper's agent, run as
// SYSTEM) so sees and drives the lock screen, UAC's prompt and Ctrl+Alt+Del's screen; the host,
// which is not, cannot open it then and stays where it is.
type onInput struct{ first, cur uintptr }

func newOnInput() *onInput {
	first, _, _ := getThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	return &onInput{first: first}
}

// deskName is a desktop's name, such as Default or Winlogon.
func deskName(h uintptr) string {
	var buf [64]uint16
	var need uint32
	getUserObjectInfo.Call(h, 2, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&need))) // UOI_NAME
	return windows.UTF16ToString(buf[:])
}

// follow moves the thread to the desktop taking input when it is another, calling release first:
// a thread with a DC open on its desktop cannot leave it. It says whether release was called.
func (t *onInput) follow(release func()) bool {
	const access = windows.GENERIC_READ | windows.GENERIC_WRITE | windows.GENERIC_EXECUTE
	h, _, _ := openInputDesktop.Call(0, 0, access)
	if h == 0 {
		return false
	}
	here := t.cur
	if here == 0 {
		here = t.first
	}
	if strings.EqualFold(deskName(h), deskName(here)) {
		closeDesktop.Call(h)
		return false
	}
	if release != nil {
		release()
	}
	if r, _, _ := setThreadDesktop.Call(h); r == 0 {
		closeDesktop.Call(h)
		return release != nil
	}
	if t.cur != 0 {
		closeDesktop.Call(t.cur)
	}
	t.cur = h
	return release != nil
}

// back puts the thread on its first desktop again.
func (t *onInput) back() {
	if t.cur != 0 {
		setThreadDesktop.Call(t.first)
		closeDesktop.Call(t.cur)
		t.cur = 0
	}
}

// onInputDesktop runs do on a thread on the desktop taking input, and puts the thread back before
// Go may run others on it.
func onInputDesktop(do func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	on := newOnInput()
	defer on.back()
	on.follow(nil)
	return do()
}

func (gdi) Screenshot(_ context.Context, req *inabav1.DesktopScreenshot) (f *Frame, err error) {
	err = onInputDesktop(func() error {
		m, err := find(req.DisplayId)
		if err != nil {
			return err
		}
		g, err := newGrabber()
		if err != nil {
			return err
		}
		defer g.close()
		if f, err = g.grab(m, int(req.MaxDimension), true); err != nil {
			return err
		}
		f.Data = append([]byte(nil), f.Data...)
		return nil
	})
	return f, err
}

func (gdi) Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*Frame)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Deferred first, so the grabber is closed before the thread goes back.
	on := newOnInput()
	defer on.back()
	var g *grabber
	defer func() {
		if g != nil {
			g.close()
		}
	}()
	release := func() {
		if g != nil {
			g.close()
			g = nil
		}
	}
	fps := time.Duration(req.MaxFps)
	if fps == 0 {
		fps = 30
	}
	tick := time.NewTicker(time.Second / fps)
	defer tick.Stop()
	shown := false
	var sent pointerSent
	for {
		on.follow(release)
		var err error
		if g == nil {
			if g, err = newGrabber(); err != nil && !shown {
				return err
			}
		}
		var m monitor
		if g != nil {
			m, err = find(req.DisplayId)
		}
		if err == nil {
			var f *Frame
			if f, err = g.grab(m, int(req.MaxDimension), req.ShowCursor && !req.CursorApart); err == nil {
				if req.CursorApart {
					f.Cursor = sent.pointer(m)
				}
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
		return whyRefused(err)
	}
	return nil
}

// whyRefused reads what refused needs: the desktop taking input, and who runs the window in front.
func whyRefused(err error) error {
	name := ""
	if h, _, _ := openInputDesktop.Call(0, 0, 1); h != 0 { // DESKTOP_READOBJECTS
		name = deskName(h)
		closeDesktop.Call(h)
	}
	var front uint32
	var pid uint32
	if w := windows.GetForegroundWindow(); w != 0 {
		if _, e := windows.GetWindowThreadProcessId(w, &pid); e == nil {
			if p, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); e == nil {
				var t windows.Token
				if windows.OpenProcessToken(p, windows.TOKEN_QUERY, &t) == nil {
					front = integrity(t)
					t.Close()
				}
				windows.CloseHandle(p)
			}
		}
	}
	return refused(name, front, integrity(windows.GetCurrentProcessToken()), err)
}

// integrity is a token's integrity level, the last part of its mandatory label; 0 when unknown.
func integrity(t windows.Token) uint32 {
	var n uint32
	_ = windows.GetTokenInformation(t, windows.TokenIntegrityLevel, nil, 0, &n)
	if n == 0 {
		return 0
	}
	b := make([]byte, n)
	if windows.GetTokenInformation(t, windows.TokenIntegrityLevel, &b[0], n, &n) != nil {
		return 0
	}
	sid := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&b[0])).Label.Sid
	return sid.SubAuthority(uint32(sid.SubAuthorityCount()) - 1)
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
	"Shift": {0x10, false}, "Control": {0x11, false}, "Alt": {0x12, false}, "Meta": {0x5B, false},
}

func (gdi) Input(_ context.Context, in *inabav1.DesktopInput) error {
	return onInputDesktop(func() error { return inject(in) })
}

func inject(in *inabav1.DesktopInput) error {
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
		down, up := buttons(c.Button)
		switch c.Action {
		case inabav1.DesktopKey_ACTION_DOWN:
			return send(mouse(0, 0, 0, down))
		case inabav1.DesktopKey_ACTION_UP:
			return send(mouse(0, 0, 0, up))
		}
		mv, err := at(d, c.X, c.Y)
		if err != nil {
			return err
		}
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

func (gdi) Pointer(_ context.Context, display uint32) (x, y float64, err error) {
	err = onInputDesktop(func() error {
		m, err := find(display)
		if err != nil {
			return err
		}
		var p struct{ X, Y int32 }
		if r, _, err := getCursorPos.Call(uintptr(unsafe.Pointer(&p))); r == 0 {
			return fmt.Errorf("could not read where the pointer is: %w", err)
		}
		x, y = float64(p.X-m.r.Left), float64(p.Y-m.r.Top)
		return nil
	})
	return x, y, err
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
