//go:build linux && !android

package portal

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
)

// fakePortal is xdg-desktop-portal's RemoteDesktop and ScreenCast as the helper uses them, answering Start as the test
// says, and the screen a PipeWire node of the test's.
type fakePortal struct {
	c    *dbus.Conn
	node uint32
	// at and size are the stream's place and size in points, which the portal says.
	at, size [2]int32
	// answers are the person at the machine's answers to Start: 0 shares, 1 refuses.
	answers chan uint32

	mu       sync.Mutex
	calls    []string
	tokens   []string
	sessions []dbus.ObjectPath
	turn     int
}

func (p *fakePortal) note(call string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, call)
}

func (p *fakePortal) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.calls...)
}

// respond answers a request on its path, as the portal does once the method has returned.
func (p *fakePortal) respond(sender dbus.Sender, opts map[string]dbus.Variant, code uint32, results map[string]dbus.Variant) dbus.ObjectPath {
	tok, _ := opts["handle_token"].Value().(string)
	path := requestPath(string(sender), tok)
	go func() {
		time.Sleep(20 * time.Millisecond)
		_ = p.c.Emit(path, "org.freedesktop.portal.Request.Response", code, results)
	}()
	return path
}

// point is a (ii), as the portal sends a stream's place and size.
type point struct{ X, Y int32 }

type remoteDesktop struct{ *fakePortal }

func (r remoteDesktop) CreateSession(sender dbus.Sender, opts map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	r.note("CreateSession")
	tok, _ := opts["session_handle_token"].Value().(string)
	sess := dbus.ObjectPath("/org/freedesktop/portal/desktop/session/" + strings.ReplaceAll(strings.TrimPrefix(string(sender), ":"), ".", "_") + "/" + tok)
	r.mu.Lock()
	r.sessions = append(r.sessions, sess)
	r.mu.Unlock()
	return r.respond(sender, opts, 0, map[string]dbus.Variant{"session_handle": dbus.MakeVariant(string(sess))}), nil
}

func (r remoteDesktop) SelectDevices(sender dbus.Sender, _ dbus.ObjectPath, opts map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	tok, _ := opts["restore_token"].Value().(string)
	r.mu.Lock()
	r.tokens = append(r.tokens, tok)
	r.mu.Unlock()
	r.note("SelectDevices")
	return r.respond(sender, opts, 0, map[string]dbus.Variant{}), nil
}

func (r remoteDesktop) Start(sender dbus.Sender, _ dbus.ObjectPath, _ string, opts map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	r.note("Start")
	tok, _ := opts["handle_token"].Value().(string)
	path := requestPath(string(sender), tok)
	go func() {
		// The dialog, answered when the test says.
		code := <-r.answers
		r.mu.Lock()
		r.turn++
		next := fmt.Sprintf("token-%d", r.turn)
		r.mu.Unlock()
		streams := []struct {
			Node  uint32
			Props map[string]dbus.Variant
		}{{r.node, map[string]dbus.Variant{"position": dbus.MakeVariant(point{r.at[0], r.at[1]}), "size": dbus.MakeVariant(point{r.size[0], r.size[1]})}}}
		_ = r.c.Emit(path, "org.freedesktop.portal.Request.Response", code, map[string]dbus.Variant{
			"devices": dbus.MakeVariant(uint32(3)), "streams": dbus.MakeVariant(streams), "restore_token": dbus.MakeVariant(next)})
	}()
	return path, nil
}

func (r remoteDesktop) NotifyPointerMotionAbsolute(_ dbus.ObjectPath, _ map[string]dbus.Variant, node uint32, x, y float64) *dbus.Error {
	r.note(fmt.Sprintf("motion %d %g %g", node, x, y))
	return nil
}

func (r remoteDesktop) NotifyPointerButton(_ dbus.ObjectPath, _ map[string]dbus.Variant, button int32, state uint32) *dbus.Error {
	r.note(fmt.Sprintf("button %#x %d", button, state))
	return nil
}

func (r remoteDesktop) NotifyPointerAxisDiscrete(_ dbus.ObjectPath, _ map[string]dbus.Variant, axis uint32, steps int32) *dbus.Error {
	r.note(fmt.Sprintf("axis %d %d", axis, steps))
	return nil
}

