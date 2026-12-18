// Package devices is the devices module: iOS Simulators and Android emulators and phones on
// the host, which people watch and use from the web and threads' agents drive. It runs Expo's
// device hub, an npm package it installs when first needed, and serves it through the host.
package devices

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"go.uber.org/fx"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/threadmcp"
	"github.com/Alex4386/inaba/pkg/module"
)

// Module is the devices module, for a host to run. It needs Node 22.12 or later and npm.
var Module = module.Module{
	Name:        "devices",
	Title:       "Devices",
	Description: "iOS Simulators and Android emulators and phones on this machine, to watch and use from the web. Runs Expo's device hub, installed with npm when first used; needs Node 22.12 or later, and Xcode or the Android SDK.",
	// Off: it installs and runs a program from npm, which a host should be asked about.
	Default: false,
	Option: fx.Options(
		fx.Provide(newService),
		module.Provide((*service).contribution),
		fx.Invoke(func(lc fx.Lifecycle, s *service) { lc.Append(fx.StartStopHook(s.start, s.stop)) }),
	),
}

// hubPath is where the hub is served on the host.
const hubPath = "/v1/device-hub"

// The oldest Node the hub runs on.
const minNodeMajor, minNodeMinor = 22, 12

type service struct {
	inabav1connect.UnimplementedDevicesServiceHandler
	threads module.Threads
	events  module.Events
	// stopFollow ends the module's hearing of deleted threads.
	stopFollow func()
	db         *gorm.DB
	dir        string
	node       string

	// life ends when the module stops, and with it the hub.
	life context.Context
	end  context.CancelFunc

	mu       sync.Mutex
	settings *inabav1.DevicesSettings
	state    *inabav1.DeviceState
	// changed is closed, and replaced, whenever state changes.
	changed chan struct{}
	// hub is the running hub, set while state's status is ready.
	hub *hub
	// starting is closed once the hub being brought up is ready or has failed; nil when none is.
	starting chan struct{}
	stopped  bool
	// sdkChanged hands the supervisor the next start's channel when rescan took its hub out of service.
	sdkChanged chan chan struct{}
	// supervising is done once the hub's supervisor has stopped it.
	supervising sync.WaitGroup

	// The agent tools, and the lock on agent-device's install and daemon.
	agentTools *threadmcp.Server
	// The relay threads' agent-device commands reach its daemon through, to see where they touch.
	relayListener net.Listener
	agentMu       sync.Mutex
	// opening holds the device_open calls still at work, by thread and device, so a call
	// again after a slow boot waits for the same one. Guarded by mu.
	opening map[string]*openCall
	// stopping is done once daemons stopped by turning agent access off are.
	stopping sync.WaitGroup
	// stopTurns ends its hearing of ended turns.
	stopTurns func()
	// People watching each device, and the timers that give back one they took once none do.
	// Guarded by mu.
	viewers   map[string]int
	unwatched map[string]*time.Timer
}

var nodeVersion = regexp.MustCompile(`^v(\d+)\.(\d+)\.`)

func newService(threads module.Threads, events module.Events, dataDir module.DataDir, store module.Store) (*service, error) {
	settings, err := loadSettings(store.DB)
	if err != nil {
		return nil, err
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return nil, errors.New("no Node found on this host, which the device hub runs on; install Node 22.12 or later, so node and npm are on the PATH")
	}
	if _, err := exec.LookPath("npm"); err != nil {
		return nil, errors.New("no npm found on this host, which installs the device hub; install it with Node")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, node, "--version").Output()
	if err != nil {
		return nil, errors.New("could not run node --version on this host")
	}
	m := nodeVersion.FindSubmatch(out)
	if m == nil {
		return nil, errors.New("could not read the version of this host's Node")
	}
	major, _ := strconv.Atoi(string(m[1]))
	minor, _ := strconv.Atoi(string(m[2]))
	if major < minNodeMajor || major == minNodeMajor && minor < minNodeMinor {
		return nil, fmt.Errorf("the device hub needs Node 22.12 or later; this host has %s", string(m[0][:len(m[0])-1]))
	}
	dir := filepath.Join(string(dataDir), "devices")
	if dataDir == "" {
		if dir, err = os.MkdirTemp("", "inaba-devices-"); err != nil {
			return nil, err
		}
	}
	life, end := context.WithCancel(context.Background())
	return &service{threads: threads, events: events, db: store.DB, dir: dir, node: node, life: life, end: end, settings: settings, state: &inabav1.DeviceState{}, changed: make(chan struct{}), sdkChanged: make(chan chan struct{}, 1)}, nil
}

