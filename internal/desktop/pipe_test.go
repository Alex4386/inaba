package desktop

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// fake is a desktop that records its input and sends frames until stopped.
type fake struct {
	mu     sync.Mutex
	inputs []*inabav1.DesktopInput
}

func (f *fake) Displays(context.Context) ([]*inabav1.DesktopDisplay, error) {
	return []*inabav1.DesktopDisplay{{Id: 1, Width: 1920, Height: 1080, Primary: true}}, nil
}

func (f *fake) Permissions(context.Context) (*inabav1.DesktopPermissions, error) {
	return nil, errors.New("no permission")
}

func (f *fake) Screenshot(_ context.Context, req *inabav1.DesktopScreenshot) (*Frame, error) {
	return &Frame{DisplayID: req.DisplayId, Width: 1, Height: 1, Stride: 4, Format: inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA, Data: []byte{1, 2, 3, 4}}, nil
}

func (f *fake) Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*Frame)) error {
	if req.DisplayId == 9 {
		return errors.New("no display 9")
	}
	for {
		sink(&Frame{DisplayID: req.DisplayId, Width: 1, Height: 1, Stride: 4, Format: inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA, Data: []byte{9, 9, 9, 9},
			Cursor: &inabav1.DesktopCursor{Serial: 2, Css: "text", X: 5, Visible: true}})
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Millisecond):
		}
	}
}

func (f *fake) Input(_ context.Context, in *inabav1.DesktopInput) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, in)
	return nil
}

func (f *fake) Pointer(_ context.Context, display uint32) (float64, float64, error) {
	return 3, 4, nil
}

func (f *fake) got() []*inabav1.DesktopInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*inabav1.DesktopInput(nil), f.inputs...)
}

func keyIn(name string, action inabav1.DesktopKey_Action, mods ...string) *inabav1.DesktopInput {
	return &inabav1.DesktopInput{DisplayId: 1, Event: &inabav1.DesktopInput_Key{Key: &inabav1.DesktopKey{Key: name, Modifiers: mods, Action: action}}}
}

// connect runs an agent serving d on one end of a pipe and dials it from the other.
func connect(t *testing.T, d Desktop, sas func() error) (*Remote, net.Conn, <-chan error) {
	t.Helper()
	host, agent := net.Pipe()
	served := make(chan error, 1)
	go func() {
		if _, _, err := ReadHello(agent); err != nil {
			served <- err
			return
		}
		if err := WriteHello(agent, "v1.2.3"); err != nil {
			served <- err
			return
		}
		served <- ServeRemote(agent, d, sas)
		agent.Close()
	}()
	r, build, _, err := DialRemote(host, "v1.2.3")
	if err != nil || build != "v1.2.3" {
		t.Fatalf("dial: %q %v", build, err)
	}
	return r, host, served
}

