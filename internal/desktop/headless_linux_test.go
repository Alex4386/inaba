package desktop

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A headless display of its own is made at the size asked, seen and driven as any X display, and taken down with the
// session it ran.
func TestAHeadlessDesktopIsMadeAndTakenDown(t *testing.T) {
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	marker := t.TempDir() + "/ran"
	h, err := StartHeadless(1280, 720, "echo \"$DISPLAY\" > "+marker+"; exec sleep 600")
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
