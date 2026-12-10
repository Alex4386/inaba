// Package desktop is the desktop module: the machine's own screen, which people watch and
// use from the web and, when the host allows it, threads' agents use. It knows the desktop
// only as internal/desktop's interface; what provides it differs by system.
package desktop

import (
	"context"
	"log/slog"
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
	Description: "This machine's own screen, to watch and use from the web. Needs something to provide the desktop: on a Mac, the inaba app, allowed Screen Recording and Accessibility; on Windows, a host run signed in, not as a service; on Linux, an X11 session (DISPLAY set).",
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
	events module.Events
	db     *gorm.DB
	// stopFollow ends the module's hearing of turns that ended.
	stopFollow func()

	// life ends when the module stops, and with it every capture.
	life context.Context
	end  context.CancelFunc

	mu       sync.Mutex
	settings *inabav1.DesktopSettings
	state    *inabav1.DesktopState
	// changed is closed, and replaced, whenever state changes.
	changed chan struct{}
	// casts are the displays being captured, by id.
	casts map[uint32]*cast
	// unwatched gives back a desktop a person took, once no one has watched for a while.
	viewers   int
	unwatched *time.Timer

	// awake releases the hold that keeps the machine awake; nil when none is held.
	awake func()
	// own is the host's own headless desktop, while the settings ask for one.
	own *headless

	// The agent tools' address and token.
	agent agentServer
}

func newService(events module.Events, store module.Store) (*service, error) {
	settings, err := loadSettings(store.DB)
	if err != nil {
		return nil, err
	}
	life, end := context.WithCancel(context.Background())
	return &service{events: events, db: store.DB, life: life, end: end, settings: settings, state: &inabav1.DesktopState{}, changed: make(chan struct{}), casts: map[uint32]*cast{}}, nil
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
	s.mu.Unlock()
	s.stopFollow = s.events.Follow(func(e *inabav1.Event) bool { return e.GetTurnEnded() != nil }, func(e module.ThreadEvent) {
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
	s.end()
	s.stopAgent()
	s.mu.Lock()
	_ = s.holdAwake(false)
	s.endHeadless()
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
	}
}

// update changes the state and tells its watchers; the caller holds s.mu.
func (s *service) update(change func(*inabav1.DesktopState)) {
	change(s.state)
	s.state.Revision++
	close(s.changed)
	s.changed = make(chan struct{})
}

// snapshot is the state now, and what is closed when it next changes.
func (s *service) snapshot() (*inabav1.DesktopState, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := proto.Clone(s.state).(*inabav1.DesktopState)
	for _, c := range s.casts {
		st.Captures = append(st.Captures, c.stats())
	}
	return st, s.changed
}

// describe asks the provider afresh what the desktop is and what it may do.
func (s *service) describe(ctx context.Context) *inabav1.DesktopState {
	ctx, cancel := context.WithTimeout(ctx, describeTimeout)
	defer cancel()
	var displays []*inabav1.DesktopDisplay
	var perms *inabav1.DesktopPermissions
	d, err := desk.Current()
	if err == nil {
		displays, err = d.Displays(ctx)
	}
	if err == nil {
		perms, err = d.Permissions(ctx)
	}
	s.mu.Lock()
	s.update(func(st *inabav1.DesktopState) {
		st.Available, st.Detail, st.Displays, st.Permissions = err == nil, "", displays, perms
		if err != nil {
			st.Detail = err.Error()
		}
	})
	s.mu.Unlock()
	st, _ := s.snapshot()
	return st
}

func (s *service) GetDesktopState(ctx context.Context, _ *inabav1.GetDesktopStateRequest) (*inabav1.DesktopState, error) {
	return s.describe(ctx), nil
}

func (s *service) WatchDesktopState(ctx context.Context, _ *inabav1.WatchDesktopStateRequest, stream inabav1connect.DesktopServiceWatchDesktopStateServerStream) error {
	// A watcher sees the desktop as it is now, not as it was when someone last asked.
	go s.describe(s.life)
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

func (s *service) SendDesktopInput(ctx context.Context, req *inabav1.SendDesktopInputRequest) (*inabav1.SendDesktopInputResponse, error) {
	if err := rpc.May(ctx, rpc.PermThreadsAnywhere); err != nil {
		return nil, err
	}
	if req.Input.GetEvent() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "no input given")
	}
	if err := s.personMay(); err != nil {
		return nil, err
	}
	d, err := desk.Current()
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if err := d.Input(ctx, req.Input); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err.Error())
	}
	return &inabav1.SendDesktopInputResponse{}, nil
}
