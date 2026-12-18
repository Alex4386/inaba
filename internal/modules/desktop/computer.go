package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png" // a provider's PNG frames, for zoom
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
)

// The desktop's input tools are Anthropic's computer-use toolset (computer_toolset_20260801),
// one tool per action, named desktop_<action>: the actions and inputs Claude was trained on.

// longest is how long hold_key and wait may take: less than callBudget, so the call answers
// before its client gives up.
const longest = 40

// shotQuality is the JPEG quality of an agent's screenshots and zooms.
const shotQuality = 80

func (t *tools) addComputer(server *mcp.Server) {
	click := func(name, what string, button inabav1.DesktopButton, count uint32) {
		mcp.AddTool(server, &mcp.Tool{Name: "desktop_" + name, Description: what + " at the given coordinate, in the pixels of your last desktop_screenshot (the cursor's current position when omitted), optionally holding modifier keys."},
			func(ctx context.Context, _ *mcp.CallToolRequest, in clickIn) (*mcp.CallToolResult, any, error) {
				return t.click(ctx, name, in, button, count)
			})
	}
	click("left_click", "Click the left mouse button", inabav1.DesktopButton_DESKTOP_BUTTON_LEFT, 1)
	click("right_click", "Click the right mouse button", inabav1.DesktopButton_DESKTOP_BUTTON_RIGHT, 1)
	click("middle_click", "Click the middle mouse button", inabav1.DesktopButton_DESKTOP_BUTTON_MIDDLE, 1)
	click("double_click", "Double-click the left mouse button", inabav1.DesktopButton_DESKTOP_BUTTON_LEFT, 2)
	click("triple_click", "Triple-click the left mouse button", inabav1.DesktopButton_DESKTOP_BUTTON_LEFT, 3)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_zoom", Description: "View a region of the screen at full resolution: region is [x0, y0, x1, y1], its top-left and bottom-right corners in the pixels of your last desktop_screenshot. Coordinates for the other tools stay in that screenshot's pixels."}, t.zoom)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_left_click_drag", Description: "Click and drag the left mouse button from start_coordinate to coordinate, in the pixels of your last desktop_screenshot, optionally holding modifier keys."}, t.drag)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_mouse_move", Description: "Move the cursor to the given coordinate, in the pixels of your last desktop_screenshot."}, t.move)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_left_mouse_down", Description: "Press the left mouse button at the cursor's current position, and hold it until desktop_left_mouse_up; move the cursor first with desktop_mouse_move."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in displayIn) (*mcp.CallToolResult, any, error) {
			return t.button(ctx, "left_mouse_down", in, inabav1.DesktopKey_ACTION_DOWN)
		})
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_left_mouse_up", Description: "Release the left mouse button at the cursor's current position."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in displayIn) (*mcp.CallToolResult, any, error) {
			return t.button(ctx, "left_mouse_up", in, inabav1.DesktopKey_ACTION_UP)
		})
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_cursor_position", Description: "Get the cursor's current position, as X=..., Y=... in the pixels of your last desktop_screenshot."}, t.cursorPosition)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_scroll", Description: "Scroll the given number of wheel clicks in a direction (up, down, left or right) at the given coordinate, in the pixels of your last desktop_screenshot (the cursor's current position when omitted), optionally holding modifier keys."}, t.scroll)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_type", Description: "Type a string of text at the keyboard focus, as it is."}, t.typeText)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_key", Description: "Press a key or key combination, such as Return, ctrl+s or alt+Tab, with xdotool's names: " + keysDoc}, t.key)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_hold_key", Description: fmt.Sprintf("Hold a key or key combination down for duration seconds, at most %d, then release it.", longest)}, t.holdKey)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_wait", Description: fmt.Sprintf("Wait for duration seconds, at most %d, such as for something on screen to finish.", longest)}, t.wait)
}

