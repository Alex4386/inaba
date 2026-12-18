package devices

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The agent acts on a device only through these tools: each runs one agent-device command with the device's bound
// launcher, here in the host, so it goes through the relay that waits while a person has the device and shows the
// agent's touches in the panel. An agent given the command itself ran it with other sessions and around the panel.

// actBudget is how long a command may take: the relay's wait for a person to give the device back, and the command.
var actBudget = callBudget + 30*time.Second

// actOutput is at most this much of what a command printed, from its end.
const actOutput = 64 << 10

type actOut struct {
	Output string `json:"output" jsonschema:"what agent-device printed"`
}

// target is the device a tool acts on: the one named, else the last opened in the thread; it must be open there.
func (t *deviceTools) target(id string) (string, error) {
	open := t.opened()
	if id == "" && len(open) > 0 {
		id = open[len(open)-1]
	}
	for _, o := range open {
		if o == id {
			return id, nil
		}
	}
	if id == "" {
		return "", errors.New("No device is open in this thread. Call device_open first.")
	}
	return "", fmt.Errorf("Device %s is not open in this thread. Call device_open first.", id)
}

// act runs agent-device with args on the device, as the thread's agent.
func (t *deviceTools) act(ctx context.Context, deviceID string, args ...string) (*mcp.CallToolResult, actOut, error) {
	if err := t.allowed(); err != nil {
		return nil, actOut{}, err
	}
	id, err := t.target(deviceID)
	if err != nil {
		return nil, actOut{}, err
	}
	launcher := t.s.launcher(agentSession(t.thread, id))
	if _, err := os.Stat(launcher); err != nil {
		return nil, actOut{}, fmt.Errorf("Device %s is not ready for the agent. Call device_open with deviceId %q.", id, id)
	}
	ctx, cancel := context.WithTimeout(ctx, actBudget)
	defer cancel()
	out, err := exec.CommandContext(ctx, launcher, args...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if len(text) > actOutput {
		text = "…" + text[len(text)-actOutput:]
	}
	if err != nil {
		if text == "" {
			text = err.Error()
		}
		return nil, actOut{}, errors.New(text)
	}
	return nil, actOut{Output: text}, nil
}

// arg is a value given to agent-device as a word of its command, which it would read as a flag if it began with -.
// shortcut: text that begins with - is refused; pass it on stdin (--text-stdin) if agents need it.
func arg(name, v string) error {
	if v == "" {
		return fmt.Errorf("%s is empty.", name)
	}
	if strings.HasPrefix(v, "-") {
		return fmt.Errorf("%s cannot begin with -.", name)
	}
	return nil
}

// point is "x y" in points, given to agent-device as two words.
var point = regexp.MustCompile(`^\s*(-?\d+(?:\.\d+)?)[\s,]+(-?\d+(?:\.\d+)?)\s*$`)

// targetArgs is an element as agent-device takes it: a snapshot ref, a selector, or a point.
func targetArgs(v string) ([]string, error) {
	if m := point.FindStringSubmatch(v); m != nil {
		return []string{m[1], m[2]}, nil
	}
	if err := arg("target", v); err != nil {
		return nil, err
	}
	return []string{v}, nil
}

const targetDoc = "A ref from device_snapshot such as @e3, a selector such as label=\"Sign In\", or a point \"x y\" in points."

type launchIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"Device. Default: the last one opened here."`
	App      string `json:"app" jsonschema:"Bundle id (iOS) or package name (Android); device_apps lists them."`
	URL      string `json:"url,omitempty" jsonschema:"A deep link to open in it."`
	Relaunch bool   `json:"relaunch,omitempty" jsonschema:"Restart the app if it is running."`
}

func (t *deviceTools) launch(ctx context.Context, _ *mcp.CallToolRequest, in launchIn) (*mcp.CallToolResult, actOut, error) {
	if err := arg("app", in.App); err != nil {
		return nil, actOut{}, err
	}
	args := []string{"open", in.App}
	if in.URL != "" {
		if err := arg("url", in.URL); err != nil {
			return nil, actOut{}, err
		}
		args = append(args, in.URL)
	}
	if in.Relaunch {
		args = append(args, "--relaunch")
	}
	return t.act(ctx, in.DeviceID, args...)
}

func (t *deviceTools) apps(ctx context.Context, _ *mcp.CallToolRequest, in targetIn) (*mcp.CallToolResult, actOut, error) {
	return t.act(ctx, in.DeviceID, "apps")
}

func (t *deviceTools) snapshot(ctx context.Context, _ *mcp.CallToolRequest, in targetIn) (*mcp.CallToolResult, actOut, error) {
	return t.act(ctx, in.DeviceID, "snapshot", "-i")
}

type pressIn struct {
	DeviceID   string `json:"deviceId,omitempty" jsonschema:"Device. Default: the last one opened here."`
	Target     string `json:"target" jsonschema:"What to press. A ref from device_snapshot such as @e3, a selector such as label=\"Sign In\", or a point \"x y\" in points."`
	DurationMs int    `json:"durationMs,omitempty" jsonschema:"Hold this long, for a long press."`
}

func (t *deviceTools) press(ctx context.Context, _ *mcp.CallToolRequest, in pressIn) (*mcp.CallToolResult, actOut, error) {
	target, err := targetArgs(in.Target)
	if err != nil {
		return nil, actOut{}, err
	}
	if in.DurationMs > 0 {
		return t.act(ctx, in.DeviceID, append(append([]string{"longpress"}, target...), strconv.Itoa(in.DurationMs), "--settle")...)
	}
	return t.act(ctx, in.DeviceID, append(append([]string{"press"}, target...), "--settle")...)
}

type fillIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"Device. Default: the last one opened here."`
	Target   string `json:"target" jsonschema:"The field. A ref from device_snapshot such as @e3, a selector such as label=\"Sign In\", or a point \"x y\" in points."`
	Text     string `json:"text" jsonschema:"What the field is to hold, in place of what it has."`
}

