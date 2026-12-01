package browser

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/go-rod/rod/lib/launcher"
)

// macApps are rod's macOS browsers, as their path inside an Applications folder.
var macApps = []string{
	"Google Chrome.app/Contents/MacOS/Google Chrome",
	"Chromium.app/Contents/MacOS/Chromium",
	"Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
	"Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
}

// LookPath is the browser the host runs when none is set: rod's lookup, then on macOS the same
// browsers in the user's own ~/Applications, where an app installed without an administrator
// goes and rod does not look. The Mac app asks it too, so it says what the host will find.
func LookPath() (string, bool) {
	if bin, ok := launcher.LookPath(); ok {
		return bin, true
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	return inUserApps(runtime.GOOS, home)
}

func inUserApps(goos, home string) (string, bool) {
	if goos != "darwin" {
		return "", false
	}
	for _, app := range macApps {
		if bin, err := exec.LookPath(filepath.Join(home, "Applications", app)); err == nil {
			return bin, true
		}
	}
	return "", false
}
