//go:build linux && !android

package portal

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/desktop/spa"
)

// fakeBackend answers starts as told, counting them: each is a dialog at the machine.
type fakeBackend struct {
	mu      sync.Mutex
	starts  int
	tokens  []string
	answer  chan error
	closed  chan struct{}
	noAsk   bool
	inputs  []string
	streams []*stream
}

func (f *fakeBackend) available(context.Context) error { return nil }
func (f *fakeBackend) asks() bool                      { return !f.noAsk }

func (f *fakeBackend) start(ctx context.Context, token string, _ []desk.Output) (*session, error) {
	f.mu.Lock()
	f.starts++
	f.tokens = append(f.tokens, token)
	f.mu.Unlock()
	if err := <-f.answer; err != nil {
		return nil, err
	}
	f.closed = make(chan struct{})
	st := &stream{node: 42}
	st.out.LX, st.out.LY, st.out.LW, st.out.LH = 0, 0, 1280, 720
	return &session{streams: []*stream{st}, token: "next-token", fd: -1, closed: f.closed, input: f, close: func() {}}, nil
}

func (f *fakeBackend) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts
}

func (f *fakeBackend) note(s string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, s)
	return nil
}

func (f *fakeBackend) motion(st *stream, x, y float64) error {
	return f.note(strings.Join([]string{"move", ftoa(x), ftoa(y)}, " "))
}
func (f *fakeBackend) button(code uint32, down bool) error { return f.note("button") }
func (f *fakeBackend) axis(h bool, steps int32) error      { return f.note("axis") }
func (f *fakeBackend) keysym(sym uint32, down bool) error  { return f.note("key") }

func ftoa(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// The session's output: 2560x1440 pixels at scale 2, so 1280x720 points.
var output = desk.Output{DesktopDisplay: &inabav1.DesktopDisplay{Id: 7, Name: "DP-1", Width: 2560, Height: 1440, Scale: 2, Primary: true},
	Connector: "DP-1", LW: 1280, LH: 720}

func newFake(t *testing.T, noAsk bool) (*Desktop, *fakeBackend, string) {
	t.Helper()
	grant := filepath.Join(t.TempDir(), "grant")
	f := &fakeBackend{answer: make(chan error, 4), noAsk: noAsk}
	outputs := func(context.Context) ([]desk.Output, error) { return []desk.Output{output}, nil }
	d := newDesktop(Options{Grant: grant}, f, outputs, func(context.Context) bool { return false })
	return d, f, grant
}

// Displays and permissions are told without the session started: no dialog at the machine until a person asks.
func TestNothingIsAskedUntilAPersonShares(t *testing.T) {
	waitTimeout = 200 * time.Millisecond
	d, f, _ := newFake(t, false)
	ctx := context.Background()
	ds, err := d.Displays(ctx)
	if err != nil || len(ds) != 1 || ds[0].Id != 7 || ds[0].Width != 2560 {
		t.Fatalf("displays %v, %v", ds, err)
	}
	p, _ := d.Permissions(ctx)
	if p.Capture == inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED || !strings.Contains(p.Hint, "open it in inaba") {
		t.Fatalf("permissions before sharing: %v", p)
	}
	// An agent's calls fail, saying what to do, and ask no one.
	if _, err := d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: 7}); err == nil || !strings.Contains(err.Error(), "shared at the machine first") {
		t.Fatalf("an agent's screenshot: %v", err)
	}
	if err := d.Input(ctx, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 1, Y: 1}}}); err == nil {
		t.Fatal("an agent's input went through")
	}
	if f.count() != 0 {
		t.Fatalf("asked at the machine %d times", f.count())
	}

	// A person shares: asked once, however often they ask meanwhile.
	if err := d.Share(ctx); err != nil {
		t.Fatal(err)
	}
	_ = d.Share(ctx)
	if p, _ := d.Permissions(ctx); !strings.Contains(p.Hint, "Waiting at the machine") {
		t.Fatalf("while asked: %v", p)
	}
	f.answer <- nil
	if err := d.Input(ctx, &inabav1.DesktopInput{DisplayId: 7, Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 2000, Y: 1000}}}); err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 {
		t.Fatalf("asked at the machine %d times", f.count())
	}
	// Pixels go in as points: half, at scale 2.
	if got := f.inputs; len(got) != 1 || got[0] != "move 1000 500" {
		t.Fatalf("input %q", got)
	}
	if p, _ := d.Permissions(ctx); p.Capture != inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED {
		t.Fatalf("shared: %v", p)
	}
	if x, y, err := d.Pointer(ctx, 7); err != nil || x != 2000 || y != 1000 {
		t.Fatalf("pointer %v %v %v", x, y, err)
	}
	if g := loadGrant(d.opt.Grant); g.Token != "next-token" {
		t.Fatalf("grant kept: %+v", g)
	}

	// Stopped at the machine: the grant goes, and the next share asks there again, with no token.
	close(f.closed)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if p, _ := d.Permissions(ctx); strings.Contains(p.Hint, "stopped at the machine") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not told stopped")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if g := loadGrant(d.opt.Grant); g.Token != "" || g.RefusedAt.IsZero() {
		t.Fatalf("grant after stopping: %+v", g)
	}
	// A viewer still open tries again by itself: the stop holds, and nothing is asked there for a while.
	if err := d.Share(ctx); err == nil || !strings.Contains(err.Error(), "stopped at the machine") {
		t.Fatalf("shared again at once after a stop: %v", err)
	}
	if f.count() != 1 {
		t.Fatalf("asked at the machine %d times", f.count())
	}
	d.mu.Lock()
	d.refusedAt = time.Now().Add(-2 * askAgain)
	d.mu.Unlock()
	_ = d.Share(ctx)
	f.answer <- nil
	if _, err := d.shared(ctx); err != nil {
		t.Fatal(err)
	}
	if f.tokens[1] != "" {
		t.Fatalf("asked again with the token %q", f.tokens[1])
	}
}

