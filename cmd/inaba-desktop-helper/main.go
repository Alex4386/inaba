//go:build windows

// inaba-desktop-helper serves the console's desktop to the inaba host as SYSTEM, so the host sees
// and drives Windows' secure screens and windows run as administrator; see internal/desktophelper.
package main

import (
	"os"

	"golang.org/x/sys/windows"

	"github.com/Alex4386/inaba/internal/desktophelper"
)

func main() {
	// Run as SYSTEM: libraries load from System32 alone, never from beside the program or the
	// working folder.
	if err := windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32); err != nil {
		os.Exit(desktophelper.ExitFailed)
	}
	os.Exit(desktophelper.Main(os.Args[1:]))
}
