package desktop

import (
	"context"
	"errors"
	"io"
	"net"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/rpc"
)

// Reached, the helper is the host's desktop; gone, the host's own is again, and the host keeps trying.
func TestTheHelperStandsInWhileReached(t *testing.T) {
	helperRetry = 10 * time.Millisecond
	t.Cleanup(func() { helperRetry = 2 * time.Second })
	s, own := newTest(t, false)
	theirs := &fake{}
	agent := make(chan net.Conn, 1)
	dials := 0
	dial := func() (io.ReadWriteCloser, error) {
		dials++
		if dials > 1 {
			return nil, errors.New("no pipe")
		}
		host, a := net.Pipe()
		agent <- a
		go func() {
			if _, _, err := desk.ReadHello(a); err != nil {
				return
			}
			_ = desk.WriteHello(a, "v0.0.1-old")
			_ = desk.ServeRemote(a, theirs, nil)
		}()
		return host, nil
	}
	ctx, stop := context.WithCancel(s.life)
	followed := make(chan struct{})
	go func() { s.followHelper(ctx, dial); close(followed) }()
	defer func() { stop(); <-followed }()
	waitFor(t, func() bool { d, _ := desk.Current(); _, ok := d.(*desk.Remote); return ok })

	ctx2 := rpc.Trusted(context.Background())
	d, _ := s.host.desktop()
	if err := d.Input(ctx2, &inabav1.DesktopInput{DisplayId: 7, Event: &inabav1.DesktopInput_Type{Type: &inabav1.DesktopType{Text: "hi"}}}); err != nil {
		t.Fatal(err)
	}
	theirs.mu.Lock()
	own.mu.Lock()
	if len(theirs.inputs) != 1 || len(own.inputs) != 0 {
		t.Fatalf("input reached the helper %d times and the host's own %d", len(theirs.inputs), len(own.inputs))
	}
	own.mu.Unlock()
	theirs.mu.Unlock()
	if st, _ := s.GetDesktopState(ctx2, &inabav1.GetDesktopStateRequest{}); !strings.Contains(st.GetPermissions().GetHint(), helperStaleNote("v0.0.1-old")) {
		t.Fatalf("an older helper is not said to be: %q", st.GetPermissions().GetHint())
	}

	(<-agent).Close()
	waitFor(t, func() bool { d, _ := desk.Current(); return d == desk.Desktop(own) })
	waitFor(t, func() bool {
		st, _ := s.GetDesktopState(ctx2, &inabav1.GetDesktopStateRequest{})
		return strings.Contains(st.GetPermissions().GetHint(), helperUnreachable(errors.New("no pipe")))
	})
}

// A headless desktop started while the helper stood in stays the host's when the helper goes, and gives back, when it
// ends, what the helper stood in for rather than the helper gone.
func TestAHelperGoneLeavesAHeadlessDesktopAlone(t *testing.T) {
	helperRetry = 10 * time.Millisecond
	t.Cleanup(func() { helperRetry = 2 * time.Second })
	s, own := newTest(t, false)
	agent := make(chan net.Conn, 1)
	var dials atomic.Int32
	dial := func() (io.ReadWriteCloser, error) {
		if dials.Add(1) > 1 {
			return nil, errors.New("no pipe")
		}
		host, a := net.Pipe()
		agent <- a
		go func() {
			if _, _, err := desk.ReadHello(a); err == nil {
				_ = desk.WriteHello(a, "v1")
				_ = desk.ServeRemote(a, &fake{}, nil)
			}
		}()
		return host, nil
	}
	ctx, stop := context.WithCancel(s.life)
	followed := make(chan struct{})
	go func() { s.followHelper(ctx, dial); close(followed) }()
	defer func() { stop(); <-followed }()
	waitFor(t, func() bool { d, _ := desk.Current(); _, ok := d.(*desk.Remote); return ok })

	// As holdHeadless does: what it stands in for is the helper.
	xvfb := &fake{}
	s.mu.Lock()
	r, _ := desk.Current()
	s.own = &headless{before: r}
	desk.Register(xvfb)
	s.mu.Unlock()
	t.Cleanup(func() { s.own = nil })

	(<-agent).Close()
	waitFor(t, func() bool { return dials.Load() > 1 })
	if d, _ := desk.Current(); d != desk.Desktop(xvfb) {
		t.Fatalf("the helper gone took the headless desktop's place: %T", d)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.own.before != desk.Desktop(own) {
		t.Fatalf("the headless desktop gives back %T", s.own.before)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it did not happen")
		}
	}
}

