//go:build windows

package desktop

import (
	"context"
	"testing"
	"unsafe"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// SendInput refuses an INPUT of the wrong size.
func TestInputIsWindowsSize(t *testing.T) {
	want := uintptr(40)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 28
	}
	if got := unsafe.Sizeof(input{}); got != want {
		t.Fatalf("INPUT is %d bytes, want %d", got, want)
	}
}

// The runner's own desktop, when it has one, is listed and copied at the size asked.
func TestTheScreenIsCopied(t *testing.T) {
	d, err := Current()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ds, err := d.Displays(ctx)
	if err != nil {
		t.Skip("no display here:", err)
	}
	if p, _ := d.Permissions(ctx); p.GetCapture() != inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED {
		t.Skip("no desktop in this session:", p.GetHint())
	}
	f, err := d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: ds[0].Id, MaxDimension: 640})
	if err != nil {
		t.Fatal(err)
	}
	w, h := scaled(int(ds[0].Width), int(ds[0].Height), 640)
	if f.Width != w || f.Height != h || len(f.Data) != w*h*4 || f.Format != inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA {
		t.Fatalf("display %v, frame %dx%d with %d bytes", ds[0], f.Width, f.Height, len(f.Data))
	}
}

// A pointer drawn on black and on white is unblended to its straight alpha: opaque, half see-through, clear, and an
// inverting pixel as black.
func TestUnblend(t *testing.T) {
	black := []byte{10, 20, 30, 0, 64, 64, 64, 0, 0, 0, 0, 0, 255, 255, 255, 0}
	white := []byte{10, 20, 30, 0, 191, 191, 191, 0, 255, 255, 255, 0, 0, 0, 0, 0}
	want := []byte{30, 20, 10, 255, 127, 127, 127, 128, 0, 0, 0, 0, 0, 0, 0, 255}
	if got := unblend(black, white); string(got) != string(want) {
		t.Fatalf("unblend = %v, want %v", got, want)
	}
}