type displayIn struct {
	DisplayID uint32 `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
}
type clickIn struct {
	DisplayID  uint32    `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
	Coordinate []float64 `json:"coordinate,omitempty" jsonschema:"[x, y] in the pixels of your last desktop_screenshot of this display. Default: the cursor's current position."`
	Text       string    `json:"text,omitempty" jsonschema:"Modifier keys to hold meanwhile: shift, ctrl, alt, super, or a combination such as ctrl+shift."`
}
type dragIn struct {
	DisplayID       uint32    `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
	StartCoordinate []float64 `json:"start_coordinate" jsonschema:"[x, y] where the drag starts, in the pixels of your last desktop_screenshot of this display."`
	Coordinate      []float64 `json:"coordinate" jsonschema:"[x, y] where the drag ends."`
	Text            string    `json:"text,omitempty" jsonschema:"Modifier keys to hold meanwhile: shift, ctrl, alt, super, or a combination such as ctrl+shift."`
}
type moveIn struct {
	DisplayID  uint32    `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
	Coordinate []float64 `json:"coordinate" jsonschema:"[x, y] in the pixels of your last desktop_screenshot of this display."`
}
type scrollIn struct {
	DisplayID  uint32    `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
	Coordinate []float64 `json:"coordinate,omitempty" jsonschema:"[x, y] in the pixels of your last desktop_screenshot of this display. Default: the cursor's current position."`
	Direction  string    `json:"scroll_direction" jsonschema:"up, down, left or right"`
	Amount     int       `json:"scroll_amount" jsonschema:"How many wheel clicks."`
	Text       string    `json:"text,omitempty" jsonschema:"Modifier keys to hold meanwhile: shift, ctrl, alt, super, or a combination such as ctrl+shift."`
}
type typeIn struct {
	DisplayID uint32 `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
	Text      string `json:"text" jsonschema:"The text to type."`
}
type keyIn struct {
	DisplayID uint32 `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
	Text      string `json:"text" jsonschema:"A key or a combination joined with +, such as Return, ctrl+s or alt+Tab."`
	Repeat    int    `json:"repeat,omitempty" jsonschema:"How many times to press it, 1 to 100. Default: 1."`
}
type holdIn struct {
	DisplayID uint32  `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
	Text      string  `json:"text" jsonschema:"A key or a combination joined with +, such as shift or ctrl+a."`
	Duration  float64 `json:"duration" jsonschema:"Seconds to hold it, at most 40."`
}
type waitIn struct {
	Duration float64 `json:"duration" jsonschema:"Seconds to wait, at most 40."`
}
type zoomIn struct {
	DisplayID uint32    `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
	Region    []float64 `json:"region" jsonschema:"[x0, y0, x1, y1]: the top-left and bottom-right corners in the pixels of your last desktop_screenshot of this display."`
}

// inputOut is an action's answer when it was not done.
type inputOut struct {
	// Waiting is set when a person has the desktop and the call gave up waiting.
	Waiting bool   `json:"waiting,omitempty"`
	Note    string `json:"note,omitempty"`
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// Key names, as the toolset gives them (xdotool's, any case), to DesktopKey's.
var keyNames = map[string]string{
	"return": "Enter", "enter": "Enter", "kp_enter": "Enter", "tab": "Tab", "escape": "Escape", "esc": "Escape",
	"backspace": "Backspace", "delete": "Delete", "space": "Space",
	"up": "ArrowUp", "down": "ArrowDown", "left": "ArrowLeft", "right": "ArrowRight",
	"arrowup": "ArrowUp", "arrowdown": "ArrowDown", "arrowleft": "ArrowLeft", "arrowright": "ArrowRight",
	"home": "Home", "end": "End", "page_up": "PageUp", "prior": "PageUp", "pageup": "PageUp",
	"page_down": "PageDown", "next": "PageDown", "pagedown": "PageDown",
	"f1": "F1", "f2": "F2", "f3": "F3", "f4": "F4", "f5": "F5", "f6": "F6", "f7": "F7", "f8": "F8", "f9": "F9", "f10": "F10", "f11": "F11", "f12": "F12",
	"minus": "-", "plus": "+", "equal": "=", "comma": ",", "period": ".", "slash": "/", "backslash": "\\",
	"semicolon": ";", "apostrophe": "'", "grave": "`", "bracketleft": "[", "bracketright": "]",
}

var modifierNames = map[string]string{
	"shift": "Shift", "ctrl": "Control", "control": "Control", "alt": "Alt", "option": "Alt",
	"super": "Meta", "cmd": "Meta", "command": "Meta", "meta": "Meta", "win": "Meta",
}

const keysDoc = "Return, Tab, Escape, BackSpace, Delete, space, Up, Down, Left, Right, Home, End, Page_Up (Prior), Page_Down (Next), F1 to F12, a single character, and the modifiers shift, ctrl, alt and super (cmd), joined with + such as ctrl+shift+Tab."

