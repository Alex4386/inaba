package desktop

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// This package's tests take displays apart from the desktop module's, which run at the same time and look at whether a
// display they stopped is gone.
func init() { firstDisplay = 299 }

// A headless display of its own is made at the size asked, seen and driven as any X display, and taken down with the
// session it ran.
func TestAHeadlessDesktopIsMadeAndTakenDown(t *testing.T) {
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	marker := t.TempDir() + "/ran"
	h, err := StartHeadless("", nil, 1280, 720, "echo \"$DISPLAY\" > "+marker+"; exec sleep 600")
	if err != nil {
		t.Fatal(err)
	}
	d := X11(h.Display)
	ctx := context.Background()
	ds, err := d.Displays(ctx)
	if err != nil || len(ds) != 1 || ds[0].Width != 1280 || ds[0].Height != 720 {
		t.Fatalf("displays %v, %v", ds, err)
	}
	if p, _ := d.Permissions(ctx); p.Capture != inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED || p.Input != inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED {
		t.Fatalf("permissions %v", p)
	}
	if _, err := d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: ds[0].Id, MaxDimension: 320}); err != nil {
		t.Fatal(err)
	}
	// The session runs in it, and dies with it.
	var said []byte
	for range 100 {
		if said, _ = os.ReadFile(marker); len(said) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if strings.TrimSpace(string(said)) != h.Display {
		t.Fatalf("the session saw DISPLAY %q, want %q", said, h.Display)
	}
	h.Stop()
	if _, err := X11(h.Display).Displays(ctx); err == nil {
		t.Fatal("the display outlived Stop")
	}
	group := h.session.Process.Pid
	for i := 0; syscall.Kill(-group, 0) == nil; i++ {
		if i == 100 {
			t.Fatal("the session outlived Stop")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// One made again on the display it had is there, so what was given that DISPLAY finds it; a display taken gives way
// to a free one.
func TestAHeadlessDesktopComesBackOnItsDisplay(t *testing.T) {
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	a, err := StartHeadless("", nil, 640, 480, "exec sleep 600")
	if err != nil {
		t.Fatal(err)
	}
	display := a.Display
	b, err := StartHeadless(display, nil, 640, 480, "exec sleep 600")
	if err != nil {
		t.Fatal(err)
	}
	if b.Display == display {
		t.Fatalf("two on %s", display)
	}
	b.Stop()
	a.Stop()
	c, err := StartHeadless(display, nil, 640, 480, "exec sleep 600")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	if c.Display != display {
		t.Fatalf("made again on %s, not %s", c.Display, display)
	}
}

// A display held for another is not taken for a new one.
func TestAHeadlessDesktopKeepsOffTheDisplaysHeld(t *testing.T) {
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	a, err := StartHeadless("", nil, 640, 480, "")
	if err != nil {
		t.Fatal(err)
	}
	a.Stop()
	b, err := StartHeadless("", []string{a.Display}, 640, 480, "")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	if b.Display == a.Display {
		t.Fatalf("made on %s, held for another", b.Display)
	}
}

// The session's programs and this process's own connections leave a display unused; a program another started on it
// uses it.
func TestAHeadlessDesktopIsInUseWhileAnotherProgramIsOnIt(t *testing.T) {
	if on := os.Getenv("INABA_TEST_X_CLIENT"); on != "" {
		// A program on the display: it says so in the file named, and holds it until killed.
		if c, err := xgb.NewConn(); err == nil {
			defer c.Close()
			_ = os.WriteFile(on, nil, 0o600)
			time.Sleep(time.Minute)
		}
		return
	}
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	dir := t.TempDir()
	on := func(name string) {
		for range 100 {
			if _, err := os.Stat(dir + "/" + name); err == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s did not reach the display", name)
	}
	self := " -test.run=^TestAHeadlessDesktopIsInUseWhileAnotherProgramIsOnIt$"
	h, err := StartHeadless("", nil, 640, 480, "INABA_TEST_X_CLIENT="+dir+"/session exec "+os.Args[0]+self)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Stop()
	on("session")
	if _, err := X11(h.Display).Displays(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.InUse() {
		t.Fatal("in use with only the session and this process on it")
	}
	other := exec.Command(os.Args[0], strings.TrimSpace(self))
	other.Env = append(os.Environ(), "DISPLAY="+h.Display, "INABA_TEST_X_CLIENT="+dir+"/other")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Process.Kill(); _ = other.Wait() }()
	on("other")
	if !h.InUse() {
		t.Fatal("not in use with another program on it")
	}
}

// Asked for apart, the pointer comes beside the picture: its image once a serial, again when it changes, and its name
// as the CSS keyword it is.
func TestTheX11PointerIsSentApart(t *testing.T) {
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	h, err := StartHeadless("", nil, 320, 240, "exec sleep 600")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Stop()
	c, err := xgb.NewConnDisplay(h.Display)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := xfixes.Init(c); err != nil {
		t.Skip("no XFIXES:", err)
	}
	if _, err := xfixes.QueryVersion(c, 4, 0).Reply(); err != nil {
		t.Fatal(err)
	}
	root := xproto.Setup(c).DefaultScreen(c).Root
	font, _ := xproto.NewFontId(c)
	if err := xproto.OpenFontChecked(c, font, uint16(len("cursor")), "cursor").Check(); err != nil {
		t.Fatal(err)
	}
	// The root window's pointer, from the cursor font, named as Xcursor names those it loads.
	point := func(glyph uint16, name string) {
		cur, _ := xproto.NewCursorId(c)
		if err := xproto.CreateGlyphCursorChecked(c, cur, font, font, glyph, glyph+1, 0, 0, 0, 0xffff, 0xffff, 0xffff).Check(); err != nil {
			t.Fatal(err)
		}
		xfixes.SetCursorName(c, cur, uint16(len(name)), name)
		if err := xproto.ChangeWindowAttributesChecked(c, root, xproto.CwCursor, []uint32{uint32(cur)}).Check(); err != nil {
			t.Fatal(err)
		}
	}
	point(68, "left_ptr")
	d := X11(h.Display)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	frames := make(chan *inabav1.DesktopCursor, 100)
	go func() {
		_ = d.Capture(ctx, &inabav1.DesktopCaptureStart{DisplayId: 1, MaxFps: 30, ShowCursor: true, CursorApart: true}, func(f *Frame) {
			if f.Cursor != nil {
				frames <- f.Cursor
			}
		})
	}()
	next := func() *inabav1.DesktopCursor {
		select {
		case p := <-frames:
			return p
		case <-time.After(5 * time.Second):
			t.Fatal("no frame came")
		}
		return nil
	}
	first := next()
	if first.Css != "default" || len(first.Image) == 0 || !first.Visible {
		t.Fatalf("first pointer: %v", first)
	}
	if img, err := png.Decode(bytes.NewReader(first.Image)); err != nil || img.Bounds().Dx() == 0 {
		t.Fatalf("its image: %v", err)
	}
	if again := next(); again.Serial != first.Serial || len(again.Image) != 0 {
		t.Fatalf("the same pointer came again with its image: %v", again)
	}
	point(152, "xterm")
	for deadline := time.Now().Add(5 * time.Second); ; {
		p := next()
		if p.Serial != first.Serial {
			if p.Css != "text" || len(p.Image) == 0 {
				t.Fatalf("a new pointer: %v", p)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the pointer's change was not sent")
		}
	}
}
