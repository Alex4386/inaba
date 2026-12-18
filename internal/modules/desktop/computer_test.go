package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
)

func TestKeyOf(t *testing.T) {
	for in, want := range map[string]*inabav1.DesktopKey{
		"Return":         {Key: "Enter"},
		"a":              {Key: "a"},
		"ctrl+shift+Tab": {Key: "Tab", Modifiers: []string{"Control", "Shift"}},
		"Page_Down":      {Key: "PageDown"},
		"Prior":          {Key: "PageUp"},
		"super+l":        {Key: "l", Modifiers: []string{"Meta"}},
		"alt+F4":         {Key: "F4", Modifiers: []string{"Alt"}},
		"BackSpace":      {Key: "Backspace"},
		"space":          {Key: "Space"},
		"Up":             {Key: "ArrowUp"},
		"ctrl+minus":     {Key: "-", Modifiers: []string{"Control"}},
		"ctrl++":         {Key: "+", Modifiers: []string{"Control"}},
		"+":              {Key: "+"},
		"shift":          {Key: "Shift"},
		"ctrl+shift":     {Key: "Shift", Modifiers: []string{"Control"}},
		"cmd+c":          {Key: "c", Modifiers: []string{"Meta"}},
	} {
		got, err := keyOf(in)
		if err != nil || !proto.Equal(got, want) {
			t.Errorf("keyOf(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "Hyper", "foo+a", "ctrl+"} {
		if _, err := keyOf(in); err == nil {
			t.Errorf("keyOf(%q) went through", in)
		}
	}
	if _, err := keyOf("Bogus"); err == nil || !strings.Contains(err.Error(), "Page_Up") {
		t.Errorf("an unknown key does not say what is accepted: %v", err)
	}
}

func textOf(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	return res.Content[0].(*mcp.TextContent).Text
}

func shoot(t *testing.T, cs *mcp.ClientSession) {
	t.Helper()
	if res := call(t, cs, "desktop_screenshot", nil); res.IsError || res.Content[1].(*mcp.ImageContent).MIMEType != "image/jpeg" {
		t.Fatalf("screenshot: %+v", res.Content)
	}
}

// An agent's positions are in its screenshot's pixels, and land in the display's.
func TestAgentInputIsScaledFromItsScreenshot(t *testing.T) {
	s, f := newTest(t, true)
	cs := dial(t, s, "t1")
	shoot(t, cs)
	if res := call(t, cs, "desktop_left_click", map[string]any{"coordinate": []int{784, 441}}); res.IsError || textOf(t, res) != "OK" {
		t.Fatalf("click: %+v", res.Content)
	}
	click := f.inputs[0].GetClick()
	if f.inputs[0].DisplayId != 7 || click.X != 1920 || click.Y != 1080 || click.Count != 1 || click.Button != inabav1.DesktopButton_DESKTOP_BUTTON_LEFT {
		t.Fatalf("click sent: %v", f.inputs[0])
	}
	st, _ := s.snapshot(s.host)
	if st.Control != inabav1.DesktopControl_DESKTOP_CONTROL_AGENT || st.AgentThreadId != "t1" || st.AgentPointer.GetX() != 1920 || st.AgentPointer.GetSeq() != 2 || st.AgentPointer.GetAction() != "left_click" {
		t.Fatalf("state: %v", st)
	}
	for _, bad := range []map[string]any{{"coordinate": []int{1}}, {"text": "hyper"}} {
		if res := call(t, cs, "desktop_left_click", bad); !res.IsError {
			t.Fatalf("%v went through", bad)
		}
	}
	// The turn's end gives the desktop back.
	s.agentDone("t1")
	if st, _ := s.snapshot(s.host); st.Control != inabav1.DesktopControl_DESKTOP_CONTROL_UNSPECIFIED {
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
	res := call(t, cs, "desktop_type", map[string]any{"text": "hi"})
	var out inputOut
	_ = json.Unmarshal([]byte(textOf(t, res)), &out)
	if res.IsError || !out.Waiting || len(f.inputs) != 0 {
		t.Fatalf("while a person has it: %+v %v", res.Content, f.inputs)
	}
	if _, err := s.SetDesktopControl(rpc.Trusted(context.Background()), &inabav1.SetDesktopControlRequest{}); err != nil {
		t.Fatal(err)
	}
	if res := call(t, cs, "desktop_type", map[string]any{"text": "hi"}); res.IsError || len(f.inputs) != 1 {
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

func key(name string, action inabav1.DesktopKey_Action, mods ...string) *inabav1.DesktopInput {
	return &inabav1.DesktopInput{DisplayId: 7, Event: &inabav1.DesktopInput_Key{Key: &inabav1.DesktopKey{Key: name, Modifiers: mods, Action: action}}}
}

func click(x, y float64, b inabav1.DesktopButton, count uint32, mods ...string) *inabav1.DesktopInput {
	return &inabav1.DesktopInput{DisplayId: 7, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: x, Y: y, Button: b, Count: count, Modifiers: mods}}}
}

const (
	left   = inabav1.DesktopButton_DESKTOP_BUTTON_LEFT
	press  = inabav1.DesktopKey_ACTION_PRESS
	down   = inabav1.DesktopKey_ACTION_DOWN
	up     = inabav1.DesktopKey_ACTION_UP
	center = 784 // of the screenshot, 1920 on the display
)

// pointer is what watchers are shown, on display 7.
func pointer(action string, x, y float64, detail string) *inabav1.DesktopPointer {
	return &inabav1.DesktopPointer{DisplayId: 7, X: x, Y: y, Action: action, Detail: detail}
}

func with(p *inabav1.DesktopPointer, change func(*inabav1.DesktopPointer)) *inabav1.DesktopPointer {
	change(p)
	return p
}

// Each tool sends the input it names, in order, and shows watchers what it did; the steps run
// one after another, so those without a coordinate act where the one before left the cursor.
func TestEachToolSendsItsInput(t *testing.T) {
	s, f := newTest(t, true)
	cs := dial(t, s, "t1")
	shoot(t, cs)
	// Before anything says where the cursor is, a screenshot is shown nowhere.
	if st, _ := s.snapshot(s.host); !proto.Equal(st.AgentPointer, &inabav1.DesktopPointer{Action: "screenshot", Seq: 1}) {
		t.Fatalf("after a screenshot: %v", st.AgentPointer)
	}
	at := []int{center, 441}
	held := func(p *inabav1.DesktopPointer) { p.Held = true }
	for _, c := range []struct {
		tool string
		args map[string]any
		want []*inabav1.DesktopInput
		ptr  *inabav1.DesktopPointer
	}{
		{"desktop_right_click", map[string]any{"coordinate": at, "text": "ctrl+shift"}, []*inabav1.DesktopInput{click(1920, 1080, inabav1.DesktopButton_DESKTOP_BUTTON_RIGHT, 1, "Control", "Shift")}, pointer("right_click", 1920, 1080, "")},
		{"desktop_middle_click", map[string]any{"coordinate": at}, []*inabav1.DesktopInput{click(1920, 1080, inabav1.DesktopButton_DESKTOP_BUTTON_MIDDLE, 1)}, pointer("middle_click", 1920, 1080, "")},
		{"desktop_double_click", map[string]any{"coordinate": at}, []*inabav1.DesktopInput{click(1920, 1080, left, 2)}, pointer("double_click", 1920, 1080, "")},
		{"desktop_triple_click", map[string]any{"coordinate": at}, []*inabav1.DesktopInput{click(1920, 1080, left, 3)}, pointer("triple_click", 1920, 1080, "")},
		{"desktop_left_click_drag", map[string]any{"start_coordinate": []int{392, 0}, "coordinate": at, "text": "shift"}, []*inabav1.DesktopInput{
			key("Shift", down),
			{DisplayId: 7, Event: &inabav1.DesktopInput_Drag{Drag: &inabav1.DesktopDrag{FromX: 960, ToX: 1920, ToY: 1080, Button: left}}},
			key("Shift", up)}, with(pointer("left_click_drag", 1920, 1080, ""), func(p *inabav1.DesktopPointer) { p.FromX = 960 })},
		{"desktop_mouse_move", map[string]any{"coordinate": []int{392, 441}}, []*inabav1.DesktopInput{{DisplayId: 7, Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 960, Y: 1080}}}}, pointer("mouse_move", 960, 1080, "")},
		// No coordinate: where the move left it.
		{"desktop_left_click", nil, []*inabav1.DesktopInput{click(960, 1080, left, 1)}, pointer("left_click", 960, 1080, "")},
		// Those that do not move the pointer are shown where it is.
		{"desktop_zoom", map[string]any{"region": []int{0, 0, 392, 441}}, nil, with(pointer("zoom", 960, 1080, ""), func(p *inabav1.DesktopPointer) { p.Region = &inabav1.DesktopRect{Width: 960, Height: 1080} })},
		{"desktop_cursor_position", nil, nil, pointer("cursor_position", 960, 1080, "")},
		{"desktop_left_mouse_down", nil, []*inabav1.DesktopInput{{DisplayId: 7, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{Button: left, Action: down}}}}, with(pointer("left_mouse_down", 960, 1080, ""), held)},
		// Held through other acts, until let go.
		{"desktop_mouse_move", map[string]any{"coordinate": at}, []*inabav1.DesktopInput{{DisplayId: 7, Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 1920, Y: 1080}}}}, with(pointer("mouse_move", 1920, 1080, ""), held)},
		{"desktop_left_mouse_up", nil, []*inabav1.DesktopInput{{DisplayId: 7, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{Button: left, Action: up}}}}, pointer("left_mouse_up", 1920, 1080, "")},
		// A left click lets go of it too.
		{"desktop_left_mouse_down", nil, []*inabav1.DesktopInput{{DisplayId: 7, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{Button: left, Action: down}}}}, with(pointer("left_mouse_down", 1920, 1080, ""), held)},
		{"desktop_left_click", nil, []*inabav1.DesktopInput{click(1920, 1080, left, 1)}, pointer("left_click", 1920, 1080, "")},
		{"desktop_scroll", map[string]any{"coordinate": at, "scroll_direction": "down", "scroll_amount": 3, "text": "alt"}, []*inabav1.DesktopInput{
			key("Alt", down),
			{DisplayId: 7, Event: &inabav1.DesktopInput_Scroll{Scroll: &inabav1.DesktopScroll{X: 1920, Y: 1080, Dy: 3}}},
			key("Alt", up)}, pointer("scroll", 1920, 1080, "down 3")},
		{"desktop_scroll", map[string]any{"scroll_direction": "left", "scroll_amount": 2}, []*inabav1.DesktopInput{{DisplayId: 7, Event: &inabav1.DesktopInput_Scroll{Scroll: &inabav1.DesktopScroll{X: 1920, Y: 1080, Dx: -2}}}}, pointer("scroll", 1920, 1080, "left 2")},
		// Only how many characters, never the text.
		{"desktop_type", map[string]any{"text": "pässwörd"}, []*inabav1.DesktopInput{{DisplayId: 7, Event: &inabav1.DesktopInput_Type{Type: &inabav1.DesktopType{Text: "pässwörd"}}}}, pointer("type", 1920, 1080, "8")},
		{"desktop_key", map[string]any{"text": "ctrl+s", "repeat": 2}, []*inabav1.DesktopInput{key("s", press, "Control"), key("s", press, "Control")}, pointer("key", 1920, 1080, "ctrl+s")},
		// Held while it lasts, not once it has ended.
		{"desktop_hold_key", map[string]any{"text": "shift+a", "duration": 0.01}, []*inabav1.DesktopInput{key("Shift", down), key("a", down), key("a", up), key("Shift", up)}, pointer("hold_key", 1920, 1080, "shift+a 0.01")},
		{"desktop_wait", map[string]any{"duration": 0.01}, nil, pointer("wait", 1920, 1080, "0.01")},
	} {
		f.inputs = nil
		before, _ := s.snapshot(s.host)
		res := call(t, cs, c.tool, c.args)
		if res.IsError || len(c.want) > 0 && textOf(t, res) != "OK" {
			t.Fatalf("%s: %+v", c.tool, res.Content)
		}
		st, _ := s.snapshot(s.host)
		c.ptr.Seq = before.AgentPointer.GetSeq() + 1
		if !proto.Equal(st.AgentPointer, c.ptr) {
			t.Fatalf("%s showed %v, want %v", c.tool, st.AgentPointer, c.ptr)
		}
		if len(f.inputs) != len(c.want) {
			t.Fatalf("%s sent %v, want %v", c.tool, f.inputs, c.want)
		}
		for i := range c.want {
			if !proto.Equal(f.inputs[i], c.want[i]) {
				t.Fatalf("%s sent %v, want %v", c.tool, f.inputs[i], c.want[i])
			}
		}
	}
	for tool, args := range map[string]map[string]any{
		"desktop_scroll":   {"scroll_direction": "sideways", "scroll_amount": 1},
		"desktop_key":      {"text": "a", "repeat": 101},
		"desktop_hold_key": {"text": "a", "duration": longest + 1},
		"desktop_wait":     {"duration": 0},
	} {
		if res := call(t, cs, tool, args); !res.IsError {
			t.Errorf("%s %v went through", tool, args)
		}
	}
}

