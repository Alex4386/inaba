package desktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/pkg/provider"
)

const accessOff = "Agent desktop access is turned off on this host. Ask the user to turn on agent access in the Desktop module's settings; it applies when the agent session next starts, such as in a new thread."

// callBudget is how long a desktop tool works before answering: MCP clients give up on a
// call after about a minute, and a person may hold the desktop for longer.
var callBudget = 45 * time.Second

// shotDimension is the longest side of an agent's screenshot: what vision models read well.
const shotDimension = 1568

// agentServer is the agent tools' address, and what each thread last saw of each display.
type agentServer struct {
	listener net.Listener
	token    string
	// shots is the size of the last screenshot each thread took of each display, which its
	// positions are in. Guarded by the service's mu.
	shots map[string][2]int
}

func (s *service) startAgent() error {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	s.agent.token = hex.EncodeToString(b)
	s.agent.shots = map[string][2]int{}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("could not open the desktop tools' address: %w", err)
	}
	s.agent.listener = l
	handler := mcp.NewStreamableHTTPHandler(s.serverFor, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mux := http.NewServeMux()
	mux.HandleFunc("/{token}/{thread}/mcp", func(w http.ResponseWriter, r *http.Request) {
		// The token keeps other local users out.
		if subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(s.agent.token)) != 1 {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	})
	go func() { _ = http.Serve(l, mux) }()
	return nil
}

func (s *service) stopAgent() {
	if s.agent.listener != nil {
		_ = s.agent.listener.Close()
	}
}

func (s *service) agentAccess() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.AgentAccess
}

// mcpFor gives the thread's agent the desktop tools, when the host lets agents use its desktop.
func (s *service) mcpFor(thread *inabav1.Thread) []provider.MCPServer {
	if !s.agentAccess() || s.agent.listener == nil {
		return nil
	}
	return []provider.MCPServer{{Name: "desktop", URL: "http://" + s.agent.listener.Addr().String() + "/" + s.agent.token + "/" + thread.Id + "/mcp"}}
}

