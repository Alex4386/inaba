package desktop

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Turned on, the host's own desktop is the one shown, at the size set, and what the host starts opens on it; turned
// off, the desktop and DISPLAY it stood in for come back.
func TestAHeadlessDesktopStandsInWhileOn(t *testing.T) {
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	display, had := os.LookupEnv("DISPLAY")
	s, _ := newTest(t, false)
	before, _ := desktop.Current()
	ctx := rpc.Trusted(context.Background())
	on := &inabav1.DesktopSettings{Headless: true, HeadlessSize: "800x600", HeadlessSession: "exec sleep 600"}
	if _, err := s.SaveDesktopSettings(ctx, on); err != nil {
		t.Fatal(err)
	}
	d, _ := desktop.Current()
	ds, err := d.Displays(ctx)
	if err != nil || len(ds) != 1 || ds[0].Width != 800 || ds[0].Height != 600 || os.Getenv("DISPLAY") != s.own.run.Display {
		t.Fatalf("displays %v (%v), DISPLAY %q", ds, err, os.Getenv("DISPLAY"))
	}
	// Another size makes it again.
	if _, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{Headless: true, HeadlessSize: "1024x768", HeadlessSession: on.HeadlessSession}); err != nil {
		t.Fatal(err)
	}
	d, _ = desktop.Current()
	if ds, _ := d.Displays(ctx); len(ds) != 1 || ds[0].Width != 1024 {
		t.Fatalf("resized to %v", ds)
	}
	if _, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{}); err != nil {
		t.Fatal(err)
	}
	now, nowHad := os.LookupEnv("DISPLAY")
	if after, _ := desktop.Current(); after != before || now != display || nowHad != had || s.own != nil {
		t.Fatalf("not given back: desktop %v (was %v), DISPLAY %q %v (was %q %v)", after, before, now, nowHad, display, had)
	}
	// A size it cannot make is not saved as on.
	if _, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{Headless: true, HeadlessSize: "big"}); connect.CodeOf(err) != connect.CodeFailedPrecondition || s.settings.Headless {
		t.Fatalf("a bad size: %v, saved %v", err, s.settings.Headless)
	}
	// Stopping the module takes it down.
	if _, err := s.SaveDesktopSettings(ctx, on); err != nil {
		t.Fatal(err)
	}
	s.stop()
	if s.own != nil {
		t.Fatal("the module stopped, and its own desktop runs on")
	}
}

// threadsOf is the host's threads as the module asks for them: by id, in the projects given.
type threadsOf struct {
	module.Threads
	projects map[string]string
}

// Everyone drives every thread but "driven", which someone else does.
func (f threadsOf) MayDrive(_ context.Context, thread string) error {
	if thread == "driven" {
		return connect.NewError(connect.CodePermissionDenied, "someone else is driving this thread")
	}
	return nil
}

func (f threadsOf) ReloadTools(string) {}

// The thread's people let the agent use the desktop each time it asks.
func (f threadsOf) Ask(context.Context, string, *inabav1.PermissionRequest) (string, string, error) {
	return "allow_once", "", nil
}

func (f threadsOf) GetThread(_ context.Context, req *inabav1.GetThreadRequest) (*inabav1.Thread, error) {
	project, ok := f.projects[req.ThreadId]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, "no thread "+req.ThreadId)
	}
	return &inabav1.Thread{Id: req.ThreadId, ProjectId: project}, nil
}

// sharedTest is a module with threads a and b in project p, and c in none.
func sharedTest(t *testing.T) *service {
	t.Helper()
	if _, err := exec.LookPath("Xvfb"); err != nil {
		t.Skip("no Xvfb")
	}
	s, _ := newTest(t, true)
	s.threads = threadsOf{projects: map[string]string{"a": "p", "b": "p", "c": ""}}
	t.Cleanup(s.stop)
	return s
}