// failing is a desktop whose drags and scrolls fail.
type failing struct{ *fake }

func (f failing) Input(ctx context.Context, in *inabav1.DesktopInput) error {
	_ = f.fake.Input(ctx, in)
	if in.GetDrag() != nil || in.GetScroll() != nil {
		return errors.New("no")
	}
	return nil
}

func TestModifiersAreReleasedWhenInputFails(t *testing.T) {
	s, f := newTest(t, true)
	desk.Register(failing{f})
	cs := dial(t, s, "t1")
	for tool, args := range map[string]map[string]any{
		"desktop_left_click_drag": {"start_coordinate": []int{0, 0}, "coordinate": []int{1, 1}, "text": "ctrl+shift"},
		"desktop_scroll":          {"coordinate": []int{0, 0}, "scroll_direction": "up", "scroll_amount": 1, "text": "ctrl+shift"},
	} {
		f.inputs = nil
		if res := call(t, cs, tool, args); !res.IsError {
			t.Fatalf("%s: a failed input answered %+v", tool, res.Content)
		}
		if len(f.inputs) != 5 || !proto.Equal(f.inputs[3], key("Shift", up)) || !proto.Equal(f.inputs[4], key("Control", up)) {
			t.Fatalf("%s sent %v", tool, f.inputs)
		}
	}
}