func (r remoteDesktop) NotifyKeyboardKeysym(_ dbus.ObjectPath, _ map[string]dbus.Variant, sym int32, state uint32) *dbus.Error {
	r.note(fmt.Sprintf("key %#x %d", sym, state))
	return nil
}

type screenCast struct{ *fakePortal }

func (s screenCast) SelectSources(sender dbus.Sender, _ dbus.ObjectPath, opts map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	s.note("SelectSources")
	return s.respond(sender, opts, 0, map[string]dbus.Variant{}), nil
}

// OpenPipeWireRemote hands over a connection to the user's PipeWire, as the portal does (its own being restricted to
// the streams shared).
func (s screenCast) OpenPipeWireRemote(dbus.ObjectPath, map[string]dbus.Variant) (dbus.UnixFD, *dbus.Error) {
	s.note("OpenPipeWireRemote")
	c, err := net.Dial("unix", filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "pipewire-0"))
	if err != nil {
		return 0, dbus.MakeFailedError(err)
	}
	f, _ := c.(*net.UnixConn).File()
	c.Close()
	return dbus.UnixFD(f.Fd()), nil
}

type registry struct{ *fakePortal }

func (r registry) Register(app string, _ map[string]dbus.Variant) *dbus.Error {
	r.note("Register " + app)
	return nil
}

type properties struct{}

func (properties) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	switch name {
	case "AvailableDeviceTypes":
		return dbus.MakeVariant(uint32(3)), nil
	case "AvailableCursorModes":
		return dbus.MakeVariant(uint32(1 | 2 | 4)), nil
	}
	return dbus.Variant{}, dbus.MakeFailedError(fmt.Errorf("no property %s", name))
}

// need is a program a test needs: missing, it skips, or fails when INABA_WANT_PORTAL says the run has them all.
func need(t *testing.T, programs ...string) {
	t.Helper()
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			if os.Getenv("INABA_WANT_PORTAL") != "" {
				t.Fatalf("no %s, which this run wants", p)
			}
			t.Skipf("no %s (go test with INABA_DESKTOP_CONTAINERS=1 runs this in a container that has it)", p)
		}
	}
}

// daemon starts a program of the session's, stopped with the test.
func daemon(t *testing.T, dir, name string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(name, args...)
	log, _ := os.Create(filepath.Join(dir, filepath.Base(name)+".log"))
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			b, _ := os.ReadFile(log.Name())
			t.Logf("%s's log:\n%s", name, b)
		}
	})
	return cmd
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen", what)
		}
	}
}

// helperBinary is inaba-desktop-helper: INABA_HELPER's, or built here.
func helperBinary(t *testing.T) string {
	if p := os.Getenv("INABA_HELPER"); p != "" {
		return p
	}
	need(t, "go")
	p := filepath.Join(t.TempDir(), "inaba-desktop-helper")
	build := exec.Command("go", "build", "-o", p, "../../../cmd/inaba-desktop-helper")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the helper: %v: %s", err, out)
	}
	return p
}

// The helper, as the host runs it, over a fake portal and a real PipeWire, Sway giving the session's outputs: nothing
// is asked until a person shares; the frames come in shared memory; input goes in the stream's points; the grant is
// kept, and dropped once sharing is stopped at the machine.
func TestTheHelperSharesThroughThePortal(t *testing.T) {
	need(t, "dbus-daemon", "pipewire", "wireplumber", "gst-launch-1.0", "pw-dump", "sway")
	helper := helperBinary(t)
	dir := startSession(t)
	// Two 1280x720 displays at scale 2, 640x360 points each, side by side; the second is shared.
	conf := filepath.Join(dir, "sway.conf")
	os.WriteFile(conf, []byte("output HEADLESS-1 resolution 1280x720 position 0 0 scale 2\noutput HEADLESS-2 resolution 1280x720 position 640 0 scale 2\n"), 0o600)
	t.Setenv("WLR_BACKENDS", "headless")
	t.Setenv("WLR_RENDERER", "pixman")
	t.Setenv("WLR_LIBINPUT_NO_DEVICES", "1")
	t.Setenv("WLR_HEADLESS_OUTPUTS", "2")
	daemon(t, dir, "sway", "-c", conf)
	eventually(t, "Sway", func() bool { m, _ := filepath.Glob(filepath.Join(dir, "wayland-*.lock")); return len(m) > 0 })
	TheHelperSharesThroughThePortal(t, helper, dir)
}