func share(t *testing.T, s *service, sharing inabav1.DesktopSharing) {
	t.Helper()
	if _, err := s.SaveDesktopSettings(rpc.Trusted(context.Background()), &inabav1.DesktopSettings{AgentAccess: true, Headless: true, HeadlessSize: "640x480", HeadlessSession: "exec sleep 600", HeadlessSharing: sharing}); err != nil {
		t.Fatal(err)
	}
}

// displayOf is the X display of the desktop the thread means, started for it.
func displayOf(t *testing.T, s *service, thread string) string {
	t.Helper()
	sc, err := s.screenFor(context.Background(), thread)
	if err != nil {
		t.Fatal(err)
	}
	if sc.run == nil {
		return os.Getenv("DISPLAY")
	}
	return sc.run.Display
}

func alive(display string) bool {
	_, err := desktop.X11(display).Displays(context.Background())
	return err == nil
}

// Per thread each has a desktop of its own, given to its processes as DISPLAY and ended with it; per project its threads
// share one; host-wide all share the host's; changing it ends those there were.
func TestHeadlessDesktopsAreSharedAsSet(t *testing.T) {
	s := sharedTest(t)
	hostDisplay, hadDisplay := os.LookupEnv("DISPLAY")
	share(t, s, inabav1.DesktopSharing_DESKTOP_SHARING_THREAD)
	a, b := displayOf(t, s, "a"), displayOf(t, s, "b")
	if a == b || displayOf(t, s, "a") != a || !alive(a) || !alive(b) {
		t.Fatalf("per thread: a on %s, b on %s", a, b)
	}
	if got := s.envFor(&inabav1.Thread{Id: "b", ProjectId: "p"}, nil); got["DISPLAY"] != b {
		t.Fatalf("b's processes got %v, want DISPLAY %s", got, b)
	}
	if now, had := os.LookupEnv("DISPLAY"); now != hostDisplay || had != hadDisplay {
		t.Fatalf("the host's DISPLAY became %q", now)
	}
	// The host's desktop is still the host's.
	if sc, _ := s.screenFor(context.Background(), ""); sc != s.host {
		t.Fatal("no thread named, and not the host's desktop")
	}
	if _, err := s.screenFor(context.Background(), "nope"); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("a thread that is not: %v", err)
	}
	// A thread deleted takes its desktop with it.
	s.threadGone("a")
	if alive(a) || !alive(b) {
		t.Fatalf("after a went: a alive %v, b alive %v", alive(a), alive(b))
	}

	share(t, s, inabav1.DesktopSharing_DESKTOP_SHARING_PROJECT)
	if alive(b) {
		t.Fatal("the sharing changed, and b's own desktop runs on")
	}
	a, b = displayOf(t, s, "a"), displayOf(t, s, "b")
	c := displayOf(t, s, "c")
	if a != b || c == a || !alive(a) || !alive(c) {
		t.Fatalf("per project: a on %s, b on %s, c (in none) on %s", a, b, c)
	}

	was := s.shared.all()
	share(t, s, inabav1.DesktopSharing_DESKTOP_SHARING_UNSPECIFIED)
	if len(s.shared.screens) != 0 || was[0].life.Err() == nil || was[1].life.Err() == nil {
		t.Fatal("host-wide now, and the project's desktops run on")
	}
	// The host's own may have taken one of their numbers, free again.
	for _, d := range []string{a, c} {
		if d != s.own.run.Display && alive(d) {
			t.Fatalf("host-wide now, and %s runs on", d)
		}
	}
	a, b = displayOf(t, s, "a"), displayOf(t, s, "c")
	if a != b || a != s.own.run.Display || s.envFor(&inabav1.Thread{Id: "a"}, nil) != nil {
		t.Fatalf("host-wide: a on %s, c on %s, the host's %s", a, b, s.own.run.Display)
	}
}