// pointing is a desktop that tells where its pointer is.
type pointing struct{ *fake }

func (pointing) Pointer(context.Context, uint32) (float64, float64, error) { return 1920, 1080, nil }

func TestCursorPosition(t *testing.T) {
	s, f := newTest(t, true)
	cs := dial(t, s, "t1")
	shoot(t, cs)
	if res := call(t, cs, "desktop_cursor_position", nil); !res.IsError {
		t.Fatalf("a desktop that cannot tell, before any agent moved it: %+v", res.Content)
	}
	call(t, cs, "desktop_mouse_move", map[string]any{"coordinate": []int{392, 441}})
	if got := textOf(t, call(t, cs, "desktop_cursor_position", nil)); !strings.HasPrefix(got, "X=392, Y=441 (") {
		t.Fatalf("where the agent put it: %q", got)
	}
	desk.Register(pointing{f})
	if got := textOf(t, call(t, cs, "desktop_cursor_position", nil)); got != "X=784, Y=441" {
		t.Fatalf("from the desktop: %q", got)
	}
	// Told from this display's corner but outside it, the pointer is on another display.
	desk.Register(elsewhere{f})
	if res := call(t, cs, "desktop_cursor_position", nil); !res.IsError {
		t.Fatalf("a pointer on another display: %+v", res.Content)
	}
}