// Refused, a person opening the desktop asks again only after a while, and a helper started again remembers.
func TestARefusalIsKept(t *testing.T) {
	waitTimeout = 200 * time.Millisecond
	d, f, grantFile := newFake(t, false)
	ctx := context.Background()
	_ = d.Share(ctx)
	f.answer <- errRefused
	if _, err := d.shared(ctx); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("after a refusal: %v", err)
	}
	if err := d.Share(ctx); err == nil {
		t.Fatal("asked again at once")
	}
	if f.count() != 1 {
		t.Fatalf("asked %d times", f.count())
	}
	again := newDesktop(Options{Grant: grantFile}, f, d.outputs, d.locked)
	if p, _ := again.Permissions(ctx); p.Capture != inabav1.DesktopPermission_DESKTOP_PERMISSION_DENIED || !strings.Contains(p.Hint, "refused") {
		t.Fatalf("a helper started again: %v", p)
	}
	if err := again.Share(ctx); err == nil {
		t.Fatal("a helper started again asked at once")
	}
	again.refusedAt = time.Now().Add(-2 * askAgain)
	if err := again.Share(ctx); err != nil {
		t.Fatal(err)
	}
	f.answer <- nil
	if _, err := again.shared(ctx); err != nil {
		t.Fatal(err)
	}
}

// GNOME's own API asks no one: the first call shares.
func TestMutterSharesOnFirstUse(t *testing.T) {
	d, f, _ := newFake(t, true)
	f.answer <- nil
	if p, _ := d.Permissions(context.Background()); p.Capture != inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED {
		t.Fatalf("permissions: %v", p)
	}
	if err := d.Input(context.Background(), &inabav1.DesktopInput{DisplayId: 7, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: 4, Y: 4}}}); err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 {
		t.Fatalf("started %d times", f.count())
	}
}

// A dialog closed without an answer is not put up again at once either.
func TestADismissedDialogIsNotAskedAgainAtOnce(t *testing.T) {
	d, f, _ := newFake(t, false)
	ctx := context.Background()
	_ = d.Share(ctx)
	f.answer <- errDismissed
	if _, err := d.shared(ctx); err == nil {
		t.Fatal("shared after a dismissed dialog")
	}
	if err := d.Share(ctx); err == nil {
		t.Fatal("asked again at once")
	}
	if f.count() != 1 {
		t.Fatalf("asked %d times", f.count())
	}
}

// With Mutter, a session stopped at the machine is not started again by an agent's call: only a person's Share does.
func TestMutterStoppedAtTheMachineStaysStopped(t *testing.T) {
	waitTimeout = 200 * time.Millisecond
	d, f, _ := newFake(t, true)
	ctx := context.Background()
	f.answer <- nil
	if _, err := d.shared(ctx); err != nil {
		t.Fatal(err)
	}
	close(f.closed)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if p, _ := d.Permissions(ctx); strings.Contains(p.Hint, "stopped at the machine") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not told stopped")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: 7}); err == nil || !strings.Contains(err.Error(), "stopped at the machine") {
		t.Fatalf("an agent's screenshot after a stop: %v", err)
	}
	if f.count() != 1 {
		t.Fatalf("started %d times", f.count())
	}
}

// A locked screen is not asked at: GNOME would refuse and throw the grant away.
func TestALockedScreenIsNotAsked(t *testing.T) {
	f := &fakeBackend{answer: make(chan error, 1)}
	d := newDesktop(Options{}, f, func(context.Context) ([]desk.Output, error) { return nil, nil }, func(context.Context) bool { return true })
	_ = d.Share(context.Background())
	if _, err := d.shared(context.Background()); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("locked: %v", err)
	}
	if f.count() != 0 {
		t.Fatal("asked while locked")
	}
}

func TestStreamsAreMatchedToOutputs(t *testing.T) {
	second := desk.Output{DesktopDisplay: &inabav1.DesktopDisplay{Id: 9, Width: 1920, Height: 1080, Scale: 1}, Connector: "HDMI-1", LX: 1280, LW: 1920, LH: 1080}
	byPlace := &stream{}
	byPlace.out.LX, byPlace.out.LW, byPlace.out.LH = 1280, 1920, 1080
	byName := &stream{}
	byName.out.Connector = "DP-1"
	match([]*stream{byPlace, byName}, []desk.Output{output, second})
	if byPlace.display != 9 || byName.display != 7 {
		t.Fatalf("matched %d and %d", byPlace.display, byName.display)
	}
	lost := &stream{}
	lost.out.LW, lost.out.LH = 800, 600
	match([]*stream{lost}, nil)
	if lost.display < 0x10000 || lost.out.Width != 800 {
		t.Fatalf("unmatched: %d %v", lost.display, lost.out.DesktopDisplay)
	}
}