// One unused for a while ends; a turn of a thread given it makes it again where its programs look, and holds it.
func TestASharedHeadlessDesktopEndsUnused(t *testing.T) {
	s := sharedTest(t)
	share(t, s, inabav1.DesktopSharing_DESKTOP_SHARING_THREAD)
	defer func(was time.Duration) { sharedIdle = was }(sharedIdle)
	sharedIdle = 0
	a := s.envFor(&inabav1.Thread{Id: "a", ProjectId: "p"}, nil)["DISPLAY"]
	s.reap()
	if alive(a) {
		t.Fatal("unused, and it runs on")
	}
	// Its display is held for it meanwhile.
	if c := displayOf(t, s, "c"); c == a {
		t.Fatalf("c's desktop took %s, a's", a)
	}
	s.turnStarted("a")
	if sc := s.shared.screens["thread:a"]; sc == nil || sc.run.Display != a {
		t.Fatalf("a's turn started, and %s is not back", a)
	}
	s.reap()
	if !alive(a) {
		t.Fatal("ended while its thread's turn ran")
	}
	s.turnEnded("a")
	s.reap()
	if alive(a) {
		t.Fatal("unused after the turn, and it runs on")
	}
}

// Each shared desktop has its own state: who has it, and which agent.
func TestSharedHeadlessDesktopsAreUsedApart(t *testing.T) {
	s := sharedTest(t)
	share(t, s, inabav1.DesktopSharing_DESKTOP_SHARING_THREAD)
	ctx := rpc.Trusted(context.Background())
	if _, err := s.SetDesktopControl(ctx, &inabav1.SetDesktopControlRequest{ThreadId: "a", Control: inabav1.DesktopControl_DESKTOP_CONTROL_USER}); err != nil {
		t.Fatal(err)
	}
	if res := call(t, dial(t, s, "b"), "desktop_left_click", map[string]any{"coordinate": []int{10, 10}}); res.IsError {
		t.Fatalf("b's agent, while a person has a's desktop: %+v", res.Content)
	}
	sa, _ := s.screenFor(ctx, "a")
	sb, _ := s.screenFor(ctx, "b")
	a, _ := s.snapshot(sa)
	b, _ := s.snapshot(sb)
	if a.Control != inabav1.DesktopControl_DESKTOP_CONTROL_USER || b.Control != inabav1.DesktopControl_DESKTOP_CONTROL_AGENT || b.AgentThreadId != "b" {
		t.Fatalf("a %v, b %v %q", a.Control, b.Control, b.AgentThreadId)
	}
	if st, err := s.GetDesktopState(ctx, &inabav1.GetDesktopStateRequest{ThreadId: "b"}); err != nil || !st.Available || len(st.Displays) != 1 || st.Displays[0].Width != 640 {
		t.Fatalf("b's state: %v %v", st, err)
	}
}

// Another size makes the shared desktops running again, on the displays they had.
func TestSharedHeadlessDesktopsAreMadeAgainWhereTheyWere(t *testing.T) {
	s := sharedTest(t)
	share(t, s, inabav1.DesktopSharing_DESKTOP_SHARING_THREAD)
	a := displayOf(t, s, "a")
	if _, err := s.SaveDesktopSettings(rpc.Trusted(context.Background()), &inabav1.DesktopSettings{Headless: true, HeadlessSize: "800x600", HeadlessSession: "exec sleep 600", HeadlessSharing: inabav1.DesktopSharing_DESKTOP_SHARING_THREAD}); err != nil {
		t.Fatal(err)
	}
	sc := s.shared.screens["thread:a"]
	if sc == nil || sc.run.Display != a {
		t.Fatalf("a's desktop not made again on %s: %v", a, sc)
	}
	if ds, err := desktop.X11(a).Displays(context.Background()); err != nil || len(ds) != 1 || ds[0].Width != 800 {
		t.Fatalf("a's desktop %v, %v", ds, err)
	}
}

