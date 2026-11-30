//go:build linux

package desktop

import (
	"context"
	"testing"

	"github.com/jezek/xgb/xproto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func TestKeysym(t *testing.T) {
	for r, want := range map[rune]xproto.Keysym{'a': 0x61, 'é': 0xe9, '한': 0x0100d55c, '\n': 0xff0d} {
		if got := keysym(r); got != want {
			t.Fatalf("keysym(%q) = %#x, want %#x", r, got, want)
		}
	}
}

// On an X display (CI runs one in Xvfb), the screen is copied at the size asked and the
// pointer goes where it is sent.
func TestTheX11ScreenIsCopiedAndDriven(t *testing.T) {
	d, err := Current()
	if err != nil {
		t.Skip("no X display:", err)
	}
	x := d.(*x11)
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
	// A character no key gives is lent one, and the keyboard is given back.
	if err := d.Input(ctx, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Type{Type: &inabav1.DesktopType{Text: "a한"}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := (inputX{x, c}).code(keysym('한')); ok {
		t.Fatal("the lent key kept its character")
	}
}