func TestRequestPath(t *testing.T) {
	if got := requestPath(":1.42", "inaba1"); got != "/org/freedesktop/portal/desktop/request/1_42/inaba1" {
		t.Fatal(got)
	}
}

// cursorMeta is SPA_META_Cursor at x, y with a w by h bitmap of one premultiplied colour.
func cursorMeta(x, y, w, h int, px [4]byte) []byte {
	b := make([]byte, 28+20+w*h*4)
	le := binary.LittleEndian
	le.PutUint32(b, 1)
	le.PutUint32(b[8:], uint32(x))
	le.PutUint32(b[12:], uint32(y))
	le.PutUint32(b[24:], 28)
	le.PutUint32(b[28:], spa.FormatBGRA)
	le.PutUint32(b[32:], uint32(w))
	le.PutUint32(b[36:], uint32(h))
	le.PutUint32(b[40:], uint32(w*4))
	le.PutUint32(b[44:], 20)
	for i := 48; i < len(b); i += 4 {
		copy(b[i:], px[:])
	}
	return b
}

// The pointer comes apart once per image, in the display's pixels, and is drawn in for a viewer that wants it so.
func TestThePointerFromTheStream(t *testing.T) {
	d, _, _ := newFake(t, false)
	st := &stream{display: 7, out: output}
	var got []*desk.Frame
	c := &capture{d: d, st: st, req: &inabav1.DesktopCaptureStart{DisplayId: 7, CursorApart: true}, metadata: true, sink: func(f *desk.Frame) { got = append(got, f) }}
	pic := make([]byte, 1280*720*4)
	c.each(&spa.Buffer{Format: spa.FormatBGRx, Width: 1280, Height: 720, Stride: 1280 * 4, Data: pic, Cursor: cursorMeta(100, 50, 2, 2, [4]byte{0, 0, 0x80, 0x80})})
	c.each(&spa.Buffer{Format: spa.FormatBGRx, Width: 1280, Height: 720, Cursor: cursorMeta(110, 50, 2, 2, [4]byte{0, 0, 0x80, 0x80})})
	if len(got) != 2 || got[0].Cursor == nil || got[0].Cursor.Image == nil || got[1].Data != nil || got[1].Cursor.Image != nil {
		t.Fatalf("frames %d: %+v", len(got), got)
	}
	// Buffers at 1280 for a display of 2560 pixels.
	if got[1].Cursor.X != 220 || got[1].Cursor.Y != 100 || !got[1].Cursor.Visible {
		t.Fatalf("pointer at %v,%v", got[1].Cursor.X, got[1].Cursor.Y)
	}
	if x, _, _ := d.Pointer(context.Background(), 7); x != 220 {
		t.Fatalf("pointer told at %v", x)
	}

	got = nil
	c = &capture{d: d, st: st, req: &inabav1.DesktopCaptureStart{DisplayId: 7, ShowCursor: true, MaxDimension: 640}, metadata: true, sink: func(f *desk.Frame) { got = append(got, f) }}
	small := make([]byte, 4*4*4)
	c.each(&spa.Buffer{Format: spa.FormatRGBx, Width: 4, Height: 4, Stride: 16, Data: small, Cursor: cursorMeta(1, 1, 1, 1, [4]byte{0, 0, 0xff, 0xff})})
	f := got[0]
	if f.Cursor != nil || f.Data[(1*4+1)*4+2] != 0xff || f.Data[2] != 0 || f.Width != 4 {
		t.Fatalf("drawn in: %v", f.Data)
	}
}

// The last picture of a burst, dropped for coming too soon, is sent once the frame time passed: GNOME and KDE send
// nothing more while the screen stays still.
func TestTheLastPictureOfABurstIsSent(t *testing.T) {
	d, _, _ := newFake(t, false)
	var mu sync.Mutex
	var got [][]byte
	c := &capture{d: d, st: &stream{display: 7, out: output}, req: &inabav1.DesktopCaptureStart{DisplayId: 7}, every: 50 * time.Millisecond,
		sink: func(f *desk.Frame) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, append([]byte(nil), f.Data...))
		}}
	pic := func(v byte) *spa.Buffer {
		return &spa.Buffer{Format: spa.FormatBGRx, Width: 1, Height: 1, Stride: 4, Data: []byte{v, v, v, v}}
	}
	c.each(pic(1))
	c.each(pic(2))
	c.each(pic(3))
	mu.Lock()
	if len(got) != 1 {
		t.Fatalf("sent %d at once", len(got))
	}
	mu.Unlock()
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[1][0] != 3 {
		t.Fatalf("sent %v", got)
	}
	c.end()
}