// keyOf is a key or a +-joined combination, as the toolset names them.
func keyOf(s string) (*inabav1.DesktopKey, error) {
	parts := strings.Split(s, "+")
	if s == "+" || strings.HasSuffix(s, "++") {
		parts = append(parts[:len(parts)-2], "+") // the plus key itself
	}
	last := parts[len(parts)-1]
	mods, err := modifiersOf(parts[:len(parts)-1])
	if err != nil {
		return nil, err
	}
	if m, ok := modifierNames[strings.ToLower(last)]; ok {
		return &inabav1.DesktopKey{Key: m, Modifiers: mods}, nil
	}
	if k, ok := keyNames[strings.ToLower(last)]; ok {
		return &inabav1.DesktopKey{Key: k, Modifiers: mods}, nil
	}
	if len([]rune(last)) == 1 {
		return &inabav1.DesktopKey{Key: last, Modifiers: mods}, nil
	}
	return nil, fmt.Errorf("No key %q. Keys: %s", last, keysDoc)
}

// modifiersOf is the modifiers named, as DesktopKey names them.
func modifiersOf(names []string) ([]string, error) {
	var out []string
	for _, n := range names {
		m, ok := modifierNames[strings.ToLower(strings.TrimSpace(n))]
		if !ok {
			return nil, fmt.Errorf("No modifier %q: shift, ctrl, alt or super, joined with + such as ctrl+shift.", n)
		}
		out = append(out, m)
	}
	return out, nil
}

// heldOf is the modifiers in a tool's text, which may be empty.
func heldOf(s string) ([]string, error) {
	if s == "" {
		return nil, nil
	}
	return modifiersOf(strings.Split(s, "+"))
}

// on is a display an agent acts on, on the thread's screen, and the scale from its screenshot's
// pixels to the display's.
type on struct {
	sc      *screen
	d       desk.Desktop
	display *inabav1.DesktopDisplay
	sx, sy  float64
}

func (t *tools) on(ctx context.Context, id uint32) (on, error) {
	sc, d, err := t.screen(ctx)
	if err != nil {
		return on{}, err
	}
	display, err := t.display(ctx, d, id)
	if err != nil {
		return on{}, err
	}
	// Positions are in the pixels of the thread's last screenshot, when it has taken one.
	o := on{sc: sc, d: d, display: display, sx: 1, sy: 1}
	t.s.mu.Lock()
	if shot, ok := t.s.agent.shots[shotKey(t.thread, display.Id)]; ok && shot[0] > 0 && shot[1] > 0 {
		o.sx, o.sy = float64(display.Width)/float64(shot[0]), float64(display.Height)/float64(shot[1])
	}
	t.s.mu.Unlock()
	return o, nil
}

// point is a coordinate in the screenshot's pixels, in the display's.
func (o on) point(c []float64) ([]float64, error) {
	if len(c) != 2 {
		return nil, errors.New("A coordinate is [x, y].")
	}
	return []float64{c[0] * o.sx, c[1] * o.sy}, nil
}

// cursor is where the pointer is on the display, in its pixels: as the desktop tells, or else
// where an agent last put it on this screen (the pointer is one for all on it), and then guessed.
func (t *tools) cursor(ctx context.Context, o on) (p []float64, guessed bool, err error) {
	if pd, ok := o.d.(desk.Pointer); ok {
		if x, y, err := pd.Pointer(ctx, o.display.Id); err == nil {
			// Desktops tell it from the display's corner wherever it is: outside, it is on another.
			if x < 0 || y < 0 || x >= float64(o.display.Width) || y >= float64(o.display.Height) {
				return nil, false, errors.New("The cursor is on another display: give a coordinate, or move it here first with desktop_mouse_move.")
			}
			return []float64{x, y}, false, nil
		}
	}
	t.s.mu.Lock()
	last := o.sc.state.AgentPointer
	t.s.mu.Unlock()
	if last != nil && last.DisplayId == o.display.Id {
		return []float64{last.X, last.Y}, true, nil
	}
	return nil, false, errors.New("Where the cursor is on this display is not known: give a coordinate, or move it first with desktop_mouse_move.")
}

// at is a coordinate given, or where the cursor is.
func (t *tools) at(ctx context.Context, o on, c []float64) ([]float64, error) {
	if c == nil {
		p, _, err := t.cursor(ctx, o)
		return p, err
	}
	return o.point(c)
}