func TestPipeRoundTrip(t *testing.T) {
	d := &fake{}
	sent := 0
	r, host, served := connect(t, d, func() error { sent++; return nil })
	ctx := context.Background()

	ds, err := r.Displays(ctx)
	if err != nil || len(ds) != 1 || ds[0].Width != 1920 {
		t.Fatalf("displays: %v %v", ds, err)
	}
	if _, err := r.Permissions(ctx); err == nil || err.Error() != "no permission" {
		t.Fatalf("a failed call: %v", err)
	}
	f, err := r.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: 1})
	if err != nil || f.Width != 1 || string(f.Data) != "\x01\x02\x03\x04" {
		t.Fatalf("screenshot: %v %v", f, err)
	}
	if x, y, err := r.Pointer(ctx, 1); err != nil || x != 3 || y != 4 {
		t.Fatalf("pointer: %v %v %v", x, y, err)
	}

	capture, stop := context.WithCancel(ctx)
	frames := make(chan *Frame, 100)
	done := make(chan error, 1)
	go func() {
		done <- r.Capture(capture, &inabav1.DesktopCaptureStart{DisplayId: 1}, func(f *Frame) {
			select {
			case frames <- &Frame{DisplayID: f.DisplayID, Data: append([]byte(nil), f.Data...), Cursor: f.Cursor}:
			default:
			}
		})
	}()
	select {
	case f := <-frames:
		// The pointer, sent apart, comes with it.
		if f.DisplayID != 1 || string(f.Data) != "\x09\x09\x09\x09" || f.Cursor.GetCss() != "text" || f.Cursor.GetX() != 5 {
			t.Fatalf("frame: %+v", f)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no frame came")
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := r.Capture(ctx, &inabav1.DesktopCaptureStart{DisplayId: 9}, func(*Frame) {}); err == nil || !strings.Contains(err.Error(), "no display 9") {
		t.Fatalf("a capture that cannot start: %v", err)
	}

	// Ctrl+Alt+Del is sent as the secure attention sequence, not typed, held from before or given with it.
	for _, in := range []*inabav1.DesktopInput{
		keyIn("Control", inabav1.DesktopKey_ACTION_DOWN),
		keyIn("Alt", inabav1.DesktopKey_ACTION_DOWN),
		keyIn("Delete", inabav1.DesktopKey_ACTION_PRESS),
		keyIn("Del", inabav1.DesktopKey_ACTION_PRESS, "ctrl", "alt"),
		keyIn("a", inabav1.DesktopKey_ACTION_DOWN),
	} {
		if err := r.Input(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	if sent != 2 {
		t.Fatalf("SAS sent %d times, want 2", sent)
	}
	if got := d.got(); len(got) != 3 {
		t.Fatalf("typed: %v", got)
	}

	// The host gone, what it held is let go.
	host.Close()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	got := d.got()[3:]
	ups := map[string]bool{}
	for _, in := range got {
		if in.GetKey().GetAction() != inabav1.DesktopKey_ACTION_UP {
			t.Fatalf("not a release: %v", in)
		}
		ups[in.GetKey().GetKey()] = true
	}
	if len(ups) != 3 || !ups["Control"] || !ups["Alt"] || !ups["a"] {
		t.Fatalf("released: %v", ups)
	}

	// A call after the wire broke fails at once.
	if _, err := r.Displays(ctx); err == nil {
		t.Fatal("a call over a closed wire answered")
	}
}

// The agent takes no message bigger than a call can be, and nothing but calls.
func TestPipeRefusesLargeMessages(t *testing.T) {
	for _, msg := range [][]byte{
		binary.LittleEndian.AppendUint32(nil, maxCall+1),
		append(binary.LittleEndian.AppendUint32(nil, headerSize), kindOK, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0),
		binary.LittleEndian.AppendUint32(nil, 2),
	} {
		host, agent := net.Pipe()
		served := make(chan error, 1)
		go func() { served <- ServeRemote(agent, &fake{}, nil) }()
		go host.Write(msg)
		select {
		case err := <-served:
			if err == nil {
				t.Fatalf("%x was taken", msg)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%x was not refused", msg)
		}
		host.Close()
	}
}

func TestReadHello(t *testing.T) {
	for line, ok := range map[string]bool{
		"inaba-desktop-helper 1 v1.2.3\n": true,
		"inaba-desktop-helper 2 dev\n":    true,
		"inaba-desktop-helper x dev\n":    false,
		"inaba-desktop-helper 0 dev\n":    false,
		"other 1 dev\n":                   false,
		"inaba-desktop-helper 1\n":        false,
		strings.Repeat("a", 300) + "\n":   false,
		"inaba-desktop-helper 1 v1":       false,
	} {
		_, _, err := ReadHello(strings.NewReader(line))
		if (err == nil) != ok {
			t.Errorf("%q: %v", line, err)
		}
	}
}

func TestIsSAS(t *testing.T) {
	held := map[string]string{"control": "Control", "alt": "Alt"}
	for _, c := range []struct {
		held map[string]string
		in   *inabav1.DesktopInput
		want bool
	}{
		{nil, keyIn("Delete", inabav1.DesktopKey_ACTION_PRESS, "Control", "Alt"), true},
		{nil, keyIn("delete", inabav1.DesktopKey_ACTION_DOWN, "ctrl", "option"), true},
		{held, keyIn("Delete", inabav1.DesktopKey_ACTION_PRESS), true},
		{map[string]string{"control": "Control"}, keyIn("Delete", inabav1.DesktopKey_ACTION_PRESS, "Alt"), true},
		{held, keyIn("Delete", inabav1.DesktopKey_ACTION_UP), false},
		{nil, keyIn("Delete", inabav1.DesktopKey_ACTION_PRESS, "Control"), false},
		{nil, keyIn("Delete", inabav1.DesktopKey_ACTION_PRESS, "Control", "Shift"), false},
		{held, keyIn("Backspace", inabav1.DesktopKey_ACTION_PRESS), false},
		{held, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Type{Type: &inabav1.DesktopType{Text: "Delete"}}}, false},
	} {
		if got := isSAS(c.held, c.in); got != c.want {
			t.Errorf("isSAS(%v, %v) = %v", c.held, c.in, got)
		}
	}
}
