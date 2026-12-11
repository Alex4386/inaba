//go:build linux

package desktop

import (
	"bufio"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// The pixel turned as shown, for each of wl_output's transforms, of a 3x2 picture whose pixels are numbered 0 to 5 in
// rows: what orient gives, row by row, is the shown picture.
func TestOrient(t *testing.T) {
	src := make([]byte, 3*2*4)
	for i := range 6 {
		src[i*4] = byte(i)
	}
	for _, c := range []struct {
		transform int32
		yInvert   bool
		w, h      int
		want      []byte
	}{
		{0, false, 3, 2, []byte{0, 1, 2, 3, 4, 5}},
		{0, true, 3, 2, []byte{3, 4, 5, 0, 1, 2}},
		{1, false, 2, 3, []byte{3, 0, 4, 1, 5, 2}},
		{2, false, 3, 2, []byte{5, 4, 3, 2, 1, 0}},
		{3, false, 2, 3, []byte{2, 5, 1, 4, 0, 3}},
		{4, false, 3, 2, []byte{2, 1, 0, 5, 4, 3}},
		{5, false, 2, 3, []byte{5, 2, 4, 1, 3, 0}},
	} {
		got, w, h := orient(src, 3, 2, 12, shmXRGB8888, c.transform, c.yInvert)
		var px []byte
		for i := 0; i < len(got); i += 4 {
			px = append(px, got[i])
		}
		if w != c.w || h != c.h || string(px) != string(c.want) {
			t.Fatalf("transform %d (y inverted %v): %dx%d %v, want %dx%d %v", c.transform, c.yInvert, w, h, px, c.w, c.h, c.want)
		}
	}
	// R G B A in memory comes out B G R A.
	if got, _, _ := orient([]byte{1, 2, 3, 4}, 1, 1, 4, shmABGR8888, 0, false); string(got) != "\x03\x02\x01\x04" {
		t.Fatalf("RGBA became %v", got)
	}
	// Rows with padding past their pixels, upside down, in RGBA: the padding left out.
	if got, _, _ := orient([]byte{1, 2, 3, 4, 9, 9, 9, 9, 5, 6, 7, 8, 9, 9, 9, 9}, 1, 2, 8, shmABGR8888, 0, true); string(got) != "\x07\x06\x05\x08\x03\x02\x01\x04" {
		t.Fatalf("padded rows became %v", got)
	}
}

// A point of a turned output is, in the output's own pixels, the pixel orient shows there.
func TestOnPanel(t *testing.T) {
	src := make([]byte, 3*2*4)
	for i := range 6 {
		src[i*4] = byte(i)
	}
	for transform := range int32(8) {
		got, w, _ := orient(src, 3, 2, 12, shmXRGB8888, transform, false)
		for i := 0; i < len(got); i += 4 {
			x, y := (i/4)%w, (i/4)/w
			px, py := onPanel(float64(x), float64(y), 3, 2, transform)
			if want := int(got[i]); int(py)*3+int(px) != want || px != float64(int(px)) || py != float64(int(py)) {
				t.Fatalf("transform %d: %d, %d is %v, %v on the panel, want pixel %d", transform, x, y, px, py, want)
			}
		}
	}
}

// A premultiplied pointer comes out with straight alpha, as PNG has it.
func TestStraightRGBA(t *testing.T) {
	if got := straightRGBA([]byte{0x40, 0x20, 0x10, 0x80, 0, 0, 0, 0}); string(got) != string([]byte{0x1f, 0x3f, 0x7f, 0x80, 0, 0, 0, 0}) {
		t.Fatalf("got %x", got)
	}
}

// The display's size is its pixels as shown, its scale pixels to a point of the layout.
func TestOutputSizeAndScale(t *testing.T) {
	o := &wlOutput{modeW: 2880, modeH: 1800, lw: 1920, lh: 1200}
	if w, h := o.size(); w != 2880 || h != 1800 || o.scale() != 1.5 {
		t.Fatalf("%dx%d at %v", w, h, o.scale())
	}
	o = &wlOutput{modeW: 2880, modeH: 1800, lw: 900, lh: 1440, transform: 3}
	if w, h := o.size(); w != 1800 || h != 2880 || o.scale() != 2 {
		t.Fatalf("turned: %dx%d at %v", w, h, o.scale())
	}
}

// The keymap holds the modifiers first, a key each keysym after, and starts over once full.
func TestXKBKeymap(t *testing.T) {
	k := newXKBKeymap()
	if !k.add([]uint32{0x61, 0x100d55c, 0x61}) || k.add([]uint32{0x61}) {
		t.Fatal("a keysym added was not a change, or one there was")
	}
	if c, ok := k.code(0x100d55c); !ok || c != 6 {
		t.Fatalf("한 is key %d (%v)", c, ok)
	}
	if c, _ := k.code(symShift); c != 1 {
		t.Fatalf("shift is key %d", c)
	}
	text := k.text()
	for _, want := range []string{"<K5> = 14;", "key <K5> {[ 0x100d55c ]};", "modifier_map Mod4 { <K3> };", `include "complete"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("keymap lacks %q:\n%s", want, text)
		}
	}
	many := make([]uint32, xkbKeys)
	for i := range many {
		many[i] = 0x1000000 + uint32(i)
	}
	if k.fits(many) {
		t.Fatal("more keys than it holds fit")
	}
	k.add(many[:150])
	if !k.add(many[150:]) || len(k.syms) != 4+50 {
		t.Fatalf("a full keymap did not start over: %d keys", len(k.syms))
	}
}

// startSway runs a headless Sway on a private runtime folder, its output 1280x720 showing a picture of four colours
// (red, green / blue, white) and set as output says (as "transform 90"), and points this process's Wayland at it; it
// gives the runtime folder.
func startSway(t *testing.T, output string) string {
	t.Helper()
	if _, err := exec.LookPath("sway"); err != nil {
		if os.Getenv("INABA_WANT_SWAY") != "" {
			t.Fatal("no sway, which this run wants")
		}
		t.Skip("no sway (go test with INABA_DESKTOP_CONTAINERS=1 runs this in containers that have it)")
	}
	dir, err := os.MkdirTemp("", "inaba-sway")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	os.Chmod(dir, 0o700)
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			img.Set(x, y, map[[2]bool]color.RGBA{{false, false}: {255, 0, 0, 255}, {true, false}: {0, 255, 0, 255},
				{false, true}: {0, 0, 255, 255}, {true, true}: {255, 255, 255, 255}}[[2]bool{x >= 32, y >= 32}])
		}
	}
	bg, _ := os.Create(filepath.Join(dir, "bg.png"))
	png.Encode(bg, img)
	bg.Close()
	conf := filepath.Join(dir, "sway.conf")
	os.WriteFile(conf, []byte("output * resolution 1280x720 position 0 0 "+output+" bg "+bg.Name()+" stretch\ndefault_border none\nfocus_follows_mouse no\n"), 0o600)
	cmd := exec.Command("sway", "-c", conf)
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+dir, "WLR_BACKENDS=headless", "WLR_RENDERER=pixman", "WLR_LIBINPUT_NO_DEVICES=1",
		"WLR_HEADLESS_OUTPUTS=1", "WAYLAND_DISPLAY=", "DISPLAY=")
	log, _ := os.Create(filepath.Join(dir, "sway.log"))
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			b, _ := os.ReadFile(log.Name())
			t.Logf("sway's log:\n%s", b)
		}
	})
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", "")
	for range 100 {
		ipc, _ := filepath.Glob(filepath.Join(dir, "sway-ipc.*.sock"))
		if sock := waylandSocket(); sock != "" && len(ipc) > 0 {
			// For the programs the tests start.
			t.Setenv("WAYLAND_DISPLAY", filepath.Base(sock))
			// Answering, which a Sway just started on a loaded runner (CI's, under -race) may take a few seconds to do.
			for range 20 {
				w := &wayland{}
				ds, err := w.Displays(context.Background())
				if w.s != nil {
					w.s.c.Close()
				}
				if err == nil && len(ds) > 0 {
					break
				}
				time.Sleep(250 * time.Millisecond)
			}
			// swaybg draws the picture a moment after.
			time.Sleep(500 * time.Millisecond)
			return dir
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("sway made no Wayland socket")
	return ""
}

// quadrants checks a frame shows the four colours where the picture has them, whatever way the output is turned.
func quadrants(t *testing.T, f *Frame) {
	t.Helper()
	if err := quadrantsErr(f); err != nil {
		t.Fatal(err)
	}
}

func quadrantsErr(f *Frame) error {
	for _, q := range []struct {
		x, y    int
		b, g, r byte
	}{{1, 1, 0, 0, 255}, {3, 1, 0, 255, 0}, {1, 3, 255, 0, 0}, {3, 3, 255, 255, 255}} {
		o := (q.y*f.Height/4)*f.Stride + (q.x*f.Width/4)*4
		if p := f.Data[o : o+3]; p[0] != q.b || p[1] != q.g || p[2] != q.r {
			return fmt.Errorf("at %d/4, %d/4 of %dx%d: BGR %v, want %v", q.x, q.y, f.Width, f.Height, p, []byte{q.b, q.g, q.r})
		}
	}
	return nil
}

// The pointer, drawn in, is where it was put on a display turned or scaled: what differs between two pictures, the
// pointer put elsewhere in between, is about where it was put. (Before any program's window has had the pointer,
// as one that sets no pointer of its own hides it.)
func pointerAt(t *testing.T, d *wayland, id uint32, x, y float64) {
	t.Helper()
	ctx := context.Background()
	shot := func() *Frame {
		f, err := d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: id})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	moved := func(x, y float64) *Frame {
		if err := d.Input(ctx, &inabav1.DesktopInput{DisplayId: id, Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: x, Y: y}}}); err != nil {
			t.Fatal(err)
		}
		// Once two pictures in a row agree: on a loaded runner the compositor may still be drawing the move.
		time.Sleep(200 * time.Millisecond)
		f := shot()
		for range 10 {
			time.Sleep(100 * time.Millisecond)
			g := shot()
			if slices.Equal(f.Data, g.Data) {
				break
			}
			f = g
		}
		return f
	}
	// Measured again when it is off: on CI's loaded runner a picture was once taken mid-draw. A pointer put in the wrong
	// place is off every time.
	for try := 1; ; try++ {
		a, b := moved(x, y), moved(x+300, y+300)
		var n, sx, sy int
		for py := range a.Height {
			for px := range a.Width {
				o := py*a.Stride + px*4
				if px < int(x)+150 && py < int(y)+150 && string(a.Data[o:o+3]) != string(b.Data[o:o+3]) {
					n, sx, sy = n+1, sx+px, sy+py
				}
			}
		}
		if n == 0 && slices.Equal(a.Data[:len(a.Data)-4], a.Data[4:]) {
			// Not inaba's: Sway 1.9's pixman renderer draws nothing at all on a flipped output.
			t.Skip("the compositor drew nothing on this output")
		}
		if n == 0 {
			if dir := os.Getenv("INABA_TEST_SHOTS"); dir != "" {
				for i, f := range []*Frame{a, b} {
					img := &image.RGBA{Pix: append([]byte(nil), f.Data...), Stride: f.Stride, Rect: image.Rect(0, 0, f.Width, f.Height)}
					for i := 0; i < len(img.Pix); i += 4 {
						img.Pix[i], img.Pix[i+2], img.Pix[i+3] = img.Pix[i+2], img.Pix[i], 255
					}
					out, _ := os.Create(filepath.Join(dir, fmt.Sprintf("shot%d.png", i)))
					png.Encode(out, img)
					out.Close()
				}
			}
			t.Fatalf("no pointer near %v, %v of %dx%d", x, y, a.Width, a.Height)
		}
		// About where it was put: the pointer's picture, turned with the output, lies to one side or another of it.
		if cx, cy := float64(sx/n), float64(sy/n); cx < x-40 || cy < y-40 || cx > x+40 || cy > y+40 {
			if try < 3 {
				continue
			}
			t.Fatalf("the pointer put at %v, %v is drawn about %v, %v of %dx%d", x, y, cx, cy, a.Width, a.Height)
		}
		return
	}
}

// A display turned or scaled is copied as shown, and the pointer is put where asked on it. Each is a Sway of its own,
// as one set again while it runs (Sway 1.9's) may stop drawing.
func TestTheWaylandScreenIsTurned(t *testing.T) {
	if _, err := exec.LookPath("sway"); err != nil && os.Getenv("INABA_WANT_SWAY") == "" {
		t.Skip("no sway (go test with INABA_DESKTOP_CONTAINERS=1 runs this in containers that have it)")
	}
	for _, c := range []struct {
		output string
		w, h   uint32
		scale  float64
	}{
		{"transform 90", 720, 1280, 1}, {"transform flipped-90", 720, 1280, 1}, {"transform 180", 1280, 720, 1},
		{"transform flipped", 1280, 720, 1}, {"transform 270", 720, 1280, 1}, {"scale 2", 1280, 720, 2},
	} {
		t.Run(c.output, func(t *testing.T) {
			startSway(t, c.output)
			d := &wayland{}
			defer func() {
				if d.s != nil {
					d.s.c.Close()
				}
			}()
			ds, err := d.Displays(context.Background())
			if err != nil || len(ds) != 1 || ds[0].Width != c.w || ds[0].Height != c.h || ds[0].Scale != c.scale {
				t.Fatalf("displays %v (%v)", ds, err)
			}
			pointerAt(t, d, ds[0].Id, 60, 150)
		})
	}
}

// On a wlroots compositor (Sway, headless), the screen is copied as shown, turned or scaled, and the pointer and
// keyboard drive a program in it; where it has ext-image-copy-capture, the pointer comes apart with its image.
func TestTheWaylandScreenIsCopiedAndDriven(t *testing.T) {
	startSway(t, "")
	ctx := context.Background()
	d := &wayland{}
	defer func() {
		if d.s != nil {
			d.s.c.Close()
		}
	}()
	p, err := d.Permissions(ctx)
	if err != nil || p.Capture != inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED || p.Input != inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED {
		t.Fatalf("permissions %v (%v)", p, err)
	}
	ds, err := d.Displays(ctx)
	if err != nil || len(ds) != 1 || ds[0].Width != 1280 || ds[0].Height != 720 || ds[0].Scale != 1 || !ds[0].Primary {
		t.Fatalf("displays %v (%v)", ds, err)
	}
	id := ds[0].Id
	shot := func() *Frame {
		t.Helper()
		f, err := d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: id})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	if f := shot(); f.Width != 1280 || f.Height != 720 {
		t.Fatalf("frame %dx%d", f.Width, f.Height)
	} else {
		quadrants(t, f)
	}
	if f, err := d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: id, MaxDimension: 640}); err != nil || f.Width != 640 || f.Height != 360 {
		t.Fatalf("scaled down: %v (%v)", f, err)
	}

	t.Run("input", func(t *testing.T) {
		if _, err := exec.LookPath("wev"); err != nil {
			t.Skip("no wev to see input with")
		}
		// Line by line, as wev's printf is buffered into a pipe.
		wev := exec.Command("wev")
		if _, err := exec.LookPath("stdbuf"); err == nil {
			wev = exec.Command("stdbuf", "-oL", "wev")
		}
		out, _ := wev.StdoutPipe()
		if err := wev.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { wev.Process.Kill(); wev.Wait() }()
		var mu sync.Mutex
		var seen strings.Builder
		go func() {
			sc := bufio.NewScanner(out)
			for sc.Scan() {
				mu.Lock()
				seen.WriteString(sc.Text() + "\n")
				mu.Unlock()
			}
		}()
		saw := func(want string) bool {
			for range 50 {
				mu.Lock()
				ok := strings.Contains(seen.String(), want)
				mu.Unlock()
				if ok {
					return true
				}
				time.Sleep(100 * time.Millisecond)
			}
			return false
		}
		if !saw("xdg_toplevel") {
			t.Fatal("wev showed no window")
		}
		time.Sleep(500 * time.Millisecond)
		input := func(in *inabav1.DesktopInput) {
			t.Helper()
			in.DisplayId = id
			if err := d.Input(ctx, in); err != nil {
				t.Fatal(err)
			}
		}
		// The virtual pointer and keyboard are made by their first input, and wev takes their events only once it has
		// seen the seat get them.
		input(&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 10, Y: 10}}})
		input(&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Key{Key: &inabav1.DesktopKey{Key: "Shift"}}})
		time.Sleep(500 * time.Millisecond)
		input(&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 100, Y: 200}}})
		input(&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: 101, Y: 201}}})
		input(&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Type{Type: &inabav1.DesktopType{Text: "aé한"}}})
		input(&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Key{Key: &inabav1.DesktopKey{Key: "a", Modifiers: []string{"ctrl"}}}})
		input(&inabav1.DesktopInput{Event: &inabav1.DesktopInput_Scroll{Scroll: &inabav1.DesktopScroll{X: 101, Y: 201, Dy: 2}}})
		for _, want := range []string{"x, y: 100.000000, 200.000000", "button: 272 (left), state: 1 (pressed)", "utf8: 'a'", "utf8: 'é'", "utf8: '한'",
			"depressed: 00000004", "axis_source: 0 (wheel)"} {
			if !saw(want) {
				mu.Lock()
				t.Fatalf("wev did not see %q:\n%s", want, seen.String())
			}
		}
		if x, y, err := d.Pointer(ctx, id); err != nil || x != 101 || y != 201 {
			t.Fatalf("Pointer says %v, %v (%v)", x, y, err)
		}
	})

	t.Run("capture", func(t *testing.T) {
		s, _ := d.open(ctx)
		apart := s.source != 0 && s.copy != 0
		t.Logf("ext-image-copy-capture: %v", apart)
		cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		var mu sync.Mutex
		var frames, images int
		var last *inabav1.DesktopCursor
		go func() {
			for i := range 20 {
				time.Sleep(100 * time.Millisecond)
				d.Input(ctx, &inabav1.DesktopInput{DisplayId: id, Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: float64(300 + 10*i), Y: 400}}})
			}
		}()
		err := d.Capture(cctx, &inabav1.DesktopCaptureStart{DisplayId: id, MaxFps: 20, ShowCursor: true, CursorApart: true}, func(f *Frame) {
			mu.Lock()
			defer mu.Unlock()
			if f.Data != nil {
				frames++
			}
			if f.Cursor != nil {
				last = f.Cursor
				if f.Cursor.Image != nil {
					images++
				}
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		// The pointer drawn in changes the picture as it moves; apart, it is sent alone.
		if frames < 1 || !apart && frames < 2 {
			t.Fatalf("%d frames", frames)
		}
		if !apart {
			if last != nil {
				t.Fatal("a pointer came apart without ext-image-copy-capture")
			}
			return
		}
		if images < 1 || last == nil || last.X != 490 || last.Y != 400 || !last.Visible {
			t.Fatalf("%d images, the pointer last %v", images, last)
		}
	})

	t.Run("compositor started again", func(t *testing.T) {
		d.s.c.Close()
		if _, err := d.Displays(ctx); err != nil {
			t.Fatalf("not connected again: %v", err)
		}
	})
}