// elsewhere is a desktop whose pointer is on another display than the one asked.
type elsewhere struct{ *fake }

func (elsewhere) Pointer(context.Context, uint32) (float64, float64, error) { return -1420, 300, nil }

// A zoom's region is not drawn when where the agent is on that display is not known.
func TestZoomRegionStaysOnItsDisplay(t *testing.T) {
	s, _ := newTest(t, true)
	cs := dial(t, s, "t1")
	shoot(t, cs)
	if res := call(t, cs, "desktop_zoom", map[string]any{"region": []int{0, 0, 392, 441}}); res.IsError {
		t.Fatalf("zoom: %+v", res.Content)
	}
	if st, _ := s.snapshot(s.host); st.AgentPointer.GetRegion() != nil || st.AgentPointer.GetDisplayId() != 0 {
		t.Fatalf("shown %v", st.AgentPointer)
	}
}

// The region is cut from the full-size picture, in the screenshot's pixels, and fills a screenshot's size.
func TestZoomed(t *testing.T) {
	full := image.NewRGBA(image.Rect(0, 0, 3200, 1800))
	red := color.RGBA{255, 0, 0, 255}
	for y := 540; y < 1080; y++ {
		for x := 960; x < 1920; x++ {
			full.SetRGBA(x, y, red)
		}
	}
	img, err := zoomed(full, []float64{480, 270, 960, 540}, 1600, 900)
	if err != nil || img.Rect.Dx() != shotDimension || img.Rect.Dy() != 882 {
		t.Fatalf("zoomed to %v (%v)", img.Rect, err)
	}
	for _, p := range []image.Point{{0, 0}, {shotDimension - 1, 881}, {784, 441}} {
		if got := img.RGBAAt(p.X, p.Y); got != red {
			t.Fatalf("at %v: %v", p, got)
		}
	}
	// Past the edge, it is the part on the screen.
	if img, err := zoomed(full, []float64{1500, 800, 1700, 1000}, 1600, 900); err != nil || img.Rect.Dx() != shotDimension || img.Rect.Dy() != shotDimension {
		t.Fatalf("clamped to %v (%v)", img.Rect, err)
	}
	if _, err := zoomed(full, []float64{1700, 1000, 1800, 1100}, 1600, 900); err == nil {
		t.Fatal("a region off the screen went through")
	}
}

