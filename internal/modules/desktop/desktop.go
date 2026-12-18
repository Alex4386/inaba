// Package desktop is the desktop module: the machine's own screen, which people watch and
// use from the web and, when the host allows it, threads' agents use. It knows the desktop
// only as internal/desktop's interface; what provides it differs by system.
package desktop

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"go.uber.org/fx"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
)

// Module is the desktop module, for a host to run.
var Module = module.Module{
	Name:        "desktop",
	Title:       "Desktop",
	Description: "This machine's own screen, to watch and use from the web. Needs something to provide the desktop: on a Mac, the inaba app, allowed Screen Recording and Accessibility; on Windows, a host run signed in, not as a service; on Linux, an X11 session, a Wayland one (Sway, Hyprland and other wlroots desktops directly; GNOME, KDE and COSMIC through inaba-desktop-helper and their screen-sharing prompt, answered once at the machine), or the Headless setting.",
	// Off: it shows and drives the whole machine, which a host should be asked about.
	Default: false,
	Option: fx.Options(
		fx.Provide(newService),
		module.Provide((*service).contribution),
		fx.Invoke(func(lc fx.Lifecycle, s *service) { lc.Append(fx.StartStopHook(s.start, s.stop)) }),
	),
}

// describeTimeout is how long the provider gets to say what the desktop is.
const describeTimeout = 10 * time.Second

type service struct {
	inabav1connect.UnimplementedDesktopServiceHandler
	// The helper watches, which end with life: waited for by tests, so the next one's settings do not race them.
	helpers sync.WaitGroup
	events  module.Events
	threads module.Threads
	db      *gorm.DB
	// stopFollow ends the module's hearing of turns and of threads deleted.
	stopFollow []func()

	// life ends when the module stops, and with it every capture.
	life context.Context
	end  context.CancelFunc

	mu       sync.Mutex
	settings *inabav1.DesktopSettings
	// allowed is the threads whose people let their agent use the desktop in its running turn; asking is the
	// threads whose people are being asked, closed once they answer.
	allowed map[string]bool
	asking  map[string]chan struct{}
	// host is the host's desktop: the machine's own screen, or its headless one shared host-wide.
	host *screen

	// awake releases the hold that keeps the machine awake; nil when none is held.
	awake func()
	// own is the host's own headless desktop, while the settings ask for one shared host-wide.
	own *headless
	// shared is the headless desktops shared per project or per thread.
	shared sharedScreens
	// stopped is set once the module stops; a late call must not start a desktop no one will stop.
	stopped bool
	// helper stops following inaba-desktop-helper, while the settings ask for it (helper.go; on Windows always, while
	// it is installed); helperBuild is the helper's build once reached, and helperNote what the host's permissions say
	// of it.
	helper                  context.CancelFunc
	helperBuild, helperNote string
	// helperArgs are what the helper followed was run with, joined.
	helperArgs string
	// helperAsking is the question about the Windows helper open at the machine, asked from the settings.
	helperAsking inabav1.DesktopHelperAction
	// dataDir is the host's data folder, where the Linux helper keeps the portal's grant.
	dataDir string

	// The agent tools' address and token.
	agent agentServer
}

// screen is one desktop as the module shows it: the host's, or a headless one shared per project or per thread. Its
// fields are guarded by the service's mu.
type screen struct {
	// run is its headless desktop; nil for the host's, which is whatever is registered.
	run *desk.Headless
	// life ends when it is stopped, and with it its captures and watchers.
	life context.Context
	end  context.CancelFunc

	state *inabav1.DesktopState
	// changed is closed, and replaced, whenever state changes.
	changed chan struct{}
	// held is the left button an agent pressed with desktop_left_mouse_down and has not let go.
	held *heldButton
	// casts are the displays being captured, by id.
	casts map[uint32]*cast
	// unwatched gives back a desktop a person took, once no one has watched for a while.
	viewers   int
	unwatched *time.Timer
	// watchers are those following its state; used is when it was last used, for one shared per project or thread
	// to end once unused a while.
	watchers int
	used     time.Time
}

func newScreen(life context.Context, end context.CancelFunc, run *desk.Headless) *screen {
	return &screen{run: run, life: life, end: end, state: &inabav1.DesktopState{}, changed: make(chan struct{}), casts: map[uint32]*cast{}, used: time.Now()}
}

// desktop is what shows the screen.
func (sc *screen) desktop() (desk.Desktop, error) {
	if sc.run != nil {
		return sc.run.Desktop, nil
	}
	return desk.Current()
}

func newService(events module.Events, threads module.Threads, store module.Store, dataDir module.DataDir) (*service, error) {
	settings, err := loadSettings(store.DB)
	if err != nil {
		return nil, err
	}
	life, end := context.WithCancel(context.Background())
	return &service{events: events, threads: threads, db: store.DB, life: life, end: end, settings: settings, host: newScreen(life, end, nil), dataDir: string(dataDir)}, nil
}

func (s *service) start() error {
	if err := s.startAgent(); err != nil {
		return err
	}
	s.mu.Lock()
	if err := s.holdAwake(s.settings.KeepAwake); err != nil {
		slog.Warn("could not keep the desktop awake", "err", err)
	}
	if err := s.holdHeadless(s.settings); err != nil {
		slog.Warn("could not start the headless desktop", "err", err)
	}
	// On Windows the helper's service, when installed, is started as it is reached: never installed from here.
	s.holdHelper(s.helperFor(s.settings))
	s.mu.Unlock()
	s.stopFollow = append(s.stopFollow,
		s.events.Follow(func(e *inabav1.Event) bool { return e.GetTurnEnded() != nil || e.GetTurnStarted() != nil }, func(e module.ThreadEvent) {
			if e.Copied {
				return
			}
			if e.Event.GetTurnStarted() != nil {
				s.turnStarted(e.Thread.GetId())
				return
			}
			s.agentDone(e.Thread.GetId())
			s.turnEnded(e.Thread.GetId())
		}),
		s.events.OnDelete(s.threadGone),
		s.reapIdle(),
	)
	return nil
}

