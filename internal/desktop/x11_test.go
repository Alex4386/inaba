//go:build linux

package desktop

import (
	"context"
	"os"
	"testing"

	"github.com/jezek/xgb/xproto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// On an X display (CI runs one in Xvfb), the screen is copied at the size asked and the
// pointer goes where it is sent.
func TestTheX11ScreenIsCopiedAndDriven(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no X display")
	}
	x := &x11{}
	d := Desktop(x)
	ctx := context.Background()
	ds, err := d.Displays(ctx)
	if err != nil {
		t.Fatal(err)
	}
	f, err := d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: ds[0].Id, MaxDimension: 640})
	if err != nil {
		t.Fatal(err)
	}
	w, h := scaled(int(ds[0].Width), int(ds[0].Height), 640)
	if f.Width != w || f.Height != h || len(f.Data) != w*h*4 {
		t.Fatalf("display %v, frame %dx%d with %d bytes", ds[0], f.Width, f.Height, len(f.Data))
	}
	if err := d.Input(ctx, &inabav1.DesktopInput{DisplayId: ds[0].Id, Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 10, Y: 20}}}); err != nil {
		t.Fatal(err)
	}
	c, _ := x.open()
	p, err := xproto.QueryPointer(c, x.root).Reply()
	if err != nil || int(p.RootX) != int(ds[0].X)+10 || int(p.RootY) != int(ds[0].Y)+20 {
		t.Fatalf("pointer at %v (%v)", p, err)
	}
	if px, py, err := x.Pointer(ctx, ds[0].Id); err != nil || px != 10 || py != 20 {
		t.Fatalf("Pointer says %v, %v (%v)", px, py, err)
	}
	// A button, or a modifier pressed as a key, stays down until it is released.
	for _, a := range []inabav1.DesktopKey_Action{inabav1.DesktopKey_ACTION_DOWN, inabav1.DesktopKey_ACTION_UP} {
		if err := d.Input(ctx, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{Action: a}}}); err != nil {
			t.Fatal(err)
		}
		if err := d.Input(ctx, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Key{Key: &inabav1.DesktopKey{Key: "Shift", Action: a}}}); err != nil {
			t.Fatal(err)
		}
		p, err := xproto.QueryPointer(c, x.root).Reply()
		want := a == inabav1.DesktopKey_ACTION_DOWN
		if err != nil || (p.Mask&xproto.KeyButMaskButton1 != 0) != want || (p.Mask&xproto.KeyButMaskShift != 0) != want {
			t.Fatalf("after %v the pointer's mask is %#x (%v)", a, p.Mask, err)
		}
	}
	// A character no key gives is lent one, and the keyboard is given back.
	if err := d.Input(ctx, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Type{Type: &inabav1.DesktopType{Text: "a한"}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := (inputX{x, c}).code(xproto.Keysym(keysym('한'))); ok {
		t.Fatal("the lent key kept its character")
	}
}

// An X cursor's name is the CSS keyword it is: a theme's CSS name as itself, the cursor font's by the table, an app's
// own as none.
func TestXCursorCSS(t *testing.T) {
	for name, want := range map[string]string{"pointer": "pointer", "hand2": "pointer", "sb_h_double_arrow": "ew-resize", "left_ptr_watch": "progress", "my-app-cursor": "", "": ""} {
		if got := xCursorCSS(name); got != want {
			t.Fatalf("xCursorCSS(%q) = %q, want %q", name, got, want)
		}
	}
}