// start only listens for deleted threads and agents: the hub is installed and started when
// first needed, as that can take minutes.
func (s *service) start() error {
	if err := s.startAgent(); err != nil {
		return err
	}
	s.stopFollow = s.events.OnDelete(s.forget)
	s.stopTurns = s.events.Follow(func(e *inabav1.Event) bool { return e.GetTurnEnded() != nil }, func(e module.ThreadEvent) {
		if !e.Copied {
			s.agentDone(e.Thread.GetId())
		}
	})
	return nil
}

func (s *service) stop() {
	if s.stopFollow != nil {
		s.stopFollow()
	}
	if s.stopTurns != nil {
		s.stopTurns()
	}
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	s.end()
	s.supervising.Wait()
	s.stopping.Wait()
	s.stopAgent()
}

func (s *service) contribution() module.Contribution {
	return module.Contribution{
		Services:   func(server *connect.Server) { inabav1connect.RegisterDevicesServiceHandler(server, s) },
		Routes:     map[string]http.Handler{hubPath + "/{rest...}": http.HandlerFunc(s.serveHub)},
		MCPServers: s.mcpFor,
		Instructions: func(_ *inabav1.Thread, project *inabav1.Project) string {
			if !s.agentAccess() || slices.Contains(project.GetTools().GetOffModules(), "devices") {
				return ""
			}
			return devicesInstructions
		},
	}
}

// devicesInstructions are in the agent's prompt from the start: an agent that drove a device with agent-device, simctl or
// adb went around the Device panel and the person's hold on it.
const devicesInstructions = "To use an iOS Simulator or Android Emulator, call device_open, then act on the device only " +
	"with the device_ tools (device_launch_app, device_snapshot, device_press, device_fill, device_type, device_scroll, " +
	"device_swipe, device_button, device_alert, device_screenshot): the person watches it in the Device panel and can " +
	"take it from you. On an iOS Simulator or Android Emulator (AVD), do not run agent-device, simctl, idb or adb to " +
	"launch apps, tap, type, handle alerts or take screenshots, whatever folder, session or flags you find for them. " +
	"They stay fine for builds, installs and logs, and for a physical device."

// update changes the state and tells its watchers; the caller holds s.mu.
func (s *service) update(change func(*inabav1.DeviceState)) {
	change(s.state)
	s.state.Revision++
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *service) setStatus(status inabav1.DeviceHubStatus, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.update(func(st *inabav1.DeviceState) { st.Status, st.Detail = status, detail })
}

// snapshot is the state now, and what is closed when it next changes.
func (s *service) snapshot() (*inabav1.DeviceState, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return proto.Clone(s.state).(*inabav1.DeviceState), s.changed
}