func keyInput(display uint32, name string, action inabav1.DesktopKey_Action) *inabav1.DesktopInput {
	return &inabav1.DesktopInput{DisplayId: display, Event: &inabav1.DesktopInput_Key{Key: &inabav1.DesktopKey{Key: name, Action: action}}}
}

// show tells watchers what the agent did, at p in the display's pixels, or where the cursor is
// when the tool does not move it.
func (t *tools) show(ctx context.Context, o on, p []float64, ptr *inabav1.DesktopPointer) {
	if p == nil && o.display != nil {
		p, _, _ = t.cursor(ctx, o)
	}
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	o.sc.update(func(st *inabav1.DesktopState) {
		last := st.AgentPointer
		ptr.Seq = last.GetSeq() + 1
		// The left button stays held through other acts until it is let go.
		ptr.Held = ptr.Held || (o.sc.held != nil && ptr.Action != "left_mouse_up")
		// Where it is not known, it stays where it was: unset (display 0) before any is, which
		// watchers do not draw and cursor does not take for a place.
		if p != nil {
			ptr.DisplayId, ptr.X, ptr.Y = o.display.Id, p[0], p[1]
		} else if last != nil {
			ptr.DisplayId, ptr.X, ptr.Y = last.DisplayId, last.X, last.Y
		}
		// A zoom's region is in its own display's pixels: not drawn over another.
		if o.display == nil || ptr.DisplayId != o.display.Id {
			ptr.Region = nil
		}
		st.AgentPointer = ptr
	})
}

// act sends ins to the display once the agent has the desktop, with the keys in hold held
// down around them for pause, and shows watchers ptr at p (display pixels, or where the cursor is).
func (t *tools) act(ctx context.Context, o on, ptr *inabav1.DesktopPointer, p []float64, hold []string, pause time.Duration, ins ...*inabav1.DesktopInput) (*mcp.CallToolResult, any, error) {
	// A person who took the desktop keeps it; the call answers before its client gives up.
	if err := t.s.agentActs(ctx, o.sc, t.thread); errors.Is(err, errDeclined) || errors.Is(err, errUnanswered) {
		return nil, nil, err
	} else if err != nil {
		return waiting("The user has taken the desktop and has not given it back yet. Nothing was done. Call this tool again to keep waiting, or tell the user you are waiting.")
	}
	// A hold given back too late to fit in the call is not cut short and called a failure.
	if dl, ok := ctx.Deadline(); ok && pause > 0 && time.Until(dl) < pause {
		return waiting("The user has only just given the desktop back, too late for this hold to fit in the call. Nothing was done. Call this tool again.")
	}
	failed := func(err error) (*mcp.CallToolResult, any, error) {
		return nil, nil, fmt.Errorf("%s Call desktop_displays to check that the desktop can be used.", err)
	}
	pressed := 0
	holding := pause > 0
	defer func() {
		// Keys held are let go, last first, even when the input failed or the call ran out of time.
		release := context.WithoutCancel(ctx)
		for i := pressed - 1; i >= 0; i-- {
			_ = o.d.Input(release, keyInput(o.display.Id, hold[i], inabav1.DesktopKey_ACTION_UP))
		}
		if holding {
			t.s.mu.Lock()
			if ap := o.sc.state.AgentPointer; ap != nil && ap.Held && o.sc.held == nil {
				o.sc.update(func(st *inabav1.DesktopState) { st.AgentPointer.Held = false })
			}
			t.s.mu.Unlock()
		}
	}()
	for ; pressed < len(hold); pressed++ {
		if err := o.d.Input(ctx, keyInput(o.display.Id, hold[pressed], inabav1.DesktopKey_ACTION_DOWN)); err != nil {
			return failed(err)
		}
	}
	for _, in := range ins {
		in.DisplayId = o.display.Id
		if err := o.d.Input(ctx, in); err != nil {
			return failed(err)
		}
		// A left click or drag also lets go of a left button held down.
		if c, d := in.GetClick(), in.GetDrag(); (c != nil && c.Action == inabav1.DesktopKey_ACTION_PRESS && leftOf(c.Button)) || (d != nil && leftOf(d.Button)) {
			t.s.mu.Lock()
			o.sc.held = nil
			t.s.mu.Unlock()
		}
	}
	ptr.Held = ptr.Held || holding
	t.show(ctx, o, p, ptr)
	// Keys held for a while are let go at once when a person takes the desktop: it is theirs.
	for end := time.After(pause); pause > 0; {
		mine, changed := t.s.agentHas(o.sc, t.thread)
		if !mine {
			return waiting("The user took the desktop while the keys were held, so they were let go early. Call this tool again to hold them once it is given back.")
		}
		select {
		case <-end:
			pause = 0
		case <-changed:
		case <-ctx.Done():
			return failed(ctx.Err())
		}
	}
	return text("OK"), nil, nil
}

