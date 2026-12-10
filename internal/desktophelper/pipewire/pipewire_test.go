//go:build linux && !android && (amd64 || arm64)

package pipewire

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Alex4386/inaba/internal/desktop/spa"
)

// TestAStreamIsRead reads a red picture from a PipeWire stream made by GStreamer: it needs a PipeWire running (with a
// session manager) and gst-launch-1.0 with its pipewire plugin, as contrib/desktop-test/portal.Dockerfile has.
func TestAStreamIsRead(t *testing.T) {
	if _, err := os.Stat(filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "pipewire-0")); err != nil {
		t.Skip("no PipeWire running")
	}
	gst, err := exec.LookPath("gst-launch-1.0")
	if err != nil {
		t.Skip("no gst-launch-1.0")
	}
	if err := Load(); err != nil {
		t.Skip(err)
	}
	src := exec.Command(gst, "-q", "videotestsrc", "pattern=red", "is-live=true", "!",
		"video/x-raw,format=BGRx,width=320,height=240,framerate=30/1", "!",
		"pipewiresink", "mode=provide", "stream-properties=p,media.class=Video/Source,node.name=inaba-test-red")
	src.Stderr = os.Stderr
	if err := src.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { src.Process.Kill(); src.Wait() })

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var got *spa.Buffer
	var px []byte
	// GStreamer's node comes a moment after it starts: until then the stream finds no target.
	for ctx.Err() == nil && got == nil {
		err = Stream(ctx, spa.Stream{Fd: -1, Target: "inaba-test-red", Cursor: true}, func(b *spa.Buffer) {
			if b.Data == nil || got != nil {
				return
			}
			c := *b
			got, px = &c, append([]byte(nil), b.Data[:4]...)
			cancel()
		})
		time.Sleep(200 * time.Millisecond)
	}
	if got == nil {
		t.Fatalf("no picture came: %v", err)
	}
	if got.Width != 320 || got.Height != 240 || got.Format != spa.FormatBGRx {
		t.Fatalf("got %dx%d format %d", got.Width, got.Height, got.Format)
	}
	if px[2] < 0xf0 || px[1] > 0x10 || px[0] > 0x10 {
		t.Fatalf("the first pixel is %v, not red", px)
	}
}
