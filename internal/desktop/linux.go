//go:build linux

package desktop

import (
	"os"
	"path/filepath"
	"strings"
)

// The session's desktop on Linux: its Wayland compositor's when it has one, else the X display's. XWayland, there in a
// Wayland session too, is not taken for it: it sees only the session's X programs.
func init() {
	switch {
	case waylandSocket() != "":
		Register(&wayland{})
	case os.Getenv("DISPLAY") != "":
		Register(&x11{})
	case os.Getenv("XDG_RUNTIME_DIR") != "":
		// The user has a runtime folder but no session in it yet (the host started before they signed in): the
		// Wayland session they sign in to is found then.
		Register(&wayland{})
	}
}

// waylandSocket is the Wayland compositor's socket: WAYLAND_DISPLAY's (a path, or a name in XDG_RUNTIME_DIR), or, when
// that names none (the host was started apart from the session, or the session was started again as wayland-1), the
// first in XDG_RUNTIME_DIR. "" when there is none. /run/user/<uid> is never guessed: a host run as another user, or as
// root, has no business with this user's session.
func waylandSocket() string {
	name, dir := os.Getenv("WAYLAND_DISPLAY"), os.Getenv("XDG_RUNTIME_DIR")
	if filepath.IsAbs(name) {
		return name
	}
	if dir == "" {
		return ""
	}
	if name != "" && isSocket(filepath.Join(dir, name)) {
		return filepath.Join(dir, name)
	}
	found, _ := filepath.Glob(filepath.Join(dir, "wayland-*"))
	for _, p := range found {
		if !strings.HasSuffix(p, ".lock") && isSocket(p) {
			return p
		}
	}
	return ""
}

func isSocket(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode()&os.ModeSocket != 0
}