func waiting(note string) (*mcp.CallToolResult, any, error) {
	b, _ := json.Marshal(inputOut{Waiting: true, Note: note})
	return text(string(b)), nil, nil
}

// agentHas is whether thread's agent has the screen, and what is closed when that may change.
func (s *service) agentHas(sc *screen, thread string) (bool, chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sc.state.Control == inabav1.DesktopControl_DESKTOP_CONTROL_AGENT && sc.state.AgentThreadId == thread, sc.changed
}

// heldButton is the left button an agent pressed and has not let go, and where.
type heldButton struct {
	d       desk.Desktop
	display uint32
	thread  string
}

// letGo releases the left button an agent left down on sc once the screen is no longer that
// agent's (its turn ended, a person took it, another agent acts): a button left down would
// make all they do a drag.
func (s *service) letGo(sc *screen) {
	s.mu.Lock()
	h := sc.held
	if h != nil && sc.state.Control == inabav1.DesktopControl_DESKTOP_CONTROL_AGENT && sc.state.AgentThreadId == h.thread {
		h = nil
	}
	if h != nil {
		sc.held = nil
	}
	s.mu.Unlock()
	h.up()
}

// up lets go of the button; nothing for none.
func (h *heldButton) up() {
	if h == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = h.d.Input(ctx, buttonInput(h.display, inabav1.DesktopKey_ACTION_UP))
}

// leftOf is whether button is the left one, which it is when unspecified.
func leftOf(b inabav1.DesktopButton) bool {
	return b == inabav1.DesktopButton_DESKTOP_BUTTON_LEFT || b == inabav1.DesktopButton_DESKTOP_BUTTON_UNSPECIFIED
}

func buttonInput(display uint32, action inabav1.DesktopKey_Action) *inabav1.DesktopInput {
	return &inabav1.DesktopInput{DisplayId: display, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{Button: inabav1.DesktopButton_DESKTOP_BUTTON_LEFT, Action: action}}}
}

func budget(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, callBudget)
}

func (t *tools) click(ctx context.Context, name string, in clickIn, button inabav1.DesktopButton, count uint32) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	mods, err := heldOf(in.Text)
	if err != nil {
		return nil, nil, err
	}
	p, err := t.at(ctx, o, in.Coordinate)
	if err != nil {
		return nil, nil, err
	}
	return t.act(ctx, o, &inabav1.DesktopPointer{Action: name}, p, nil, 0, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: p[0], Y: p[1], Button: button, Count: count, Modifiers: mods}}})
}

func (t *tools) drag(ctx context.Context, _ *mcp.CallToolRequest, in dragIn) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	mods, err := heldOf(in.Text)
	if err != nil {
		return nil, nil, err
	}
	from, err := o.point(in.StartCoordinate)
	if err != nil {
		return nil, nil, err
	}
	to, err := o.point(in.Coordinate)
	if err != nil {
		return nil, nil, err
	}
	return t.act(ctx, o, &inabav1.DesktopPointer{Action: "left_click_drag", FromX: from[0], FromY: from[1]}, to, mods, 0, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Drag{Drag: &inabav1.DesktopDrag{
		FromX: from[0], FromY: from[1], ToX: to[0], ToY: to[1], Button: inabav1.DesktopButton_DESKTOP_BUTTON_LEFT}}})
}

func (t *tools) move(ctx context.Context, _ *mcp.CallToolRequest, in moveIn) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	p, err := o.point(in.Coordinate)
	if err != nil {
		return nil, nil, err
	}
	return t.act(ctx, o, &inabav1.DesktopPointer{Action: "mouse_move"}, p, nil, 0, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: p[0], Y: p[1]}}})
}