// startSession starts a session's bus and PipeWire in a runtime folder of the test's own.
func startSession(t *testing.T) string {
	dir, err := os.MkdirTemp("", "inaba-portal")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	os.Chmod(dir, 0o700)
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("XDG_CURRENT_DESKTOP", "GNOME")
	bus := "unix:path=" + filepath.Join(dir, "bus")
	daemon(t, dir, "dbus-daemon", "--session", "--nofork", "--address="+bus)
	eventually(t, "the session bus", func() bool { _, err := os.Stat(filepath.Join(dir, "bus")); return err == nil })
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", bus)
	daemon(t, dir, "pipewire")
	eventually(t, "PipeWire", func() bool { _, err := os.Stat(filepath.Join(dir, "pipewire-0")); return err == nil })
	daemon(t, dir, "wireplumber")
	return dir
}

// startHelper runs the helper with args as helper_linux.go does, its end of the wire on fd 3: the Remote it serves, and
// what tells it ended.
func startHelper(t *testing.T, helper string, args ...string) (*desk.Remote, net.Conn, <-chan error) {
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	ours, theirs := os.NewFile(uintptr(pair[0]), "host"), os.NewFile(uintptr(pair[1]), "wire")
	cmd := exec.Command(helper, append([]string{"serve"}, args...)...)
	cmd.ExtraFiles = []*os.File{theirs}
	cmd.Stderr = &logWriter{t: t}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	theirs.Close()
	conn, _ := net.FileConn(ours)
	ours.Close()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		conn.Close()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
		}
	})
	r, build, _, err := desk.DialRemote(conn, "test")
	if err != nil || build == "" {
		t.Fatalf("dial: %q %v", build, err)
	}
	return r, conn, exited
}

