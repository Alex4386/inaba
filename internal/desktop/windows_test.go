//go:build windows

package desktop

import (
	"context"
	"testing"
	"unsafe"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func TestScaled(t *testing.T) {
	for _, c := range [][5]int{{3840, 2160, 1568, 1568, 882}, {1920, 1080, 0, 1920, 1080}, {800, 600, 1920, 800, 600}} {
		if w, h := scaled(c[0], c[1], c[2]); w != c[3] || h != c[4] {
			t.Fatalf("scaled(%d, %d, %d) = %d, %d", c[0], c[1], c[2], w, h)
		}
	}
}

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