func (t *deviceTools) fill(ctx context.Context, _ *mcp.CallToolRequest, in fillIn) (*mcp.CallToolResult, actOut, error) {
	target, err := targetArgs(in.Target)
	if err != nil {
		return nil, actOut{}, err
	}
	if err := arg("text", in.Text); err != nil {
		return nil, actOut{}, err
	}
	return t.act(ctx, in.DeviceID, append(append([]string{"fill"}, target...), in.Text, "--settle")...)
}

type typeIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"Device. Default: the last one opened here."`
	Text     string `json:"text" jsonschema:"Text to type where the focus is, after what is there; a newline presses Return."`
}

func (t *deviceTools) typeText(ctx context.Context, _ *mcp.CallToolRequest, in typeIn) (*mcp.CallToolResult, actOut, error) {
	if err := arg("text", in.Text); err != nil {
		return nil, actOut{}, err
	}
	return t.act(ctx, in.DeviceID, "type", in.Text)
}

type scrollIn struct {
	DeviceID  string `json:"deviceId,omitempty" jsonschema:"Device. Default: the last one opened here."`
	Direction string `json:"direction" jsonschema:"up, down, left, right, top or bottom."`
	Until     string `json:"until,omitempty" jsonschema:"Keep scrolling until this selector is on screen."`
}

func (t *deviceTools) scroll(ctx context.Context, _ *mcp.CallToolRequest, in scrollIn) (*mcp.CallToolResult, actOut, error) {
	switch in.Direction {
	case "up", "down", "left", "right", "top", "bottom":
	default:
		return nil, actOut{}, errors.New("direction is up, down, left, right, top or bottom.")
	}
	args := []string{"scroll", in.Direction}
	if in.Until != "" {
		if err := arg("until", in.Until); err != nil {
			return nil, actOut{}, err
		}
		args = append(args, "--until", in.Until)
	}
	return t.act(ctx, in.DeviceID, append(args, "--settle")...)
}

type swipeIn struct {
	DeviceID string  `json:"deviceId,omitempty" jsonschema:"Device. Default: the last one opened here."`
	FromX    float64 `json:"fromX" jsonschema:"Where the finger goes down, in points."`
	FromY    float64 `json:"fromY"`
	ToX      float64 `json:"toX" jsonschema:"Where it lifts, in points."`
	ToY      float64 `json:"toY"`
}

func (t *deviceTools) swipe(ctx context.Context, _ *mcp.CallToolRequest, in swipeIn) (*mcp.CallToolResult, actOut, error) {
	n := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return t.act(ctx, in.DeviceID, "swipe", n(in.FromX), n(in.FromY), n(in.ToX), n(in.ToY))
}

type buttonIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"Device. Default: the last one opened here."`
	Button   string `json:"button" jsonschema:"home, back or app-switcher."`
}

func (t *deviceTools) button(ctx context.Context, _ *mcp.CallToolRequest, in buttonIn) (*mcp.CallToolResult, actOut, error) {
	switch in.Button {
	case "home", "app-switcher":
		return t.act(ctx, in.DeviceID, in.Button)
	case "back":
		return t.act(ctx, in.DeviceID, "back", "--settle")
	}
	return nil, actOut{}, errors.New("button is home, back or app-switcher.")
}

type alertIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"Device. Default: the last one opened here."`
	Action   string `json:"action" jsonschema:"get (read it), accept or dismiss."`
}

func (t *deviceTools) alert(ctx context.Context, _ *mcp.CallToolRequest, in alertIn) (*mcp.CallToolResult, actOut, error) {
	switch in.Action {
	case "get", "accept", "dismiss":
		return t.act(ctx, in.DeviceID, "alert", in.Action)
	}
	return nil, actOut{}, errors.New("action is get, accept or dismiss.")
}

// addActTools gives the server the tools that act on a device.
func addActTools(server *mcp.Server, t *deviceTools) {
	mcp.AddTool(server, &mcp.Tool{Name: "device_launch_app", Description: "Launch an app on an open device, or bring it to the front; with url, open that deep link in it."}, t.launch)
	mcp.AddTool(server, &mcp.Tool{Name: "device_apps", Description: "List the apps installed on an open device."}, t.apps)
	mcp.AddTool(server, &mcp.Tool{Name: "device_snapshot", Description: "Read the screen's accessibility tree, with a ref such as @e3 for each element to act on. Launch an app first."}, t.snapshot)
	mcp.AddTool(server, &mcp.Tool{Name: "device_press", Description: "Tap an element, or hold it with durationMs. " + targetDoc + " Answers with what changed on screen."}, t.press)
	mcp.AddTool(server, &mcp.Tool{Name: "device_fill", Description: "Replace a text field's value. " + targetDoc}, t.fill)
	mcp.AddTool(server, &mcp.Tool{Name: "device_type", Description: "Type text where the keyboard focus is, after what is there."}, t.typeText)
	mcp.AddTool(server, &mcp.Tool{Name: "device_scroll", Description: "Scroll the screen, or until an element is on it."}, t.scroll)
	mcp.AddTool(server, &mcp.Tool{Name: "device_swipe", Description: "Swipe from one point to another, in points."}, t.swipe)
	mcp.AddTool(server, &mcp.Tool{Name: "device_button", Description: "Press the device's home, back (Android, or an app's back on iOS) or app switcher."}, t.button)
	mcp.AddTool(server, &mcp.Tool{Name: "device_alert", Description: "Read, accept or dismiss the system alert on screen."}, t.alert)
}
