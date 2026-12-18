package desktop

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/rpc"
)

// fake is a 3840x2160 desktop that keeps the input it was sent.
type fake struct {
	mu     sync.Mutex
	inputs []*inabav1.DesktopInput
}

func (f *fake) Displays(context.Context) ([]*inabav1.DesktopDisplay, error) {
	return []*inabav1.DesktopDisplay{{Id: 7, Name: "Built-in", Width: 3840, Height: 2160, Scale: 2, Primary: true}}, nil
}

func (f *fake) Permissions(context.Context) (*inabav1.DesktopPermissions, error) {
	return &inabav1.DesktopPermissions{Capture: inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED, Input: inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED}, nil
}

func frame(w, h int) *desk.Frame {
	return &desk.Frame{DisplayID: 7, Width: w, Height: h, Stride: w*4 + 16, Format: inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA, Data: make([]byte, (w*4+16)*h)}
}

// A screenshot scaled down to 1568 on its long side, as asked.
func (f *fake) Screenshot(_ context.Context, req *inabav1.DesktopScreenshot) (*desk.Frame, error) {
	return frame(1568, 882), nil
}

// whitePNG is a pointer's image: a white square, big enough to be seen on the fake's small frames.
var whitePNG = func() []byte {
	var out bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 240, 240))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	_ = png.Encode(&out, img)
	return out.Bytes()
}()

// Capture sends the pointer apart when asked, moving a pixel a frame, its image with the first only.
func (f *fake) Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*desk.Frame)) error {
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(5 * time.Millisecond):
			fr := frame(64, 36)
			if req.CursorApart {
				fr.Cursor = &inabav1.DesktopCursor{Serial: 1, Css: "text", X: float64(n % 1920), Y: 600, Visible: true}
				if n == 0 {
					fr.Cursor.Image = whitePNG
				}
			}
			sink(fr)
		}
	}
}

func (f *fake) Input(_ context.Context, in *inabav1.DesktopInput) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, in)
	return nil
}

func newTest(t *testing.T, access bool) (*service, *fake) {
	t.Helper()
	f := &fake{}
	desk.Register(f)
	t.Cleanup(func() { desk.Register(nil) })
	life, end := context.WithCancel(context.Background())
	s := &service{life: life, end: end, settings: &inabav1.DesktopSettings{AgentAccess: access, AgentAutoAllow: true}, host: newScreen(life, end, nil)}
	if err := s.startAgent(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stopAgent)
	// The helper watches end with life, and are gone before the next test changes what they read.
	t.Cleanup(func() {
		end()
		s.helpers.Wait()
	})
	return s, f
}

func dial(t *testing.T, s *service, thread string) *mcp.ClientSession {
	t.Helper()
	got := s.mcpFor(&inabav1.Thread{Id: thread}, nil)
	if len(got) != 1 {
		t.Fatalf("tools: %v", got)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: got[0].URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestAgentsGetNoDesktopUntilAllowed(t *testing.T) {
	s, _ := newTest(t, false)
	if got := s.mcpFor(&inabav1.Thread{Id: "t1"}, nil); len(got) != 0 {
		t.Fatalf("access off, but the thread got %v", got)
	}
	// Off is also what a host that never saved settings has.
	if set, err := loadSettings(nil); err != nil || set.AgentAccess {
		t.Fatalf("default settings: %v %v", set, err)
	}
	s.settings.AgentAccess = true
	cs := dial(t, s, "t1")
	s.mu.Lock()
	s.settings.AgentAccess = false
	s.mu.Unlock()
	if res := call(t, cs, "desktop_displays", nil); !res.IsError || res.Content[0].(*mcp.TextContent).Text != accessOff {
		t.Fatalf("a session that had the tools kept them: %+v", res.Content)
	}
}

// Viewers of a display share one capture, which ends with the last.
func TestTheStreamIsSharedAndEndsWithItsLastViewer(t *testing.T) {
	s, _ := newTest(t, true)
	server := connect.NewServer()
	inabav1connect.RegisterDesktopServiceHandler(server, s)
	mux := http.NewServeMux()
	if err := rpc.Mount(mux, server); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := inabav1connect.NewDesktopServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL)))
	open := func() context.CancelFunc {
		ctx, cancel := context.WithCancel(context.Background())
		stream, err := client.WatchDisplay(ctx, &inabav1.DesktopCaptureStart{DisplayId: 7})
		if err != nil {
			t.Fatal(err)
		}
		for {
			f, err := stream.Receive()
			if err == nil && len(f.Data) == 0 {
				continue // a beat, which a slow runner can send before the first frame
			}
			if err != nil || f.Format != inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_JPEG || f.Width != 64 {
				cancel() // an open stream would hold srv.Close until the test times out
				t.Fatalf("first frame: %v %v", f, err)
			}
			return cancel
		}
	}
	ended := func() {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			s.mu.Lock()
			casts := len(s.host.casts)
			s.mu.Unlock()
			if casts == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the capture went on with no one watching")
			}
		}
	}
	// A still screen still beats, so a viewer can tell it from a dead connection.
	defer func(was time.Duration) { heartbeat = was }(heartbeat)
	heartbeat = 20 * time.Millisecond
	beatCtx, stopBeat := context.WithCancel(context.Background())
	defer stopBeat()
	beats, err := client.WatchDisplay(beatCtx, &inabav1.DesktopCaptureStart{DisplayId: 7})
	if err != nil {
		t.Fatal(err)
	}
	for {
		f, err := beats.Receive()
		if err != nil {
			t.Fatal("no beat:", err)
		}
		if len(f.Data) == 0 && f.DisplayId == 7 {
			break
		}
	}
	stopBeat()
	// The beat's viewer leaves on the server a moment after the client goes: counted, it would be a third.
	ended()
	stopA, stopB := open(), open()
	// Open streams would hold srv.Close until the test times out, were a check below to fail.
	defer stopA()
	defer stopB()
	s.mu.Lock()
	casts := len(s.host.casts)
	s.mu.Unlock()
	st, _ := s.snapshot(s.host)
	if casts != 1 || len(st.Captures) != 1 || st.Captures[0].Viewers != 2 || st.Captures[0].FramesOut == 0 {
		t.Fatalf("casts %d, stats %v", casts, st.Captures)
	}
	stopA()
	stopB()
	ended()
}