func (t *tools) button(ctx context.Context, name string, in displayIn, action inabav1.DesktopKey_Action) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	// The button goes where the pointer is; watchers are shown it there, where known.
	res, out, err := t.act(ctx, o, &inabav1.DesktopPointer{Action: name, Held: action == inabav1.DesktopKey_ACTION_DOWN}, nil, nil, 0, buttonInput(o.display.Id, action))
	// Down, it is remembered (also when the input failed, to be sure), to be let go once the
	// desktop is not this agent's; not when it waited and nothing was done.
	acted := err != nil || res.Content[0].(*mcp.TextContent).Text == "OK" // act answers text, or an error
	t.s.mu.Lock()
	if action == inabav1.DesktopKey_ACTION_DOWN && acted {
		o.sc.held = &heldButton{d: o.d, display: o.display.Id, thread: t.thread}
	} else if acted {
		o.sc.held = nil
	}
	t.s.mu.Unlock()
	t.s.letGo(o.sc) // in case the desktop stopped being this agent's meanwhile
	return res, out, err
}

func (t *tools) cursorPosition(ctx context.Context, _ *mcp.CallToolRequest, in displayIn) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	p, guessed, err := t.cursor(ctx, o)
	if err != nil {
		return nil, nil, err
	}
	t.show(ctx, o, p, &inabav1.DesktopPointer{Action: "cursor_position"})
	s := fmt.Sprintf("X=%d, Y=%d", int(math.Round(p[0]/o.sx)), int(math.Round(p[1]/o.sy)))
	if guessed {
		s += " (this desktop cannot tell where the cursor is: this is where an agent last put it)"
	}
	return text(s), nil, nil
}

func (t *tools) scroll(ctx context.Context, _ *mcp.CallToolRequest, in scrollIn) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	var dx, dy float64
	n := float64(in.Amount)
	switch in.Direction {
	case "up":
		dy = -n
	case "down":
		dy = n
	case "left":
		dx = -n
	case "right":
		dx = n
	default:
		return nil, nil, fmt.Errorf("No scroll_direction %q: up, down, left or right.", in.Direction)
	}
	if in.Amount <= 0 {
		return nil, nil, errors.New("scroll_amount is how many wheel clicks: 1 or more.")
	}
	mods, err := heldOf(in.Text)
	if err != nil {
		return nil, nil, err
	}
	p, err := t.at(ctx, o, in.Coordinate)
	if err != nil {
		return nil, nil, err
	}
	return t.act(ctx, o, &inabav1.DesktopPointer{Action: "scroll", Detail: fmt.Sprintf("%s %d", in.Direction, in.Amount)}, p, mods, 0, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Scroll{Scroll: &inabav1.DesktopScroll{X: p[0], Y: p[1], Dx: dx, Dy: dy}}})
}

func (t *tools) typeText(ctx context.Context, _ *mcp.CallToolRequest, in typeIn) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	if in.Text == "" {
		return nil, nil, errors.New("type needs text.")
	}
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	// Only how much, never what: it may be a password.
	return t.act(ctx, o, &inabav1.DesktopPointer{Action: "type", Detail: strconv.Itoa(utf8.RuneCountInString(in.Text))}, nil, nil, 0, &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Type{Type: &inabav1.DesktopType{Text: in.Text}}})
}

func (t *tools) key(ctx context.Context, _ *mcp.CallToolRequest, in keyIn) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	if in.Repeat == 0 {
		in.Repeat = 1
	}
	if in.Repeat < 1 || in.Repeat > 100 {
		return nil, nil, errors.New("repeat is 1 to 100.")
	}
	k, err := keyOf(in.Text)
	if err != nil {
		return nil, nil, err
	}
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	ins := make([]*inabav1.DesktopInput, in.Repeat)
	for i := range ins {
		ins[i] = &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Key{Key: k}}
	}
	return t.act(ctx, o, &inabav1.DesktopPointer{Action: "key", Detail: in.Text}, nil, nil, 0, ins...)
}

// seconds is a duration an agent gave, which fits in a call.
func seconds(s float64) (time.Duration, error) {
	if s <= 0 || s > longest {
		return 0, fmt.Errorf("duration is seconds, more than 0 and at most %d; call again for longer.", longest)
	}
	return time.Duration(s * float64(time.Second)), nil
}

// secs is seconds as watchers are told them.
func secs(s float64) string { return strconv.FormatFloat(s, 'f', -1, 64) }

