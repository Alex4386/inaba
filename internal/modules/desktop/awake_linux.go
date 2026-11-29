package desktop

import (
	"os/exec"
	"syscall"
)

// systemAwake takes logind's idle inhibitor for as long as it is held, which also holds off
// suspending on idle; blocking sleep outright needs polkit, which a service is not given.
// shortcut: desktops that lock on their own idle timer (GNOME's, for one) may not honour logind's
// idle inhibitor; ask their session manager too if a Linux desktop provider ever lands.
func systemAwake() (func(), error) {
	cmd := exec.Command("systemd-inhibit", "--what=idle", "--who=inaba", "--why=Keeping the desktop awake", "--mode=block", "sleep", "infinity")
	// Ended with the host should it die.
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	return holdWith(cmd)
}