// ready returns the running hub, starting it in the background if it is not running, and
// waiting for it unless wait is false. retry starts again a hub that failed.
func (s *service) ready(ctx context.Context, wait, retry bool) (client, error) {
	for {
		s.mu.Lock()
		if s.stopped {
			s.mu.Unlock()
			return client{}, connect.NewError(connect.CodeUnavailable, "the devices module is stopping")
		}
		if s.hub != nil {
			c := client{origin: s.hub.origin, token: s.hub.token, sdk: s.hub.sdk}
			s.mu.Unlock()
			return c, nil
		}
		started := s.starting
		if started == nil {
			if s.state.Status == inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_FAILED && !retry {
				detail := s.state.Detail
				s.mu.Unlock()
				return client{}, connect.NewError(connect.CodeUnavailable, "the device hub is not running: "+detail)
			}
			retry = false
			started = make(chan struct{})
			s.starting = started
			s.supervising.Add(1)
			go s.supervise(started)
		}
		s.mu.Unlock()
		if !wait {
			return client{}, connect.NewError(connect.CodeUnavailable, "the device hub is starting")
		}
		select {
		case <-started:
		case <-ctx.Done():
			return client{}, ctx.Err()
		}
		// A hub that failed has its reason in the state; one that became ready is taken above.
		s.mu.Lock()
		failed := s.hub == nil && s.starting == nil
		detail := s.state.Detail
		s.mu.Unlock()
		if failed {
			return client{}, connect.NewError(connect.CodeUnavailable, "the device hub is not running: "+detail)
		}
	}
}

// supervise installs the hub if need be and keeps it running until the module stops,
// restarting it when it exits. It gives up, saying why in the state, when it cannot start it.
func (s *service) supervise(started chan struct{}) {
	defer s.supervising.Done()
	// settle ends the start under way, with the hub ready or not.
	settle := func(h *hub, status inabav1.DeviceHubStatus, detail string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.hub = h
		close(started)
		s.starting = nil
		s.update(func(st *inabav1.DeviceState) { st.Status, st.Detail = status, detail })
	}
	failed := func(err error) {
		if s.life.Err() == nil {
			slog.Warn("the device hub could not start", "error", err.Error())
		}
		settle(nil, inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_FAILED, err.Error())
	}
	base := s.dir
	if !installed(toolDir(base)) {
		s.setStatus(inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_INSTALLING, "Installing "+hubPackage+" "+hubVersion+" with npm")
	}
	entry, err := install(s.life, base)
	if err != nil {
		failed(err)
		return
	}
	state := filepath.Join(s.dir, "hub")
	if err := os.MkdirAll(state, 0o700); err != nil {
		failed(fmt.Errorf("could not make the device hub's folder: %w", err))
		return
	}
	var b backoff
	for {
		s.setStatus(inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_STARTING, "")
		s.mu.Lock()
		sdk := s.settings.AndroidSdkPath
		s.mu.Unlock()
		root := androidSDK(sdk)
		h, err := spawn(s.life, s.node, entry, s.dir, root, hubEnv(root, state))
		if err != nil {
			failed(err)
			return
		}
		h.sdk = root
		settle(h, inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_READY, "")
		var next chan struct{}
		select {
		case <-s.life.Done():
			h.stop()
			// A start rescan handed over is ended too, so no one waits on it: stopped is set, so no more come.
			s.mu.Lock()
			select {
			case next = <-s.sdkChanged:
				close(next)
				s.starting = nil
			default:
			}
			s.mu.Unlock()
			s.setStatus(inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_UNSPECIFIED, "")
			return
		case <-h.exited:
		case next = <-s.sdkChanged:
			h.stop()
		}
		if next != nil {
			// Started again at once, with the SDK found now; callers wait on next, as for the first start.
			started = next
			b = backoff{}
			continue
		}
		// Callers wait for the restart, as for the first start.
		s.mu.Lock()
		s.hub = nil
		// rescan may have taken the hub out of service, under s.mu, after it ended: make that start, at once.
		select {
		case next = <-s.sdkChanged:
			s.mu.Unlock()
			started, b = next, backoff{}
			continue
		default:
		}
		delay := b.after(time.Since(h.started))
		slog.Warn("the device hub exited; restarting it", "delay", delay)
		started = make(chan struct{})
		s.starting = started
		s.update(func(st *inabav1.DeviceState) {
			st.Status, st.Detail = inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_STARTING, "The device hub stopped; starting it again"
		})
		s.mu.Unlock()
		select {
		case <-s.life.Done():
			settle(nil, inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_UNSPECIFIED, "")
			return
		case <-time.After(delay):
		}
	}
}