func TheHelperSharesThroughThePortal(t *testing.T, helper, dir string) {
	daemon(t, dir, "gst-launch-1.0", "-q", "videotestsrc", "pattern=red", "is-live=true", "!",
		"video/x-raw,format=BGRx,width=640,height=360,framerate=30/1", "!",
		"pipewiresink", "mode=provide", "stream-properties=p,media.class=Video/Source,node.name=inaba-test-screen")
	var node uint32
	eventually(t, "the screen's node", func() bool {
		out, _ := exec.Command("pw-dump").Output()
		var objs []struct {
			ID   uint32 `json:"id"`
			Info struct {
				Props map[string]any `json:"props"`
			} `json:"info"`
		}
		_ = json.Unmarshal(out, &objs)
		for _, o := range objs {
			if o.Info.Props["node.name"] == "inaba-test-screen" {
				node = o.ID
				return true
			}
		}
		return false
	})

	c, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p := &fakePortal{c: c, node: node, at: [2]int32{640, 0}, size: [2]int32{640, 360}, answers: make(chan uint32, 4)}
	for iface, v := range map[string]any{ifRemote: remoteDesktop{p}, ifCast: screenCast{p}, "org.freedesktop.host.portal.Registry": registry{p}, "org.freedesktop.DBus.Properties": properties{}} {
		if err := c.Export(v, portalPath, iface); err != nil {
			t.Fatal(err)
		}
	}
	if reply, err := c.RequestName(portalName, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("the fake portal's name: %v %v", reply, err)
	}

	grant := filepath.Join(dir, "grant")
	r, conn, exited := startHelper(t, helper, "--grant", grant)
	ctx := context.Background()

	// Nothing asked yet: the displays are Sway's outputs, the hint says what to do, and an agent's calls fail so.
	ds, err := r.Displays(ctx)
	// By name: the outputs come in the order Sway announced them, which is not the configuration's.
	i := slices.IndexFunc(ds, func(d *inabav1.DesktopDisplay) bool { return d.Name == "HEADLESS-2" })
	if err != nil || len(ds) != 2 || i < 0 || ds[i].Width != 1280 || ds[i].Scale != 2 || ds[i].X != 1280 {
		t.Fatalf("displays: %v %v", ds, err)
	}
	display := ds[i].Id
	if perm, err := r.Permissions(ctx); err != nil || !strings.Contains(perm.Hint, "open it in inaba, and GNOME asks") {
		t.Fatalf("permissions: %v %v", perm, err)
	}
	if _, err := r.Screenshot(ctx, &inabav1.DesktopScreenshot{DisplayId: display}); err == nil || !strings.Contains(err.Error(), "shared at the machine first") {
		t.Fatalf("an agent's screenshot: %v", err)
	}
	if got := p.seen(); len(got) != 0 {
		t.Fatalf("the portal was called before anyone shared: %v", got)
	}

	// A person shares: the portal asks; meanwhile the hint says so.
	if err := r.Share(ctx); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the dialog", func() bool { return strings.Contains(strings.Join(p.seen(), ","), "Start") })
	if perm, _ := r.Permissions(ctx); !strings.Contains(perm.Hint, "Waiting at the machine: GNOME asks") {
		t.Fatalf("while asking: %v", perm)
	}
	if got := p.seen(); got[0] != "Register "+AppID {
		t.Fatalf("not named to the portal first: %v", got)
	}
	p.answers <- 0
	frames := make(chan *desk.Frame, 1)
	capture, stop := context.WithCancel(ctx)
	captured := make(chan error, 1)
	go func() {
		captured <- r.Capture(capture, &inabav1.DesktopCaptureStart{DisplayId: display, ShowCursor: true}, func(f *desk.Frame) {
			if f.Data == nil {
				return
			}
			select {
			case frames <- &desk.Frame{Width: f.Width, Height: f.Height, Data: append([]byte(nil), f.Data[:4]...)}:
			default:
			}
		})
	}()
	select {
	case f := <-frames:
		if f.Width != 640 || f.Height != 360 || f.Data[2] < 0xf0 || f.Data[0] > 0x10 {
			t.Fatalf("frame %dx%d %v", f.Width, f.Height, f.Data)
		}
	case err := <-captured:
		t.Fatalf("capture: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("no frame came")
	}
	stop()
	<-captured
	if perm, _ := r.Permissions(ctx); perm.Capture != inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED {
		t.Fatalf("shared: %v", perm)
	}
	if g := loadGrant(grant); g.Token != "token-1" {
		t.Fatalf("grant: %+v", g)
	}
	// 1000,500 in the display's pixels is 500,250 in its points.
	if err := r.Input(ctx, &inabav1.DesktopInput{DisplayId: display, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: 1000, Y: 500}}}); err != nil {
		t.Fatal(err)
	}
	want := []string{fmt.Sprintf("motion %d 500 250", node), "button 0x110 1", "button 0x110 0"}
	if got := p.seen(); strings.Join(got[len(got)-3:], ",") != strings.Join(want, ",") {
		t.Fatalf("input %v", got)
	}

	// Stopped from the machine: the grant goes, and the next share asks with no token.
	p.mu.Lock()
	sess := p.sessions[len(p.sessions)-1]
	p.mu.Unlock()
	_ = c.Emit(sess, "org.freedesktop.portal.Session.Closed", map[string]dbus.Variant{})
	// Its token goes; when it stopped stays, as a refusal's does, so opening it again waits a while to ask (askAgain).
	eventually(t, "the grant dropped", func() bool { g := loadGrant(grant); return g.Token == "" && !g.RefusedAt.IsZero() })
	if perm, _ := r.Permissions(ctx); !strings.Contains(perm.Hint, "stopped at the machine") {
		t.Fatalf("stopped: %v", perm)
	}
	// A viewer still open tries again: the stop holds a while, and nothing is asked at the machine.
	asked := len(p.seen())
	if err := r.Share(ctx); err == nil || !strings.Contains(err.Error(), "stopped at the machine") {
		t.Fatalf("shared again at once after a stop: %v", err)
	}
	if got := p.seen(); len(got) != asked {
		t.Fatalf("the portal was called again: %v", got[asked:])
	}

	// That while over, as for a helper started after it: the next share asks with no token.
	conn.Close()
	<-exited
	if err := os.WriteFile(grant, []byte(fmt.Sprintf(`{"refused_at":%q}`, time.Now().Add(-2*askAgain).Format(time.RFC3339Nano))), 0o600); err != nil {
		t.Fatal(err)
	}
	r, conn, exited = startHelper(t, helper, "--grant", grant)
	// Refused this time: kept, and not asked again at once.
	if err := r.Share(ctx); err != nil {
		t.Fatal(err)
	}
	p.answers <- 1
	eventually(t, "the refusal", func() bool { perm, _ := r.Permissions(ctx); return strings.Contains(perm.Hint, "refused") })
	if err := r.Share(ctx); err == nil {
		t.Fatal("asked again at once after a refusal")
	}
	p.mu.Lock()
	tokens := append([]string(nil), p.tokens...)
	p.mu.Unlock()
	if len(tokens) != 2 || tokens[1] != "" {
		t.Fatalf("tokens sent: %q", tokens)
	}
	if g := loadGrant(grant); g.RefusedAt.IsZero() {
		t.Fatalf("refusal not kept: %+v", g)
	}

	// The host gone, the helper ends.
	conn.Close()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the helper outlived its wire")
	}
}

