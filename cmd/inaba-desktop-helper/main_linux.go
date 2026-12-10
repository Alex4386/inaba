//go:build linux && !android && (amd64 || arm64)

// inaba-desktop-helper, on Linux, serves a Wayland session that shares its screen only through its portal (GNOME, KDE,
// COSMIC) to the inaba host that started it, as the user: internal/desktop/portal over the wire of internal/desktop's
// pipe.go, frames from PipeWire, which it loads at run time (internal/desktophelper/pipewire). It is apart from the
// host because loading a C library links it to the system's C library, which the host, one static binary, is not.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	desk "github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/desktop/portal"
	"github.com/Alex4386/inaba/internal/desktophelper"
	"github.com/Alex4386/inaba/internal/desktophelper/pipewire"
	"github.com/Alex4386/inaba/internal/version"
)

const usage = `inaba-desktop-helper serves a GNOME, KDE or COSMIC Wayland session's desktop to the inaba host,
which starts it when the desktop module is on; it is not run by hand.

  inaba-desktop-helper --version
  inaba-desktop-helper serve [--grant FILE] [--mutter] [--virtual WxH]   (the host's end of the wire on fd 3)
`

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return desktophelper.ExitUsage
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	grant := f.String("grant", "", "the file the person at the machine's answer is kept in")
	mutter := f.Bool("mutter", false, "share through GNOME's own API, without the system's dialog")
	virtual := f.String("virtual", "1920x1080", "the size of the monitor made for a GNOME session with none")
	if err := f.Parse(args[1:]); err != nil || f.NArg() > 0 {
		return desktophelper.ExitUsage
	}
	switch args[0] {
	case "--version", "version":
		fmt.Println(desktophelper.Name, version.String())
		return desktophelper.ExitOK
	case "serve":
	default:
		fmt.Fprint(os.Stderr, usage)
		return desktophelper.ExitUsage
	}
	// What a library prints goes to the host's log, never onto the wire.
	_ = unix.Dup2(2, 1)
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	wire, err := net.FileConn(os.NewFile(3, "wire"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "serve takes the host's end of the wire on fd 3:", err)
		return desktophelper.ExitUsage
	}
	w, h := 1920, 1080
	if a, b, ok := strings.Cut(*virtual, "x"); ok {
		w, _ = strconv.Atoi(a)
		h, _ = strconv.Atoi(b)
	}
	if !*mutter {
		nameApp()
	}
	d := portal.New(portal.Options{Grant: *grant, Mutter: *mutter, VirtualWidth: w, VirtualHeight: h, Stream: pipewire.Stream})
	// The host's hello first, as on Windows; then the wire is served until the host closes it, or dies, which ends it
	// as well: the helper outlives no host.
	if _, _, err := desk.ReadHello(wire); err != nil {
		return desktophelper.ExitFailed
	}
	if err := desk.WriteHello(wire, version.String()); err != nil {
		return desktophelper.ExitFailed
	}
	if err := desk.ServeRemote(wire, d, nil); err != nil {
		slog.Warn("the wire to the host broke", "err", err)
	}
	return desktophelper.ExitOK
}

// nameApp puts inaba's .desktop file where the portal looks for the app it is told of (portal.AppID), so its dialog
// names inaba, once: hidden from menus, it only names.
func nameApp() {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		dir = filepath.Join(home, ".local", "share")
	}
	p := filepath.Join(dir, "applications", portal.AppID+".desktop")
	if _, err := os.Stat(p); err == nil {
		return
	}
	exec := "inaba"
	if self, err := os.Executable(); err == nil {
		exec = filepath.Join(filepath.Dir(self), "inaba")
	}
	if strings.ContainsAny(exec, " \t\"\\") {
		exec = strconv.Quote(exec)
	}
	entry := "[Desktop Entry]\nType=Application\nName=inaba\nComment=Shares this desktop with inaba\nExec=" + exec + "\nNoDisplay=true\n"
	if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
		_ = os.WriteFile(p, []byte(entry), 0o644)
	}
}