// find is a listed device by id; the caller holds s.mu.
func (s *service) find(id string) *inabav1.Device {
	for _, d := range s.state.Devices {
		if d.Id == id {
			return d
		}
	}
	// A booted emulator's id is its serial; the AVD name it was listed by still finds it.
	for _, d := range s.state.Devices {
		if d.Platform == "android" && !d.Physical && d.Name == id {
			return d
		}
	}
	return nil
}

// rescan starts the hub again when the Android SDK it would find now is not the one it was started
// with: one installed, or set in the settings, after it started. A hub started without one lists
// no Android devices at all. The caller holds s.mu.
func (s *service) rescan() {
	if s.stopped || s.hub == nil || androidSDK(s.settings.GetAndroidSdkPath()) == s.hub.sdk {
		return
	}
	// agent-device's daemon has the SDK it started with too: the next device command starts it again.
	// Apart, as stopDaemon takes agentMu, which daemon holds while it takes s.mu.
	s.stopping.Add(1)
	go func() {
		defer s.stopping.Done()
		s.stopDaemon()
	}()
	next := make(chan struct{})
	s.hub, s.starting = nil, next
	s.update(func(st *inabav1.DeviceState) {
		st.Status, st.Detail = inabav1.DeviceHubStatus_DEVICE_HUB_STATUS_STARTING, "The Android SDK changed; starting the device hub again"
	})
	// Never full: the hub stays out of service, so rescan does nothing, until the supervisor takes this.
	s.sdkChanged <- next
}

// list lists the host's devices afresh from the hub, starting it if need be.
func (s *service) list(ctx context.Context, retry bool) (*inabav1.DeviceState, error) {
	s.mu.Lock()
	s.rescan()
	s.mu.Unlock()
	c, err := s.ready(ctx, true, retry)
	if err != nil {
		return nil, err
	}
	devices, detail, err := c.list(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, "could not list the devices: "+err.Error())
	}
	s.mu.Lock()
	s.update(func(st *inabav1.DeviceState) { st.Devices, st.Detail = devices, detail })
	s.mu.Unlock()
	st, _ := s.snapshot()
	return st, nil
}

// device is a device by id, listing again if it is not known yet.
func (s *service) device(ctx context.Context, id string) (client, *inabav1.Device, error) {
	c, err := s.ready(ctx, true, false)
	if err != nil {
		return client{}, nil, err
	}
	s.mu.Lock()
	d := s.find(id)
	s.mu.Unlock()
	if d == nil {
		if _, err := s.list(ctx, false); err != nil {
			return client{}, nil, err
		}
		s.mu.Lock()
		d = s.find(id)
		s.mu.Unlock()
	}
	if d == nil {
		return client{}, nil, connect.NewError(connect.CodeNotFound, "no device "+id+" on this host")
	}
	return c, proto.Clone(d).(*inabav1.Device), nil
}

