package desktop

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Headless is a desktop of the host's own, for a Linux machine with no screen: a virtual X display (Xvfb), with a
// desktop session in it, which X11 sees and drives as any other. X11, not Wayland: Wayland has no protocol for one
// program to see and drive the others' windows, which is what this is for.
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

// StartHeadless starts a virtual display of width by height and the session in it: a command, run with sh; or, when
// "", the first desktop installed of the usual light ones, or none.
func StartHeadless(width, height int, session string) (*Headless, error) {
	if _, err := exec.LookPath("Xvfb"); err != nil {
		return nil, errors.New("this host has no Xvfb to make a headless display with: install it (apt install xvfb, dnf install xorg-x11-server-Xvfb)")
	}
	// Xvfb picks a free display itself and writes its number down this pipe once it serves.
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	xvfb := exec.Command("Xvfb", "-displayfd", "3", "-screen", "0", fmt.Sprintf("%dx%dx24", width, height), "-nolisten", "tcp")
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
		cmd.Env = append(withoutDisplay(os.Environ()), "DISPLAY="+h.Display)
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
