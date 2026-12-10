package desktop

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/res"
)

// Headless is a desktop of the host's own, for a Linux machine with no screen: a virtual X display (Xvfb), with a
// desktop session in it, which X11 sees and drives as any other. X11, not Wayland: a headless Wayland compositor
// would be one to install (Sway's, which wayland.go drives as it is) or one whose portal asks a person (GNOME's,
// KDE's), where Xvfb is on every machine. A GNOME session started headless by someone else is driven, given a virtual
// monitor, through GNOME's own API when the host opts into it (gnome_direct; internal/desktop/portal).
type Headless struct {
	// Display is the X display it serves, as ":93", and Desktop that display's desktop.
	Display string
	Desktop Desktop
	xvfb    *exec.Cmd
	session *exec.Cmd
	exited  chan struct{}
}

// sessions are the desktops tried, lightest last, when none is named.
var sessions = []string{"startxfce4", "startlxqt", "startlxde", "openbox-session", "icewm-session", "fluxbox", "xfwm4"}

// CanHeadless says why this host cannot run a headless desktop, or nil when it can.
func CanHeadless() error {
	if _, err := exec.LookPath("Xvfb"); err != nil {
		return errors.New("this host has no Xvfb to make a headless display with: install it (apt install xvfb, dnf install xorg-x11-server-Xvfb)")
	}
	return nil
}

// firstDisplay is where a free display is looked for from, as xvfb-run does: above those a machine's own screens take.
var firstDisplay = 99

// sessionMark is set in the session's environment, so what it started is told from the programs others started on its
// display (InUse).
const sessionMark = "INABA_HEADLESS_SESSION"

// StartHeadless starts a virtual display of width by height and the session in it: a command, run with sh; or, when
// "", the first desktop installed of the usual light ones, or none. display, as ":93", asks for that display, so one
// made again is where the programs given its DISPLAY before look; "" or one taken takes the first free one that is not
// in avoid, the displays held for others whose programs may still look there.
func StartHeadless(display string, avoid []string, width, height int, session string) (*Headless, error) {
	if err := CanHeadless(); err != nil {
		return nil, err
	}
	if display != "" {
		if h, err := startHeadless(display, width, height, session); err == nil {
			return h, nil
		}
	}
	var err error
	for n, tries := firstDisplay, 0; n < firstDisplay+1000 && tries < 10; n++ {
		d := ":" + strconv.Itoa(n)
		// Xvfb's lock file, which xvfb-run looks for too: a display with one is taken.
		if _, locked := os.Stat(fmt.Sprintf("/tmp/.X%d-lock", n)); d == display || slices.Contains(avoid, d) || locked == nil {
			continue
		}
		var h *Headless
		// One taken meanwhile, or by a server that keeps no lock file, fails: the next is tried, a few times.
		if h, err = startHeadless(d, width, height, session); err == nil {
			return h, nil
		}
		tries++
	}
	return nil, cmp.Or(err, errors.New("no free X display to start a headless one on"))
}

func startHeadless(display string, width, height int, session string) (*Headless, error) {
	// Xvfb writes the display's number down this pipe once it serves.
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	xvfb := exec.Command("Xvfb", display, "-displayfd", "3", "-screen", "0", fmt.Sprintf("%dx%dx24", width, height), "-nolisten", "tcp")
	xvfb.ExtraFiles = []*os.File{w}
	var stderr strings.Builder
	xvfb.Stderr = &stderr
	if err := xvfb.Start(); err != nil {
		w.Close()
		return nil, err
	}
	w.Close()
	h := &Headless{xvfb: xvfb, exited: make(chan struct{})}
	go func() { _ = xvfb.Wait(); close(h.exited) }()
	number := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(r).ReadString('\n')
		number <- strings.TrimSpace(line)
	}()
	select {
	case n := <-number:
		if n == "" {
			<-h.exited
			return nil, errors.New("Xvfb did not start: " + strings.TrimSpace(stderr.String()))
		}
		h.Display = ":" + n
		h.Desktop = X11(h.Display)
	case <-time.After(15 * time.Second):
		h.Stop()
		return nil, errors.New("Xvfb did not start within 15 seconds")
	}
	if session == "" {
		for _, s := range sessions {
			if _, err := exec.LookPath(s); err == nil {
				session = s
				break
			}
		}
	}
	if session != "" {
		cmd := exec.Command("sh", "-c", session)
		// A desktop wants a session bus of its own, which a server's service has none of.
		if bus, err := exec.LookPath("dbus-run-session"); err == nil {
			cmd = exec.Command(bus, "--", "sh", "-c", session)
		}
		cmd.Env = append(withoutDisplay(os.Environ()), "DISPLAY="+h.Display, sessionMark+"=1")
		// Its own process group, so stopping takes down all it started.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			h.Stop()
			return nil, fmt.Errorf("could not start the desktop session: %w", err)
		}
		h.session = cmd
		go func() { _ = cmd.Wait() }()
	}
	return h, nil
}

// Stop ends the session and the display.
func (h *Headless) Stop() {
	if h.session != nil {
		_ = syscall.Kill(-h.session.Process.Pid, syscall.SIGTERM)
		time.AfterFunc(3*time.Second, func() { _ = syscall.Kill(-h.session.Process.Pid, syscall.SIGKILL) })
	}
	_ = h.xvfb.Process.Signal(syscall.SIGTERM)
	select {
	case <-h.exited:
	case <-time.After(3 * time.Second):
		_ = h.xvfb.Process.Kill()
		<-h.exited
	}
}

// InUse is whether a program other than the session's and this process's is connected to the display: one started
// with its DISPLAY by a shell or an agent, which stopping the display would kill. Not knowing, it says yes.
func (h *Headless) InUse() bool {
	c, err := xgb.NewConnDisplay(h.Display)
	if err != nil {
		return true
	}
	defer c.Close()
	if res.Init(c) != nil {
		return true
	}
	clients, err := res.QueryClients(c).Reply()
	if err != nil {
		return true
	}
	specs := make([]res.ClientIdSpec, len(clients.Clients))
	for i, cl := range clients.Clients {
		specs[i] = res.ClientIdSpec{Client: cl.ResourceBase, Mask: res.ClientIdMaskLocalClientPID}
	}
	r, err := res.QueryClientIds(c, uint32(len(specs)), specs).Reply()
	if err != nil {
		return true
	}
	for _, id := range r.Ids {
		if len(id.Value) == 0 {
			return true
		}
		pid := int(id.Value[0])
		if pid == os.Getpid() || pid == h.xvfb.Process.Pid {
			continue
		}
		env, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
		if err != nil || !slices.Contains(strings.Split(string(env), "\x00"), sessionMark+"=1") {
			return true
		}
	}
	return false
}

// withoutDisplay is env without the display it names, which the session's replaces.
func withoutDisplay(env []string) []string {
	out := env[:0:0]
	for _, e := range env {
		if !strings.HasPrefix(e, "DISPLAY=") && !strings.HasPrefix(e, "WAYLAND_DISPLAY=") {
			out = append(out, e)
		}
	}
	return out
}
