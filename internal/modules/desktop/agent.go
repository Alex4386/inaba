package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/threadmcp"
	"github.com/Alex4386/inaba/pkg/provider"
)

const accessOff = "Agent desktop access is turned off on this host. Ask the user to turn on agent access in the Desktop module's settings; it applies when the agent session next starts, such as in a new thread."

// callBudget is how long a desktop tool works before answering: MCP clients give up on a
// call after about a minute, and a person may hold the desktop for longer.
var callBudget = 45 * time.Second

// shotDimension is the longest side of an agent's screenshot: what vision models read well.
const shotDimension = 1568

// agentServer is the agent tools, and what each thread last saw of each display.
type agentServer struct {
	tools *threadmcp.Server
	// shots is the size of the last screenshot each thread took of each display, which its
	// positions are in. Guarded by the service's mu.
	shots map[string][2]int
}

func (s *service) startAgent() error {
	s.agent.shots = map[string][2]int{}
	tools, err := threadmcp.Serve(s.serverFor)
	if err != nil {
		return fmt.Errorf("could not open the desktop tools' address: %w", err)
	}
	s.agent.tools = tools
	return nil
}

func (s *service) stopAgent() {
	if s.agent.tools != nil {
		_ = s.agent.tools.Close()
	}
}

func (s *service) agentAccess() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.AgentAccess
}

// mcpFor gives the thread's agent the desktop tools, when the host lets agents use its desktop.
func (s *service) mcpFor(thread *inabav1.Thread, _ *inabav1.Project) []provider.MCPServer {
	if !s.agentAccess() || s.agent.tools == nil {
		return nil
	}
	return []provider.MCPServer{{Name: "desktop", URL: s.agent.tools.URL(thread.Id)}}
}

// serverFor is the MCP server for one call, acting for the thread in its path.
func (s *service) serverFor(r *http.Request) *mcp.Server {
	t := &tools{s: s, thread: r.PathValue("thread")}
	server := mcp.NewServer(&mcp.Implementation{Name: "desktop", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_displays", Description: "List this machine's displays and whether its screen can be seen and used. Call first."}, t.displays)
	mcp.AddTool(server, &mcp.Tool{Name: "desktop_screenshot", Description: "Get a picture of a display of this machine's own desktop. Coordinates for the other desktop tools are in this picture's pixels. The user is watching and can take the desktop from you; take a screenshot after acting to see what happened."}, t.screenshot)
	t.addComputer(server)
	return server
}

// tools are the tools for one call, acting for thread.
type tools struct {
	s      *service
	thread string
}

// screen is the thread's desktop, once agents may use it.
func (t *tools) screen(ctx context.Context) (*screen, desk.Desktop, error) {
	if !t.s.agentAccess() {
		return nil, nil, errors.New(accessOff)
	}
	// Seeing the desktop is using it: the thread's people are asked first, as for acting on it.
	if err := t.s.agentMayUse(ctx, t.thread); err != nil {
		return nil, nil, err
	}
	sc, err := t.s.screenFor(ctx, t.thread)
	if err != nil {
		return nil, nil, err
	}
	d, err := sc.desktop()
	return sc, d, err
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
	sc, _, err := t.screen(ctx)
	if err != nil {
		return nil, displaysOut{}, err
	}
	st := t.s.describe(ctx, sc)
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
	sc, d, err := t.screen(ctx)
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
		if err := jpeg.Encode(&buf, &rgba, &jpeg.Options{Quality: shotQuality}); err != nil {
			return nil, shotOut{}, err
		}
		data, mime = buf.Bytes(), "image/jpeg"
	}
	out := shotOut{DisplayID: display.Id, Width: f.Width, Height: f.Height}
	t.s.mu.Lock()
	t.s.agent.shots[shotKey(t.thread, display.Id)] = [2]int{f.Width, f.Height}
	t.s.mu.Unlock()
	t.show(ctx, on{sc: sc, d: d, display: display, sx: 1, sy: 1}, nil, &inabav1.DesktopPointer{Action: "screenshot"})
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: fmt.Sprintf(`{"displayId":%d,"width":%d,"height":%d}`, out.DisplayID, out.Width, out.Height)},
		&mcp.ImageContent{Data: data, MIMEType: mime},
	}}, out, nil
}
