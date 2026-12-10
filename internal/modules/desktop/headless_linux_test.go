package desktop

import (
	"context"
	"os"
	"os/exec"
	"testing"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/rpc"
)

// Turned on, the host's own desktop is the one shown, at the size set, and what the host starts opens on it; turned
// off, the desktop and DISPLAY it stood in for come back.
func TestAHeadlessDesktopStandsInWhileOn(t *testing.T) {
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	display, had := os.LookupEnv("DISPLAY")
	s, _ := newTest(t, false)
	before, _ := desktop.Current()
	ctx := rpc.Trusted(context.Background())
	on := &inabav1.DesktopSettings{Headless: true, HeadlessSize: "800x600", HeadlessSession: "exec sleep 600"}
	if _, err := s.SaveDesktopSettings(ctx, on); err != nil {
		t.Fatal(err)
	}
	d, _ := desktop.Current()
	ds, err := d.Displays(ctx)
	if err != nil || len(ds) != 1 || ds[0].Width != 800 || ds[0].Height != 600 || os.Getenv("DISPLAY") != s.own.run.Display {
		t.Fatalf("displays %v (%v), DISPLAY %q", ds, err, os.Getenv("DISPLAY"))
	}
	// Another size makes it again.
	if _, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{Headless: true, HeadlessSize: "1024x768", HeadlessSession: on.HeadlessSession}); err != nil {
		t.Fatal(err)
	}
	d, _ = desktop.Current()
	if ds, _ := d.Displays(ctx); len(ds) != 1 || ds[0].Width != 1024 {
		t.Fatalf("resized to %v", ds)
	}
	if _, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{}); err != nil {
		t.Fatal(err)
	}
	now, nowHad := os.LookupEnv("DISPLAY")
	if after, _ := desktop.Current(); after != before || now != display || nowHad != had || s.own != nil {
		t.Fatalf("not given back: desktop %v (was %v), DISPLAY %q %v (was %q %v)", after, before, now, nowHad, display, had)
	}
	// A size it cannot make is not saved as on.
	if _, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{Headless: true, HeadlessSize: "big"}); connect.CodeOf(err) != connect.CodeFailedPrecondition || s.settings.Headless {
		t.Fatalf("a bad size: %v, saved %v", err, s.settings.Headless)
	}
	// Stopping the module takes it down.
	if _, err := s.SaveDesktopSettings(ctx, on); err != nil {
		t.Fatal(err)
	}
	s.stop()
	if s.own != nil {
		t.Fatal("the module stopped, and its own desktop runs on")
	}
}