// Off Windows there is no helper: turning it on as an old client would is not saved, and asking for it fails.
func TestTheHelperIsWindowsOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("it asks at the machine")
	}
	s, _ := newTest(t, false)
	ctx := rpc.Trusted(context.Background())
	got, err := s.SaveDesktopSettings(ctx, &inabav1.DesktopSettings{DesktopHelper: true})
	if err != nil || got.GetDesktopHelper() || s.settings.DesktopHelper || got.GetHelper().GetState() != inabav1.DesktopHelperState_DESKTOP_HELPER_STATE_UNSPECIFIED {
		t.Fatalf("saved as on off Windows: %v, %v", got, err)
	}
	if _, err := s.RequestDesktopHelper(ctx, &inabav1.RequestDesktopHelperRequest{Action: inabav1.DesktopHelperAction_DESKTOP_HELPER_ACTION_INSTALL}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("asked to install off Windows: %v", err)
	}
}

// A helper that dies soon after it is reached is tried again later and later, so a crash does not put the portal's
// dialog up at the machine every few seconds.
func TestAHelperDyingSoonIsTriedLater(t *testing.T) {
	helperRetry, helperSteady = 10*time.Millisecond, time.Minute
	t.Cleanup(func() { helperRetry, helperSteady = 2*time.Second, 30*time.Second })
	s, _ := newTest(t, false)
	var dials atomic.Int32
	dial := func() (io.ReadWriteCloser, error) {
		dials.Add(1)
		host, a := net.Pipe()
		go func() {
			if _, _, err := desk.ReadHello(a); err == nil {
				_ = desk.WriteHello(a, "v1")
			}
			a.Close()
		}()
		return host, nil
	}
	ctx, stop := context.WithCancel(s.life)
	followed := make(chan struct{})
	go func() { s.followHelper(ctx, dial); close(followed) }()
	time.Sleep(400 * time.Millisecond)
	stop()
	<-followed
	// 10, 20, 40, 80, 160 ms apart: a handful, where 2 s apart it would be dozens.
	if n := dials.Load(); n > 7 {
		t.Fatalf("dialed %d times in 400 ms", n)
	}
}

// A host whose session needs no helper keeps its own desktop, and says nothing of a helper.
func TestAnIdleHelperLeavesTheHostAlone(t *testing.T) {
	helperIdle = 5 * time.Millisecond
	t.Cleanup(func() { helperIdle = 10 * time.Second })
	s, own := newTest(t, false)
	ctx, stop := context.WithCancel(s.life)
	followed := make(chan struct{})
	go func() {
		s.followHelper(ctx, func() (io.ReadWriteCloser, error) { return nil, errHelperIdle })
		close(followed)
	}()
	time.Sleep(50 * time.Millisecond)
	stop()
	<-followed
	if d, _ := desk.Current(); d != desk.Desktop(own) || s.helperNote != "" {
		t.Fatalf("an idle helper changed the host: %v %q", d, s.helperNote)
	}
}

// sharer is a desktop shared only once a person asks, as the portal's is.
type sharer struct {
	fake
	asked atomic.Int32
}

func (f *sharer) Permissions(context.Context) (*inabav1.DesktopPermissions, error) {
	return &inabav1.DesktopPermissions{Hint: "open it in inaba"}, nil
}

func (f *sharer) Share(context.Context) error { f.asked.Add(1); return nil }

// A person driving the desktop asks for it to be shared; an agent's tools never do.
func TestOnlyAPersonAsksToShare(t *testing.T) {
	s, _ := newTest(t, true)
	d := &sharer{}
	desk.Register(d)
	if _, err := s.SetDesktopControl(rpc.Trusted(context.Background()), &inabav1.SetDesktopControlRequest{Control: inabav1.DesktopControl_DESKTOP_CONTROL_USER}); err != nil {
		t.Fatal(err)
	}
	in := &inabav1.SendDesktopInputRequest{Input: &inabav1.DesktopInput{Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 1}}}}
	if _, err := s.SendDesktopInput(rpc.Trusted(context.Background()), in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetDesktopControl(rpc.Trusted(context.Background()), &inabav1.SetDesktopControlRequest{}); err != nil {
		t.Fatal(err)
	}
	if n := d.asked.Load(); n != 1 {
		t.Fatalf("a person asked %d times", n)
	}
	cs := dial(t, s, "t1")
	call(t, cs, "desktop_screenshot", nil)
	call(t, cs, "desktop_left_click", map[string]any{"coordinate": []float64{1, 1}})
	if n := d.asked.Load(); n != 1 {
		t.Fatalf("an agent asked %d times", n-1)
	}
}