type logWriter struct{ t *testing.T }

func (w *logWriter) Write(b []byte) (int, error) {
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		w.t.Log("helper: " + sc.Text())
	}
	return len(b), nil
}

// GNOME's own API, against a real Mutter run headless: shared with no one asked, frames and the pointer apart from
// it, input moving the pointer; and a session with no monitor given a virtual one.
func TestTheHelperSharesGNOMEDirectly(t *testing.T) {
	need(t, "dbus-daemon", "pipewire", "wireplumber", "mutter")
	helper := helperBinary(t)
	for _, c := range []struct {
		name    string
		monitor []string
		w, h    uint32
		// pointer: GNOME sends a virtual monitor's pointer image only once its shape changes.
		pointer bool
	}{
		{"with a monitor", []string{"--virtual-monitor", "1280x720"}, 1280, 720, true},
		{"with none", nil, 800, 600, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := startSession(t)
			daemon(t, dir, "mutter", append([]string{"--headless", "--wayland", "--no-x11"}, c.monitor...)...)
			eventually(t, "Mutter", func() bool {
				var names []string
				bus, err := dbus.ConnectSessionBus()
				if err != nil {
					return false
				}
				defer bus.Close()
				_ = bus.BusObject().Call("org.freedesktop.DBus.ListNames", 0).Store(&names)
				m, _ := filepath.Glob(filepath.Join(dir, "wayland-*.lock"))
				return len(m) > 0 && strings.Contains(strings.Join(names, " "), mutterRemote)
			})
			r, _, _ := startHelper(t, helper, "--mutter", "--virtual", "800x600")
			ctx := context.Background()
			if perm, err := r.Permissions(ctx); err != nil || perm.Capture != inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED {
				t.Fatalf("permissions: %v %v", perm, err)
			}
			var ds []*inabav1.DesktopDisplay
			eventually(t, "a display", func() bool {
				ds, _ = r.Displays(ctx)
				return len(ds) == 1 && ds[0].Width == c.w && ds[0].Height == c.h
			})
			display := ds[0].Id
			if err := r.Input(ctx, &inabav1.DesktopInput{DisplayId: display, Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 100, Y: 200}}}); err != nil {
				t.Fatal(err)
			}
			got := make(chan *desk.Frame, 64)
			capture, stop := context.WithCancel(ctx)
			defer stop()
			go func() {
				_ = r.Capture(capture, &inabav1.DesktopCaptureStart{DisplayId: display, CursorApart: true, ShowCursor: true}, func(f *desk.Frame) {
					select {
					case got <- &desk.Frame{Width: f.Width, Height: f.Height, Cursor: f.Cursor, Data: f.Data[:min(4, len(f.Data))]}:
					default:
					}
				})
			}()
			picture, pointer := false, !c.pointer
			deadline := time.After(15 * time.Second)
			for !picture || !pointer {
				// The pointer is moved again now and then, so the stream says where it is.
				_ = r.Input(ctx, &inabav1.DesktopInput{DisplayId: display, Event: &inabav1.DesktopInput_Move{Move: &inabav1.DesktopMove{X: 100, Y: 200}}})
				select {
				case f := <-got:
					if len(f.Data) > 0 && uint32(f.Width) == c.w {
						picture = true
					}
					if cur := f.Cursor; cur != nil && cur.Visible && cur.X > 95 && cur.X < 105 && cur.Y > 195 && cur.Y < 205 {
						pointer = true
					}
				case <-deadline:
					t.Fatalf("picture %v, pointer %v", picture, pointer)
				}
			}
		})
	}
}
