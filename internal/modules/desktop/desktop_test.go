package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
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

func (f *fake) Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*desk.Frame)) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(5 * time.Millisecond):
			sink(frame(64, 36))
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
	t.Cleanup(end)
	s := &service{life: life, end: end, settings: &inabav1.DesktopSettings{AgentAccess: access}, state: &inabav1.DesktopState{}, changed: make(chan struct{}), casts: map[uint32]*cast{}}
	if err := s.startAgent(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stopAgent)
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

// An agent's positions are in its screenshot's pixels, and land in the display's.
func TestAgentInputIsScaledFromItsScreenshot(t *testing.T) {
	s, f := newTest(t, true)
	cs := dial(t, s, "t1")
	if res := call(t, cs, "desktop_screenshot", nil); res.IsError || res.Content[1].(*mcp.ImageContent).MIMEType != "image/jpeg" {
		t.Fatalf("screenshot: %+v", res.Content)
	}
	if res := call(t, cs, "desktop_input", map[string]any{"action": "click", "x": 784, "y": 441}); res.IsError {
		t.Fatalf("click: %+v", res.Content)
	}
	click := f.inputs[0].GetClick()
	if f.inputs[0].DisplayId != 7 || click.X != 1920 || click.Y != 1080 || click.Count != 1 || click.Button != inabav1.DesktopButton_DESKTOP_BUTTON_LEFT {
		t.Fatalf("click sent: %v", f.inputs[0])
	}
	st, _ := s.snapshot()
	if st.Control != inabav1.DesktopControl_DESKTOP_CONTROL_AGENT || st.AgentThreadId != "t1" || st.AgentPointer.GetX() != 1920 || st.AgentPointer.GetSeq() != 1 {
		t.Fatalf("state: %v", st)
	}
	if res := call(t, cs, "desktop_input", map[string]any{"action": "fly"}); !res.IsError {
		t.Fatal("an unknown action went through")
	}
	// The turn's end gives the desktop back.
	s.agentDone("t1")
	if st, _ := s.snapshot(); st.Control != inabav1.DesktopControl_DESKTOP_CONTROL_UNSPECIFIED {
		t.Fatalf("after the turn: %v", st.Control)
	}
}

// While a person has the desktop the agent waits, answers before its client gives up, and
// acts once it is given back; the person is refused while the agent has it.
func TestPeopleAndAgentsTakeTurns(t *testing.T) {
	s, f := newTest(t, true)
	callBudget = 100 * time.Millisecond
	t.Cleanup(func() { callBudget = 45 * time.Second })
	cs := dial(t, s, "t1")
	if _, err := s.SetDesktopControl(rpc.Trusted(context.Background()), &inabav1.SetDesktopControlRequest{Control: inabav1.DesktopControl_DESKTOP_CONTROL_USER}); err != nil {
		t.Fatal(err)
	}
	res := call(t, cs, "desktop_input", map[string]any{"action": "type", "text": "hi"})
	var out inputOut
	_ = json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out)
	if res.IsError || !out.Waiting || len(f.inputs) != 0 {
		t.Fatalf("while a person has it: %+v %v", res.Content, f.inputs)
	}
	if _, err := s.SetDesktopControl(rpc.Trusted(context.Background()), &inabav1.SetDesktopControlRequest{}); err != nil {
		t.Fatal(err)
	}
	if res := call(t, cs, "desktop_input", map[string]any{"action": "type", "text": "hi"}); res.IsError || len(f.inputs) != 1 {
		t.Fatalf("once given back: %+v", res.Content)
	}
	in := &inabav1.SendDesktopInputRequest{Input: &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 1}}}}
	if _, err := s.SendDesktopInput(rpc.Trusted(context.Background()), in); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatal("a person acted while the agent had the desktop")
	}
	// Given back, it is no one's: a person's input waits for them to take it again.
	s.agentDone("t1")
	if _, err := s.SendDesktopInput(rpc.Trusted(context.Background()), in); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatal("a person acted on a desktop given back")
	}
	if _, err := s.SetDesktopControl(rpc.Trusted(context.Background()), &inabav1.SetDesktopControlRequest{Control: inabav1.DesktopControl_DESKTOP_CONTROL_USER}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendDesktopInput(rpc.Trusted(context.Background()), in); err != nil {
		t.Fatalf("a person who took it: %v", err)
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
			casts := len(s.casts)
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
	casts := len(s.casts)
	s.mu.Unlock()
	st, _ := s.snapshot()
	if casts != 1 || len(st.Captures) != 1 || st.Captures[0].Viewers != 2 || st.Captures[0].FramesOut == 0 {
		t.Fatalf("casts %d, stats %v", casts, st.Captures)
	}
	stopA()
	stopB()
	ended()
}

func TestNoDesktopSaysWhy(t *testing.T) {
	s, _ := newTest(t, true)
	desk.Register(nil)
	if st := s.describe(context.Background()); st.Available || st.Detail != desk.ErrNone.Error() {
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
