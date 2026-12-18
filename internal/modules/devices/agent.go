package devices

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/threadmcp"
	"github.com/Alex4386/inaba/pkg/provider"
)

const accessOff = "Agent device access is turned off on this host. Ask the user to turn on agent access in the Devices module's settings; it applies when the agent session next starts, such as in a new thread."

// startAgent opens the agent tools' address, after removing the launchers of an earlier run:
// sessions are not kept across runs.
func (s *service) startAgent() error {
	_ = os.RemoveAll(s.targetsDir())
	tools, err := threadmcp.Serve(s.serverFor)
	if err != nil {
		return fmt.Errorf("could not open the device tools' address: %w", err)
	}
	s.agentTools = tools
	if err := s.startRelay(); err != nil {
		_ = tools.Close()
		return fmt.Errorf("could not open the device tools' relay: %w", err)
	}
	return nil
}

func (s *service) stopAgent() {
	if s.agentTools != nil {
		_ = s.agentTools.Close()
	}
	if s.relayListener != nil {
		_ = s.relayListener.Close()
	}
	s.stopDaemon()
}

func (s *service) agentAccess() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.AgentAccess
}

// mcpFor gives the thread's agent the device tools, when the host lets agents use its devices.
func (s *service) mcpFor(thread *inabav1.Thread, _ *inabav1.Project) []provider.MCPServer {
	if !s.agentAccess() || s.agentTools == nil {
		return nil
	}
	return []provider.MCPServer{{Name: "devices", URL: s.agentTools.URL(thread.Id)}}
}

// serverFor is the MCP server for one call, acting for the thread in its path.
func (s *service) serverFor(r *http.Request) *mcp.Server {
	t := &deviceTools{s: s, thread: r.PathValue("thread")}
	server := mcp.NewServer(&mcp.Implementation{Name: "devices", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "device_list", Description: "List the iOS Simulators and Android Emulators on this host, and what is open in this thread's Device panel. Call before `device_open` when you do not know a device id."}, t.list)
	mcp.AddTool(server, &mcp.Tool{Name: "device_open", Description: "Open a simulator or emulator for this thread. Pass `deviceId` from `device_list`. Boots it if needed and shows it in the user's Device panel. Then act on it with the other device_ tools. The user is watching and can take the device from you; the tools then wait until it is given back."}, t.open)
	mcp.AddTool(server, &mcp.Tool{Name: "device_screenshot", Description: "Get a PNG of an open device's screen, to look. To find what to act on, use device_snapshot."}, t.screenshot)
	addActTools(server, t)
	mcp.AddTool(server, &mcp.Tool{Name: "device_close", Description: "Remove a device from this thread's Device panel. `shutdown=true` also turns it off."}, t.close)
	return server
}

// deviceTools are the tools for one call, acting for thread.
type deviceTools struct {
	s      *service
	thread string
}

// allowed refuses every call once agent access is off, though the session still has the tools.
func (t *deviceTools) allowed() error {
	if !t.s.agentAccess() {
		return errors.New(accessOff)
	}
	return nil
}

// opened is the devices open in the thread, the last opened last.
func (t *deviceTools) opened() []string {
	st, _ := t.s.snapshot()
	var ids []string
	for _, e := range st.Sessions {
		if e.ThreadId == t.thread && !slices.Contains(ids, e.DeviceId) {
			ids = append(ids, e.DeviceId)
		}
	}
	return ids
}

type device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Platform string `json:"platform" jsonschema:"ios or android"`
	Booted   bool   `json:"booted"`
	Physical bool   `json:"physical,omitempty" jsonschema:"a real phone"`
}

func describe(d *inabav1.Device) device {
	return device{ID: d.Id, Name: d.Name, Version: d.Version, Platform: d.Platform, Booted: d.Booted, Physical: d.Physical}
}

type listIn struct{}
type listOut struct {
	Detail  string   `json:"detail,omitempty" jsonschema:"what the device hub could not list"`
	Devices []device `json:"devices"`
	Open    []string `json:"open" jsonschema:"ids of the devices open in this thread"`
}

func (t *deviceTools) list(ctx context.Context, _ *mcp.CallToolRequest, _ listIn) (*mcp.CallToolResult, listOut, error) {
	if err := t.allowed(); err != nil {
		return nil, listOut{}, err
	}
	st, err := t.s.list(ctx, false)
	if err != nil {
		return nil, listOut{}, err
	}
	out := listOut{Detail: st.Detail, Devices: []device{}, Open: []string{}}
	for _, d := range st.Devices {
		out.Devices = append(out.Devices, describe(d))
	}
	out.Open = append(out.Open, t.opened()...)
	return nil, out, nil
}

type openIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"Device id from device_list. Default: the booted or last used device."`
	Platform string `json:"platform,omitempty" jsonschema:"ios or android. Needed with no deviceId when both platforms exist."`
}
type openOut struct {
	// Starting is set when the device is not ready yet; the rest is then empty.
	Starting   bool   `json:"starting,omitempty"`
	Device     device `json:"device"`
	QuickStart string `json:"quickStart"`
}

// pick is the device to open: the one named, else the booted or first one of the platform.
func (t *deviceTools) pick(ctx context.Context, in openIn) (string, error) {
	if in.DeviceID != "" {
		return in.DeviceID, nil
	}
	st, err := t.s.list(ctx, false)
	if err != nil {
		return "", err
	}
	var candidates []*inabav1.Device
	platforms := map[string]bool{}
	for _, d := range st.Devices {
		if in.Platform == "" || d.Platform == in.Platform {
			candidates = append(candidates, d)
			platforms[d.Platform] = true
		}
	}
	switch {
	case len(candidates) == 0 && in.Platform == "":
		return "", errors.New("No simulators or emulators were found. Call device_list to see why.")
	case len(candidates) == 0:
		return "", fmt.Errorf("No %s devices were found. Call device_list to see why.", in.Platform)
	case len(platforms) > 1:
		return "", errors.New("Both iOS and Android devices are available; pass platform or deviceId.")
	}
	for _, d := range candidates {
		if d.Booted {
			return d.Id, nil
		}
	}
	return candidates[0].Id, nil
}

// openBudget is how long device_open works before answering: MCP clients give up on a
// call after about a minute, and a cold boot can take longer.
var openBudget = 45 * time.Second

// openCall is a device_open at work, which a later call for the same device waits on.
type openCall struct {
	done chan struct{}
	out  openOut
	err  error
}

func (t *deviceTools) open(ctx context.Context, _ *mcp.CallToolRequest, in openIn) (*mcp.CallToolResult, openOut, error) {
	if err := t.allowed(); err != nil {
		return nil, openOut{}, err
	}
	id, err := t.pick(ctx, in)
	if err != nil {
		return nil, openOut{}, err
	}
	return t.joinOrStart(ctx, id)
}

// joinOrStart waits up to openBudget on the thread's open of the device, starting it if none is at work.
func (t *deviceTools) joinOrStart(ctx context.Context, id string) (*mcp.CallToolResult, openOut, error) {
	key := t.thread + "\x00" + id
	t.s.mu.Lock()
	call := t.s.opening[key]
	if call == nil {
		call = &openCall{done: make(chan struct{})}
		if t.s.opening == nil {
			t.s.opening = map[string]*openCall{}
		}
		t.s.opening[key] = call
		// It runs on the module's life, not the call's, so a boot outlasting the call goes on.
		go func() {
			call.out, call.err = t.openNow(t.s.life, id)
			t.s.mu.Lock()
			delete(t.s.opening, key)
			t.s.mu.Unlock()
			close(call.done)
		}()
	}
	t.s.mu.Unlock()
	select {
	case <-call.done:
		return nil, call.out, call.err
	case <-time.After(openBudget):
		return nil, openOut{Starting: true, QuickStart: fmt.Sprintf("%s is still starting. Call device_open again with deviceId %q to wait for it; nothing else is needed.", id, id)}, nil
	case <-ctx.Done():
		return nil, openOut{}, ctx.Err()
	}
}

// openNow opens the device for the thread and binds its agent-device command.
func (t *deviceTools) openNow(ctx context.Context, id string) (openOut, error) {
	// agent-device first: a device opened without it is of no use to the agent.
	entry, daemon, err := t.s.daemon(ctx)
	if err != nil {
		return openOut{}, err
	}
	d, err := t.s.open(ctx, t.thread, "", id)
	if err != nil {
		if strings.Contains(err.Error(), "no device "+id) {
			return openOut{}, fmt.Errorf("No device %s on this host. Call device_list for current ids.", id)
		}
		return openOut{}, err
	}
	config, err := t.s.writeConfig(daemon)
	if err != nil {
		return openOut{}, fmt.Errorf("could not write agent-device's settings: %w", err)
	}
	session := agentSession(t.thread, d.Id)
	target := []string{"--platform", "android", "--serial", d.Id}
	if d.Platform == "ios" {
		target = []string{"--platform", "ios", "--udid", d.Id}
	}
	target = append(target, "--config", config, "--session", session)
	// Bound under the lock, so a close that ends the session meanwhile also removes its launcher.
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	var mine *inabav1.DeviceSession
	for _, e := range t.s.state.Sessions {
		if e.DeviceId == d.Id && e.ThreadId == t.thread && e.User == "" {
			mine = e
		}
	}
	if mine == nil {
		return openOut{}, errors.New("The device was closed while device_open was preparing it. Call device_open again only if you still need it.")
	}
	if _, err := t.s.bindLauncher(entry, session, target); err != nil {
		return openOut{}, fmt.Errorf("could not write the agent-device command: %w", err)
	}
	if !mine.Agent {
		t.s.update(func(*inabav1.DeviceState) { mine.Agent = true })
	}
	return openOut{Device: describe(d), QuickStart: quickStart(d)}, nil
}

// quickStart tells the agent how to drive the device: with the device tools only.
func quickStart(d *inabav1.Device) string {
	note := "The Android snapshot helper installs itself on first use."
	if d.Platform == "ios" {
		note = "The first action builds an XCTest runner and can take a couple of minutes; later ones are fast."
	}
	return strings.Join([]string{
		fmt.Sprintf("The user is watching %s (%s) in the Device panel.", d.Name, d.Version),
		"Act on it only with the device_ tools: device_launch_app before anything else, then device_snapshot for the refs (@e3) to act on, device_press, device_fill, device_type, device_scroll, device_swipe, device_button and device_alert. Prefer refs over points. Look with device_screenshot.",
		"Do not drive this simulator or emulator with agent-device, simctl, idb or adb: those go around the Device panel and the user's hold on it. They stay fine for builds, installs and logs.",
		"The user can take the device from you: a tool that answers \"The user has taken the device\" did nothing. Call it again to keep waiting, or tell the user you are waiting.",
		note,
	}, "\n")
}

type targetIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"Device. Default: the last one opened here."`
}
type screenshotOut struct {
	Device device `json:"device"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (t *deviceTools) screenshot(ctx context.Context, _ *mcp.CallToolRequest, in targetIn) (*mcp.CallToolResult, screenshotOut, error) {
	if err := t.allowed(); err != nil {
		return nil, screenshotOut{}, err
	}
	id, err := t.target(in.DeviceID)
	if err != nil {
		return nil, screenshotOut{}, err
	}
	png, err := t.s.screenshot(ctx, id)
	if err != nil {
		return nil, screenshotOut{}, fmt.Errorf("%s Call device_list to check the device state, and device_open if it needs to be reopened.", strings.TrimSuffix(err.Error(), ".")+".")
	}
	t.s.mu.Lock()
	d := t.s.find(id)
	out := screenshotOut{Device: device{ID: id}}
	if d != nil {
		out.Device = describe(d)
	}
	t.s.mu.Unlock()
	// A PNG's size is in its header.
	if len(png) >= 24 && string(png[1:4]) == "PNG" && string(png[12:16]) == "IHDR" {
		out.Width, out.Height = int(binary.BigEndian.Uint32(png[16:20])), int(binary.BigEndian.Uint32(png[20:24]))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: jsonText(out)},
		&mcp.ImageContent{Data: png, MIMEType: "image/png"},
	}}, out, nil
}

type closeIn struct {
	DeviceID string `json:"deviceId,omitempty" jsonschema:"Device to close. None: close all here."`
	Shutdown bool   `json:"shutdown,omitempty" jsonschema:"Also turn it off. Default false."`
}
type closeOut struct{}

func (t *deviceTools) close(ctx context.Context, _ *mcp.CallToolRequest, in closeIn) (*mcp.CallToolResult, closeOut, error) {
	if err := t.allowed(); err != nil {
		return nil, closeOut{}, err
	}
	ids := []string{in.DeviceID}
	if in.DeviceID == "" {
		ids = t.opened()
	}
	for _, id := range ids {
		t.s.close(t.thread, id)
		if in.Shutdown {
			if _, err := t.s.ShutdownDevice(rpc.Trusted(ctx), &inabav1.ShutdownDeviceRequest{DeviceId: id}); err != nil {
				return nil, closeOut{}, err
			}
		}
	}
	return nil, closeOut{}, nil
}