// serverFor is the MCP server for one call, acting for the thread in its path.
func (s *service) serverFor(r *http.Request) *mcp.Server {
	t := &tools{s: s, thread: r.PathValue("thread")}
	server := mcp.NewServer(&mcp.Implementation{Name: "desktop", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_displays", Description: "List this machine's displays and whether its screen can be seen and used. Call first."}, t.displays)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_screenshot", Description: "Get a picture of a display of this machine's own desktop. Positions for `desktop_input` are in this picture's pixels."}, t.screenshot)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_input", Description: "Act on this machine's desktop: `move`, `click`, `drag`, `scroll` at positions in the pixels of your last `desktop_screenshot` of that display; `key` presses a key by name with modifiers; `type` types text. The user is watching and can take the desktop from you; take a screenshot after acting to see what happened."}, t.input)
	return server
}

// tools are the tools for one call, acting for thread.
type tools struct {
	s      *service
	thread string
}

// provider is the desktop, once agents may use it.
func (t *tools) provider() (desk.Desktop, error) {
	if !t.s.agentAccess() {
		return nil, errors.New(accessOff)
	}
	return desk.Current()
}

type displaysIn struct{}
type displayOut struct {
	ID      uint32 `json:"id"`
	Name    string `json:"name"`
	Width   uint32 `json:"width"`
	Height  uint32 `json:"height"`
	Primary bool   `json:"primary,omitempty"`
}
type displaysOut struct {
	Displays []displayOut `json:"displays"`
	CanSee   bool         `json:"canSee" jsonschema:"whether screenshots work"`
	CanAct   bool         `json:"canAct" jsonschema:"whether input works"`
	Hint     string       `json:"hint,omitempty" jsonschema:"what the user must do when one is false"`
}

func (t *tools) displays(ctx context.Context, _ *mcp.CallToolRequest, _ displaysIn) (*mcp.CallToolResult, displaysOut, error) {
	if _, err := t.provider(); err != nil {
		return nil, displaysOut{}, err
	}
	st := t.s.describe(ctx)
	if !st.Available {
		return nil, displaysOut{}, errors.New(st.Detail)
	}
	out := displaysOut{Displays: []displayOut{}, Hint: st.Permissions.GetHint(),
		CanSee: st.Permissions.GetCapture() == inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED,
		CanAct: st.Permissions.GetInput() == inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED}
	for _, d := range st.Displays {
		out.Displays = append(out.Displays, displayOut{ID: d.Id, Name: d.Name, Width: d.Width, Height: d.Height, Primary: d.Primary})
	}
	return nil, out, nil
}

// display is the display asked for, or the primary one, as the provider lists them now.
func (t *tools) display(ctx context.Context, d desk.Desktop, id uint32) (*inabav1.DesktopDisplay, error) {
	displays, err := d.Displays(ctx)
	if err != nil {
		return nil, err
	}
	for _, x := range displays {
		if x.Id == id || id == 0 && x.Primary {
			return x, nil
		}
	}
	if id == 0 && len(displays) > 0 {
		return displays[0], nil
	}
	return nil, fmt.Errorf("No display %d. Call desktop_displays for current ids.", id)
}

type shotIn struct {
	DisplayID uint32 `json:"displayId,omitempty" jsonschema:"Display id from desktop_displays. Default: the primary display."`
}
type shotOut struct {
	DisplayID uint32 `json:"displayId"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

func shotKey(thread string, display uint32) string { return fmt.Sprintf("%s\x00%d", thread, display) }

func (t *tools) screenshot(ctx context.Context, _ *mcp.CallToolRequest, in shotIn) (*mcp.CallToolResult, shotOut, error) {
	d, err := t.provider()
	if err != nil {
		return nil, shotOut{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, callBudget)
	defer cancel()
	display, err := t.display(ctx, d, in.DisplayID)
	if err != nil {
		return nil, shotOut{}, err
	}
	f, err := d.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: display.Id, MaxDimension: shotDimension})
	if err != nil {
		return nil, shotOut{}, fmt.Errorf("%s Call desktop_displays to check that the screen can be seen.", err)
	}
	data, mime := f.Data, "image/png"
	switch f.Format {
	case inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_JPEG:
		mime = "image/jpeg"
	case inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA:
		if f.Width <= 0 || f.Height <= 0 || f.Stride < f.Width*4 || len(f.Data) < f.Stride*(f.Height-1)+f.Width*4 {
			return nil, shotOut{}, errors.New("the desktop gave a picture that does not fit its size")
		}
		var rgba image.RGBA
		toRGBA(&rgba, f)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, &rgba, &jpeg.Options{Quality: 80}); err != nil {
			return nil, shotOut{}, err
		}
		data, mime = buf.Bytes(), "image/jpeg"
	}
	out := shotOut{DisplayID: display.Id, Width: f.Width, Height: f.Height}
	t.s.mu.Lock()
	t.s.agent.shots[shotKey(t.thread, display.Id)] = [2]int{f.Width, f.Height}
	t.s.mu.Unlock()
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: fmt.Sprintf(`{"displayId":%d,"width":%d,"height":%d}`, out.DisplayID, out.Width, out.Height)},
		&mcp.ImageContent{Data: data, MIMEType: mime},
	}}, out, nil
}

type inputIn struct {
	DisplayID uint32   `json:"displayId,omitempty" jsonschema:"Default: the primary display."`
	Action    string   `json:"action" jsonschema:"move, click, drag, scroll, key or type"`
	X         float64  `json:"x,omitempty" jsonschema:"for move, click, scroll; where a drag starts"`
	Y         float64  `json:"y,omitempty"`
	ToX       float64  `json:"toX,omitempty" jsonschema:"where a drag ends"`
	ToY       float64  `json:"toY,omitempty"`
	Button    string   `json:"button,omitempty" jsonschema:"left (default), right or middle"`
	Count     uint32   `json:"count,omitempty" jsonschema:"2 for a double click"`
	Key       string   `json:"key,omitempty" jsonschema:"for key: a character, or Enter, Tab, Escape, Backspace, Delete, Space, ArrowUp, ArrowDown, ArrowLeft, ArrowRight, Home, End, PageUp, PageDown, F1 to F12"`
	Modifiers []string `json:"modifiers,omitempty" jsonschema:"Shift, Control, Alt, Meta (Command on a Mac)"`
	Text      string   `json:"text,omitempty" jsonschema:"for type"`
	DX        float64  `json:"dx,omitempty" jsonschema:"for scroll: lines right"`
	DY        float64  `json:"dy,omitempty" jsonschema:"for scroll: lines down"`
}
type inputOut struct {
	// Waiting is set when a person has the desktop and the call gave up waiting.
	Waiting bool   `json:"waiting,omitempty"`
	Note    string `json:"note,omitempty"`
}

var buttons = map[string]inabav1.DesktopButton{"": inabav1.DesktopButton_DESKTOP_BUTTON_LEFT, "left": inabav1.DesktopButton_DESKTOP_BUTTON_LEFT, "right": inabav1.DesktopButton_DESKTOP_BUTTON_RIGHT, "middle": inabav1.DesktopButton_DESKTOP_BUTTON_MIDDLE}

// event is the input an agent asked for, its positions scaled from its screenshot's pixels
// (sx, sy to one) to the display's.
func event(in inputIn, sx, sy float64) (*inabav1.DesktopInput, error) {
	button, ok := buttons[in.Button]
	if !ok {
		return nil, fmt.Errorf("No button %q: left, right or middle.", in.Button)
	}
	x, y := in.X*sx, in.Y*sy
	out := &inabav1.DesktopInput{}
	switch in.Action {
	case "move":
		out.Event = &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: x, Y: y}}
	case "click":
		out.Event = &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: x, Y: y, Button: button, Count: max(in.Count, 1), Modifiers: in.Modifiers}}
	case "drag":
		out.Event = &inabav1.DesktopInput_Drag{Drag: &inabav1.DesktopDrag{FromX: x, FromY: y, ToX: in.ToX * sx, ToY: in.ToY * sy, Button: button}}
	case "scroll":
		out.Event = &inabav1.DesktopInput_Scroll{Scroll: &inabav1.DesktopScroll{X: x, Y: y, Dx: in.DX, Dy: in.DY}}
	case "key":
		if in.Key == "" {
			return nil, errors.New("key needs a key.")
		}
		out.Event = &inabav1.DesktopInput_Key{Key: &inabav1.DesktopKey{Key: in.Key, Modifiers: in.Modifiers}}
	case "type":
		if in.Text == "" {
			return nil, errors.New("type needs text.")
		}
		out.Event = &inabav1.DesktopInput_Type{Type: &inabav1.DesktopType{Text: in.Text}}
	default:
		return nil, fmt.Errorf("No action %q: move, click, drag, scroll, key or type.", in.Action)
	}
	return out, nil
}

func (t *tools) input(ctx context.Context, _ *mcp.CallToolRequest, in inputIn) (*mcp.CallToolResult, inputOut, error) {
	d, err := t.provider()
	if err != nil {
		return nil, inputOut{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, callBudget)
	defer cancel()
	display, err := t.display(ctx, d, in.DisplayID)
	if err != nil {
		return nil, inputOut{}, err
	}
	// Positions are in the pixels of the thread's last screenshot, when it has taken one.
	sx, sy := 1.0, 1.0
	t.s.mu.Lock()
	if shot, ok := t.s.agent.shots[shotKey(t.thread, display.Id)]; ok && shot[0] > 0 && shot[1] > 0 {
		sx, sy = float64(display.Width)/float64(shot[0]), float64(display.Height)/float64(shot[1])
	}
	t.s.mu.Unlock()
	ev, err := event(in, sx, sy)
	if err != nil {
		return nil, inputOut{}, err
	}
	ev.DisplayId = display.Id
	// A person who took the desktop keeps it; the call answers before its client gives up.
	if err := t.s.agentActs(ctx, t.thread); err != nil {
		return nil, inputOut{Waiting: true, Note: "The user has taken the desktop and has not given it back yet. Nothing was done. Call desktop_input again to keep waiting, or tell the user you are waiting."}, nil
	}
	if err := d.Input(ctx, ev); err != nil {
		return nil, inputOut{}, fmt.Errorf("%s Call desktop_displays to check that the desktop can be used.", err)
	}
	if in.Action != "key" && in.Action != "type" {
		px, py := in.X*sx, in.Y*sy
		if in.Action == "drag" {
			px, py = in.ToX*sx, in.ToY*sy
		}
		t.s.mu.Lock()
		t.s.update(func(st *inabav1.DesktopState) {
			st.AgentPointer = &inabav1.DesktopPointer{DisplayId: display.Id, X: px, Y: py, Action: in.Action, Seq: st.AgentPointer.GetSeq() + 1}
		})
		t.s.mu.Unlock()
	}
	return nil, inputOut{}, nil
}