// The pointer's image is kept from the frame that brought it, a viewer is sent it once a serial, and a frame that
// changes nothing of the pointer wakes no one.
func TestThePointerIsSentApartAndItsImageOnce(t *testing.T) {
	c := &cast{fresh: make(chan struct{})}
	c.pointer(&inabav1.DesktopCursor{Serial: 1, Image: []byte("png"), X: 1})
	c.pointer(&inabav1.DesktopCursor{Serial: 1, X: 1})
	if c.cursorSeq != 1 {
		t.Fatalf("the same pointer counted as a change: %d", c.cursorSeq)
	}
	c.pointer(&inabav1.DesktopCursor{Serial: 1, X: 2})
	if c.cursorSeq != 2 || string(c.cursor.Image) != "png" {
		t.Fatalf("a move: seq %d, %v", c.cursorSeq, c.cursor)
	}
	if got := pointerFor(c.cursor, 0); string(got.Image) != "png" {
		t.Fatalf("a viewer without the image was not sent it: %v", got)
	}
	if got := pointerFor(c.cursor, 1); len(got.Image) != 0 || got.X != 2 || len(c.cursor.Image) == 0 {
		t.Fatalf("a viewer with the image: %v, kept %v", got, c.cursor)
	}

	s, _ := newTest(t, true)
	server := connect.NewServer()
	inabav1connect.RegisterDesktopServiceHandler(server, s)
	mux := http.NewServeMux()
	if err := rpc.Mount(mux, server); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := inabav1connect.NewDesktopServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL)))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stream, err := client.WatchDisplay(ctx, &inabav1.DesktopCaptureStart{DisplayId: 7, CursorApart: true})
	if err != nil {
		t.Fatal(err)
	}
	var images, moves int
	for moves < 3 {
		f, err := stream.Receive()
		if err != nil {
			t.Fatal(err)
		}
		if f.Cursor == nil {
			continue
		}
		if len(f.Cursor.Image) > 0 {
			images++
		}
		if f.Cursor.Css != "text" || images != 1 {
			t.Fatalf("pointer %v after %d images", f.Cursor, images)
		}
		moves++
	}
	cancel()
}

func TestNoDesktopSaysWhy(t *testing.T) {
	s, _ := newTest(t, true)
	desk.Register(nil)
	if st := s.describe(context.Background(), s.host); st.Available || st.Detail != desk.ErrNone.Error() {
		t.Fatalf("state: %v", st)
	}
}

// toRGBA drops rows' padding and swaps blue and red.
func TestToRGBA(t *testing.T) {
	f := &desk.Frame{Width: 1, Height: 2, Stride: 8, Data: []byte{1, 2, 3, 4, 9, 9, 9, 9, 5, 6, 7, 8}}
	var dst image.RGBA
	toRGBA(&dst, f)
	if got := dst.Pix; string(got) != string([]byte{3, 2, 1, 255, 7, 6, 5, 255}) {
		t.Fatalf("pixels %v", got)
	}
}