// open boots the device if it is off, readies its stream, and records that the thread (if
// any) and user opened it.
func (s *service) open(ctx context.Context, threadID, user, deviceID string) (*inabav1.Device, error) {
	if threadID != "" {
		if _, err := s.threads.GetThread(rpc.Trusted(ctx), &inabav1.GetThreadRequest{ThreadId: threadID}); err != nil {
			return nil, err
		}
	}
	c, d, err := s.device(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if d.Booted {
		err = c.attach(ctx, d)
	} else {
		err = c.boot(ctx, d)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err.Error())
	}
	if !d.Booted {
		// Booting can change an emulator's id from its AVD name to its serial.
		if st, err := s.list(ctx, false); err == nil {
			for _, l := range st.Devices {
				if l.Id == d.Id || l.Name == d.Name && l.Platform == d.Platform && l.Booted {
					d = l
					break
				}
			}
		}
		// The hub calls an emulator booted once adb sees it, well before Android draws a frame.
		if d.Platform == "android" {
			if err := c.waitBooted(ctx, d.Id); err != nil {
				return nil, connect.NewError(connect.CodeUnavailable, err.Error())
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.state.Sessions {
		if e.DeviceId == d.Id && e.ThreadId == threadID && e.User == user {
			return d, nil
		}
	}
	s.update(func(st *inabav1.DeviceState) {
		st.Sessions = append(st.Sessions, &inabav1.DeviceSession{DeviceId: d.Id, ThreadId: threadID, User: user})
	})
	return d, nil
}

// screenshot is a PNG of the device's screen.
func (s *service) screenshot(ctx context.Context, deviceID string) ([]byte, error) {
	c, d, err := s.device(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	png, err := c.screenshot(ctx, d)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err.Error())
	}
	return png, nil
}

// close ends the thread's use of the device; the device keeps running.
func (s *service) close(threadID, deviceID string) {
	s.dropSessions(func(e *inabav1.DeviceSession) bool { return e.DeviceId == deviceID && e.ThreadId == threadID })
}

// forget ends a deleted thread's use of devices.
func (s *service) forget(threadID string) {
	s.dropSessions(func(e *inabav1.DeviceSession) bool { return e.ThreadId == threadID })
}

func (s *service) dropSessions(drop func(*inabav1.DeviceSession) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept, dropped []*inabav1.DeviceSession
	for _, e := range s.state.Sessions {
		if drop(e) {
			dropped = append(dropped, e)
		} else {
			kept = append(kept, e)
		}
	}
	s.release(dropped)
	for _, e := range dropped {
		s.agentDoneLocked(e.ThreadId, e.DeviceId)
	}
	if len(kept) != len(s.state.Sessions) {
		s.update(func(st *inabav1.DeviceState) { st.Sessions = kept })
	}
}

func (s *service) WatchDeviceState(ctx context.Context, _ *inabav1.WatchDeviceStateRequest, stream inabav1connect.DevicesServiceWatchDeviceStateServerStream) error {
	// Watching brings the hub up for a viewer, who sees it install and start, and then lists
	// the devices afresh, as the hub's own state knows nothing of them.
	go func() { _, _ = s.list(s.life, false) }()
	for {
		st, changed := s.snapshot()
		if err := stream.Send(st); err != nil {
			return err
		}
		select {
		case <-changed:
		case <-s.life.Done():
			return nil
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *service) ListDevices(ctx context.Context, req *inabav1.DeviceListRequest) (*inabav1.DeviceState, error) {
	return s.list(ctx, req.Retry)
}

func (s *service) OpenDevice(ctx context.Context, req *inabav1.OpenDeviceRequest) (*inabav1.OpenDeviceResponse, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	user, _ := rpc.Caller(ctx)
	d, err := s.open(ctx, req.ThreadId, user, req.DeviceId)
	if err != nil {
		return nil, err
	}
	return &inabav1.OpenDeviceResponse{Device: d, HubPath: hubPath}, nil
}

func (s *service) CloseDevice(ctx context.Context, req *inabav1.CloseDeviceRequest) (*inabav1.CloseDeviceResponse, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	s.close(req.ThreadId, req.DeviceId)
	return &inabav1.CloseDeviceResponse{}, nil
}

func (s *service) ShutdownDevice(ctx context.Context, req *inabav1.ShutdownDeviceRequest) (*inabav1.ShutdownDeviceResponse, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	c, d, err := s.device(ctx, req.DeviceId)
	if err != nil {
		return nil, err
	}
	if err := c.shutdown(ctx, d); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err.Error())
	}
	s.dropSessions(func(e *inabav1.DeviceSession) bool { return e.DeviceId == d.Id })
	// Turned off, it is no one's.
	s.mu.Lock()
	s.setControl(d.Id, inabav1.DeviceControl_DEVICE_CONTROL_UNSPECIFIED, "")
	s.mu.Unlock()
	_, _ = s.list(ctx, false)
	return &inabav1.ShutdownDeviceResponse{}, nil
}