func (s *service) stop() {
	for _, stop := range s.stopFollow {
		stop()
	}
	s.end()
	s.stopAgent()
	// A button an agent held on the machine's own screen is let go: no one is left to.
	s.mu.Lock()
	h := s.host.held
	s.host.held = nil
	s.mu.Unlock()
	h.up()
	s.mu.Lock()
	s.stopped = true
	_ = s.holdAwake(false)
	s.holdHelper(nil)
	// No host to follow it: its pipe is not left serving the secure screens.
	if err := stopHelper(); err != nil {
		slog.Warn("could not stop the desktop helper", "err", err)
	}
	s.endHeadless()
	s.endShared(false)
	s.mu.Unlock()
}

// holdAwake takes or lets go of the hold that keeps the machine awake; the caller holds s.mu.
func (s *service) holdAwake(on bool) error {
	if on == (s.awake != nil) {
		return nil
	}
	if !on {
		s.awake()
		s.awake = nil
		return nil
	}
	release, err := keepAwake()
	if err != nil {
		return err
	}
	s.awake = release
	return nil
}

func (s *service) contribution() module.Contribution {
	return module.Contribution{
		Services:   func(server *connect.Server) { inabav1connect.RegisterDesktopServiceHandler(server, s) },
		MCPServers: s.mcpFor,
		Env:        s.envFor,
	}
}

// update changes the state and tells its watchers; the caller holds s.mu.
func (sc *screen) update(change func(*inabav1.DesktopState)) {
	change(sc.state)
	sc.state.Revision++
	close(sc.changed)
	sc.changed = make(chan struct{})
}

// snapshot is the screen's state now, and what is closed when it next changes.
func (s *service) snapshot(sc *screen) (*inabav1.DesktopState, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := proto.Clone(sc.state).(*inabav1.DesktopState)
	for _, c := range sc.casts {
		st.Captures = append(st.Captures, c.stats())
	}
	return st, sc.changed
}

// describe asks the provider afresh what the screen is and what it may do.
func (s *service) describe(ctx context.Context, sc *screen) *inabav1.DesktopState {
	ctx, cancel := context.WithTimeout(ctx, describeTimeout)
	defer cancel()
	var displays []*inabav1.DesktopDisplay
	var perms *inabav1.DesktopPermissions
	d, err := sc.desktop()
	if err == nil {
		displays, err = d.Displays(ctx)
	}
	if err == nil {
		perms, err = d.Permissions(ctx)
	}
	s.mu.Lock()
	if sc == s.host && s.helperNote != "" {
		if perms == nil {
			perms = &inabav1.DesktopPermissions{}
		}
		perms.Hint = strings.TrimSpace(perms.Hint + " " + s.helperNote)
	}
	// A screen stopped meanwhile stays as it was told: stopped.
	if sc.life.Err() == nil {
		sc.update(func(st *inabav1.DesktopState) {
			st.Available, st.Detail, st.Displays, st.Permissions = err == nil, "", displays, perms
			if err != nil {
				st.Detail = err.Error()
			}
		})
	}
	s.mu.Unlock()
	st, _ := s.snapshot(sc)
	return st
}

// share passes a person's opening or driving the screen on to a provider that shares it only once asked (desk.Sharer:
// the portal's, whose system asks the person at the machine). Only a person's action does: an agent's tool never puts
// that question at the machine. Why it is not shared is in the hint, and in the capture's or the input's error.
func (s *service) share(ctx context.Context, sc *screen) {
	if sc.run != nil {
		return
	}
	d, err := sc.desktop()
	sh, ok := d.(desk.Sharer)
	if err != nil || !ok {
		return
	}
	s.mu.Lock()
	granted := sc.state.Permissions.GetCapture() == inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED
	s.mu.Unlock()
	if !granted {
		_ = sh.Share(ctx)
	}
}

func (s *service) GetDesktopState(ctx context.Context, req *inabav1.GetDesktopStateRequest) (*inabav1.DesktopState, error) {
	sc, err := s.screenFor(ctx, req.ThreadId)
	if err != nil {
		return nil, err
	}
	return s.describe(ctx, sc), nil
}

func (s *service) WatchDesktopState(ctx context.Context, req *inabav1.WatchDesktopStateRequest, stream inabav1connect.DesktopServiceWatchDesktopStateServerStream) error {
	sc, err := s.screenFor(ctx, req.ThreadId)
	if err != nil {
		return err
	}
	s.watch(sc, 1)
	defer s.watch(sc, -1)
	// A watcher sees the desktop as it is now, not as it was when someone last asked.
	go s.describe(sc.life, sc)
	for {
		st, changed := s.snapshot(sc)
		if err := stream.Send(st); err != nil {
			return err
		}
		select {
		case <-changed:
		// Stopped, a shared one's watcher is let go, to ask again for the one it should watch now.
		case <-sc.life.Done():
			return nil
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *service) SendDesktopInput(ctx context.Context, req *inabav1.SendDesktopInputRequest) (*inabav1.SendDesktopInputResponse, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	if req.Input.GetEvent() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "no input given")
	}
	sc, err := s.screenFor(ctx, req.ThreadId)
	if err != nil {
		return nil, err
	}
	if err := s.personMay(sc); err != nil {
		return nil, err
	}
	s.share(ctx, sc)
	d, err := sc.desktop()
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if err := d.Input(ctx, req.Input); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err.Error())
	}
	return &inabav1.SendDesktopInputResponse{}, nil
}