// One who does not drive a thread watches its desktop if it runs, and does not start it; once the module stops, none
// is started.
func TestASharedHeadlessDesktopIsStartedOnlyForItsThread(t *testing.T) {
	s := sharedTest(t)
	s.threads = threadsOf{projects: map[string]string{"driven": ""}}
	share(t, s, inabav1.DesktopSharing_DESKTOP_SHARING_THREAD)
	ctx := context.Background()
	if _, err := s.screenFor(ctx, "driven"); connect.CodeOf(err) != connect.CodePermissionDenied || len(s.shared.screens) != 0 {
		t.Fatalf("someone else's thread: %v, %d desktops", err, len(s.shared.screens))
	}
	d := s.envFor(&inabav1.Thread{Id: "driven"}, nil)["DISPLAY"]
	if sc, err := s.screenFor(ctx, "driven"); err != nil || sc.run.Display != d {
		t.Fatalf("someone else's thread's desktop running: %v", err)
	}
	s.stop()
	if env := s.envFor(&inabav1.Thread{Id: "other"}, nil); env != nil || alive(d) || len(s.shared.screens) != 0 {
		t.Fatalf("stopped, and a desktop was started: %v", env)
	}
}

// buttonDown is whether the left button is down on the X display, as X tells it.
func buttonDown(t *testing.T, display string) bool {
	t.Helper()
	c, err := xgb.NewConnDisplay(display)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p, err := xproto.QueryPointer(c, xproto.Setup(c).DefaultScreen(c).Root).Reply()
	if err != nil {
		t.Fatal(err)
	}
	return p.Mask&xproto.KeyButMaskButton1 != 0
}

// Threads with desktops of their own act and hold the button apart: one's turn ending, or a person taking its desktop,
// lets go of what it held there and of nothing on the other's.
func TestSharedHeadlessDesktopsHoldApart(t *testing.T) {
	s := sharedTest(t)
	share(t, s, inabav1.DesktopSharing_DESKTOP_SHARING_THREAD)
	ctx := rpc.Trusted(context.Background())
	sa, _ := s.screenFor(ctx, "a")
	sb, _ := s.screenFor(ctx, "c")
	a, c := dial(t, s, "a"), dial(t, s, "c")
	for _, cs := range []*mcp.ClientSession{a, c} {
		if res := call(t, cs, "desktop_mouse_move", map[string]any{"coordinate": []int{10, 20}}); res.IsError || textOf(t, res) != "OK" {
			t.Fatalf("move: %+v", res.Content)
		}
		if res := call(t, cs, "desktop_left_mouse_down", nil); res.IsError || textOf(t, res) != "OK" {
			t.Fatalf("down: %+v", res.Content)
		}
	}
	held := func(sc *screen, thread string) bool {
		st, _ := s.snapshot(sc)
		s.mu.Lock()
		defer s.mu.Unlock()
		return sc.held != nil && sc.held.thread == thread && st.AgentPointer.GetHeld() && st.AgentThreadId == thread && buttonDown(t, sc.run.Display)
	}
	if !held(sa, "a") || !held(sb, "c") {
		t.Fatal("each thread's button is not held on its own desktop")
	}
	// Where each was put, on its own desktop.
	if got := textOf(t, call(t, c, "desktop_cursor_position", nil)); got != "X=10, Y=20" {
		t.Fatalf("c's cursor: %q", got)
	}
	s.agentDone("a")
	if st, _ := s.snapshot(sa); sa.held != nil || st.AgentPointer.GetHeld() || buttonDown(t, sa.run.Display) {
		t.Fatalf("a's turn ended, and its button is held: %v", st.AgentPointer)
	}
	if !held(sb, "c") {
		t.Fatal("a's turn ended, and c's button was let go")
	}
	if _, err := s.SetDesktopControl(ctx, &inabav1.SetDesktopControlRequest{ThreadId: "c", Control: inabav1.DesktopControl_DESKTOP_CONTROL_USER}); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.snapshot(sb); sb.held != nil || st.AgentPointer.GetHeld() || buttonDown(t, sb.run.Display) {
		t.Fatalf("a person took c's desktop, and its button is held: %v", st.AgentPointer)
	}
}