// What one frame costs the host: BGRA to RGBA and JPEG, as the stream does.
func BenchmarkEncode(b *testing.B) {
	for _, size := range [][2]int{{960, 540}, {1920, 1080}, {2560, 1440}} {
		b.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(b *testing.B) {
			f := frame(size[0], size[1])
			for i := range f.Data {
				f.Data[i] = byte(i * 7)
			}
			var rgba image.RGBA
			var out bytes.Buffer
			for b.Loop() {
				toRGBA(&rgba, f)
				out.Reset()
				_ = jpeg.Encode(&out, &rgba, &jpeg.Options{Quality: jpegQuality})
			}
		})
	}
}

func TestKeepAwakeIsHeldWhileOn(t *testing.T) {
	held := 0
	keepAwake = func() (func(), error) { held++; return func() { held-- }, nil }
	t.Cleanup(func() { keepAwake = systemAwake })
	s, _ := newTest(t, false)
	ctx := rpc.Trusted(context.Background())
	for _, c := range []struct {
		on   bool
		want int
	}{{true, 1}, {true, 1}, {false, 0}, {true, 1}} {
		if _, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{KeepAwake: c.on}); err != nil || held != c.want {
			t.Fatalf("saved keep awake %v: held %d, want %d (%v)", c.on, held, c.want, err)
		}
	}
	s.stop()
	if held != 0 {
		t.Fatalf("the module stopped, but %d holds remain", held)
	}
	// One that cannot be held is not saved as on.
	if _, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{}); err != nil {
		t.Fatal(err)
	}
	keepAwake = func() (func(), error) { return nil, fmt.Errorf("no") }
	if _, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{KeepAwake: true}); connect.CodeOf(err) != connect.CodeFailedPrecondition || s.settings.KeepAwake {
		t.Fatalf("an unheld keep awake: %v, saved %v", err, s.settings.KeepAwake)
	}
}

// A pointer drawn in for a viewer from before cursor_apart: scaled to the picture, its hot spot where it points, its
// see-through pixels leaving the picture be.
func TestDrawPointer(t *testing.T) {
	look := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	look.Pix = []byte{255, 255, 255, 255, 0, 0, 0, 0}
	dst := image.NewRGBA(image.Rect(0, 0, 9, 5))
	drawPointer(dst, look, &inabav1.DesktopCursor{X: 3, Y: 2, HotX: 1, Visible: true}, 2)
	// At 2x the image is 4 by 2 from (4, 4): its opaque half at x 4 and 5, its second row off the picture.
	for x := range 9 {
		want := byte(0)
		if x == 4 || x == 5 {
			want = 255
		}
		if got := dst.Pix[dst.PixOffset(x, 4)]; got != want {
			t.Fatalf("x %d: %d, want %d", x, got, want)
		}
	}
}

// A viewer that did not ask for the pointer apart, joining a capture that sends it apart, gets it drawn into its
// pictures, and no pointer apart.
func TestMixedViewersGetPictures(t *testing.T) {
	s, _ := newTest(t, true)
	server := connect.NewServer()
	inabav1connect.RegisterDesktopServiceHandler(server, s)
	mux := http.NewServeMux()
	if err := rpc.Mount(mux, server); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := inabav1connect.NewDesktopServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL)))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	first, err := client.WatchDisplay(ctx, &inabav1.DesktopCaptureStart{DisplayId: 7, CursorApart: true})
	if err != nil {
		t.Fatal(err)
	}
	for {
		f, err := first.Receive()
		if err != nil {
			t.Fatal(err)
		}
		if len(f.Data) > 0 {
			break
		}
	}
	old, err := client.WatchDisplay(ctx, &inabav1.DesktopCaptureStart{DisplayId: 7})
	if err != nil {
		t.Fatal(err)
	}
	for pictures := 0; pictures < 3; {
		f, err := old.Receive()
		if err != nil {
			t.Fatal(err)
		}
		if f.Cursor != nil {
			t.Fatalf("a pointer apart for a viewer that did not ask: %v", f.Cursor)
		}
		if len(f.Data) == 0 {
			continue
		}
		pictures++
		img, err := jpeg.Decode(bytes.NewReader(f.Data))
		if err != nil {
			t.Fatal(err)
		}
		lit := false
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y && !lit; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				if r, _, _, _ := img.At(x, y).RGBA(); r > 0xc000 {
					lit = true
					break
				}
			}
		}
		if !lit {
			t.Fatalf("picture %d has no pointer drawn in", pictures)
		}
	}
	s.mu.Lock()
	casts := len(s.host.casts)
	s.mu.Unlock()
	if casts != 1 {
		t.Fatalf("%d captures for one display", casts)
	}
}