// big is a desktop that gives its full size when asked.
type big struct {
	*fake
	asked *uint32
}

func (b big) Screenshot(ctx context.Context, req *inabav1.DesktopScreenshot) (*desk.Frame, error) {
	*b.asked = req.MaxDimension
	if req.MaxDimension == 0 {
		return frame(3840, 2160), nil
	}
	return b.fake.Screenshot(ctx, req)
}

func TestZoomTool(t *testing.T) {
	s, f := newTest(t, true)
	asked := uint32(1)
	desk.Register(big{f, &asked})
	cs := dial(t, s, "t1")
	shoot(t, cs)
	res := call(t, cs, "desktop_zoom", map[string]any{"region": []int{0, 0, 392, 441}})
	if res.IsError || asked != 0 {
		t.Fatalf("zoom: %+v, asked for %d", res.Content, asked)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Content[0].(*mcp.ImageContent).Data))
	if err != nil || cfg.Width != 1394 || cfg.Height != shotDimension {
		t.Fatalf("picture %dx%d (%v)", cfg.Width, cfg.Height, err)
	}
	if res := call(t, cs, "desktop_zoom", map[string]any{"region": []int{10, 10, 5, 20}}); !res.IsError {
		t.Fatal("a region with its corners swapped went through")
	}
}