func (t *tools) holdKey(ctx context.Context, _ *mcp.CallToolRequest, in holdIn) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	pause, err := seconds(in.Duration)
	if err != nil {
		return nil, nil, err
	}
	k, err := keyOf(in.Text)
	if err != nil {
		return nil, nil, err
	}
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	return t.act(ctx, o, &inabav1.DesktopPointer{Action: "hold_key", Detail: in.Text + " " + secs(in.Duration)}, nil, append(k.Modifiers, k.Key), pause)
}

func (t *tools) wait(ctx context.Context, _ *mcp.CallToolRequest, in waitIn) (*mcp.CallToolResult, any, error) {
	sc, _, err := t.screen(ctx)
	if err != nil {
		return nil, nil, err
	}
	pause, err := seconds(in.Duration)
	if err != nil {
		return nil, nil, err
	}
	t.show(ctx, on{sc: sc}, nil, &inabav1.DesktopPointer{Action: "wait", Detail: secs(in.Duration)})
	select {
	case <-time.After(pause):
		return text("OK"), nil, nil
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
}

func (t *tools) zoom(ctx context.Context, _ *mcp.CallToolRequest, in zoomIn) (*mcp.CallToolResult, any, error) {
	ctx, cancel := budget(ctx)
	defer cancel()
	if len(in.Region) != 4 || in.Region[0] >= in.Region[2] || in.Region[1] >= in.Region[3] {
		return nil, nil, errors.New("region is [x0, y0, x1, y1], its top-left corner before its bottom-right.")
	}
	o, err := t.on(ctx, in.DisplayID)
	if err != nil {
		return nil, nil, err
	}
	f, err := o.d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: o.display.Id}) // zero: at full size
	if err != nil {
		return nil, nil, fmt.Errorf("%s Call desktop_displays to check that the screen can be seen.", err)
	}
	full, err := rgbaOf(f)
	if err != nil {
		return nil, nil, err
	}
	img, err := zoomed(full, in.Region, float64(o.display.Width)/o.sx, float64(o.display.Height)/o.sy)
	if err != nil {
		return nil, nil, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: shotQuality}); err != nil {
		return nil, nil, err
	}
	r := in.Region
	t.show(ctx, o, nil, &inabav1.DesktopPointer{Action: "zoom", Region: &inabav1.DesktopRect{X: r[0] * o.sx, Y: r[1] * o.sy, Width: (r[2] - r[0]) * o.sx, Height: (r[3] - r[1]) * o.sy}})
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: buf.Bytes(), MIMEType: "image/jpeg"}}}, nil, nil
}

// rgbaOf is a frame as RGBA, whatever its format.
func rgbaOf(f *desk.Frame) (*image.RGBA, error) {
	if f.Format == inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA {
		if f.Width <= 0 || f.Height <= 0 || f.Stride < f.Width*4 || len(f.Data) < f.Stride*(f.Height-1)+f.Width*4 {
			return nil, errors.New("the desktop gave a picture that does not fit its size")
		}
		var out image.RGBA
		toRGBA(&out, f)
		return &out, nil
	}
	img, _, err := image.Decode(bytes.NewReader(f.Data))
	if err != nil {
		return nil, fmt.Errorf("could not read the desktop's picture: %w", err)
	}
	out := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(out, out.Rect, img, img.Bounds().Min, draw.Src)
	return out, nil
}

// zoomed is region of full, in the pixels of a screenshot shotW by shotH of it, scaled to
// shotDimension on its long side.
func zoomed(full *image.RGBA, region []float64, shotW, shotH float64) (*image.RGBA, error) {
	kx, ky := float64(full.Rect.Dx())/shotW, float64(full.Rect.Dy())/shotH
	r := image.Rect(int(math.Floor(region[0]*kx)), int(math.Floor(region[1]*ky)), int(math.Ceil(region[2]*kx)), int(math.Ceil(region[3]*ky))).Intersect(full.Rect)
	if r.Empty() {
		return nil, errors.New("region is outside the screen.")
	}
	w, h := r.Dx(), r.Dy()
	packed := make([]byte, 0, w*h*4)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		packed = append(packed, full.Pix[full.PixOffset(r.Min.X, y):full.PixOffset(r.Max.X, y)]...)
	}
	k := float64(shotDimension) / float64(max(w, h))
	dw, dh := max(1, int(math.Round(float64(w)*k))), max(1, int(math.Round(float64(h)*k)))
	return &image.RGBA{Pix: desk.Resize(packed, w, h, dw, dh), Stride: dw * 4, Rect: image.Rect(0, 0, dw, dh)}, nil
}