// A button an agent left down is let go once the desktop is not its own: its turn ended, or a
// person took it.
func TestHeldButtonIsLetGo(t *testing.T) {
	s, f := newTest(t, true)
	cs := dial(t, s, "t1")
	released := func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		last := f.inputs[len(f.inputs)-1].GetClick()
		return last != nil && last.Action == up
	}
	call(t, cs, "desktop_left_mouse_down", nil)
	if released() {
		t.Fatal("let go at once")
	}
	s.agentDone("t1")
	if st, _ := s.snapshot(s.host); !released() || s.host.held != nil || st.AgentPointer.GetHeld() {
		t.Fatalf("after the turn: %v, %v", f.inputs, st.AgentPointer)
	}
	call(t, cs, "desktop_left_mouse_down", nil)
	if _, err := s.SetDesktopControl(rpc.Trusted(context.Background()), &inabav1.SetDesktopControlRequest{Control: inabav1.DesktopControl_DESKTOP_CONTROL_USER}); err != nil {
		t.Fatal(err)
	}
	if !released() || s.host.held != nil {
		t.Fatalf("once a person took it: %v", f.inputs)
	}
}

// Keys held are let go as soon as a person takes the desktop, not when the hold ends.
func TestHoldEndsWhenAPersonTakesTheDesktop(t *testing.T) {
	s, f := newTest(t, true)
	cs := dial(t, s, "t1")
	go func() {
		for {
			f.mu.Lock()
			n := len(f.inputs)
			f.mu.Unlock()
			if n > 0 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		_, _ = s.SetDesktopControl(rpc.Trusted(context.Background()), &inabav1.SetDesktopControlRequest{Control: inabav1.DesktopControl_DESKTOP_CONTROL_USER})
	}()
	start := time.Now()
	res := call(t, cs, "desktop_hold_key", map[string]any{"text": "shift", "duration": 30})
	var out inputOut
	_ = json.Unmarshal([]byte(textOf(t, res)), &out)
	if res.IsError || !out.Waiting || time.Since(start) > 5*time.Second {
		t.Fatalf("hold: %+v after %v", res.Content, time.Since(start))
	}
	if st, _ := s.snapshot(s.host); len(f.inputs) != 2 || !proto.Equal(f.inputs[1], key("Shift", up)) || st.AgentPointer.GetHeld() {
		t.Fatalf("sent %v, shown %v", f.inputs, st.AgentPointer)
	}
}

// askThreads answers the desktop's question with answer, and keeps the thread's labels.
type askThreads struct {
	module.Threads
	answer string
	asked  int
	labels map[string]string
}

func (a *askThreads) GetThread(context.Context, *inabav1.GetThreadRequest) (*inabav1.Thread, error) {
	return &inabav1.Thread{Id: "t1", Labels: a.labels}, nil
}

func (a *askThreads) Ask(context.Context, string, *inabav1.PermissionRequest) (string, string, error) {
	a.asked++
	return a.answer, "u1", nil
}

func (a *askThreads) SetLabel(_, key, value string) error {
	a.labels[key] = value
	return nil
}

// Unless the host lets agents use the desktop outright, the thread's people are asked in the chat once a turn, or
// once in the thread.
func TestTheAgentAsksInTheChatBeforeUsingTheDesktop(t *testing.T) {
	s, _ := newTest(t, true)
	s.settings.AgentAutoAllow = false
	th := &askThreads{answer: "reject_once", labels: map[string]string{}}
	s.threads = th
	cs := dial(t, s, "t1")
	click := map[string]any{"coordinate": []int{10, 10}}
	if res := call(t, cs, "desktop_left_click", click); !res.IsError || !strings.Contains(textOf(t, res), "did not allow") || th.asked != 1 {
		t.Fatalf("denied: %+v, asked %d", res.Content, th.asked)
	}
	th.answer = "allow_once"
	shoot(t, cs)
	if res := call(t, cs, "desktop_left_click", click); res.IsError || th.asked != 2 {
		t.Fatalf("allowed once: %+v, asked %d", res.Content, th.asked)
	}
	s.agentDone("t1")
	th.answer = "allow_always"
	shoot(t, cs)
	s.agentDone("t1")
	shoot(t, cs)
	if th.asked != 3 || th.labels[desktopAllowedLabel] == "" {
		t.Fatalf("allowed in the thread: asked %d, labels %v", th.asked, th.labels)
	}
}
