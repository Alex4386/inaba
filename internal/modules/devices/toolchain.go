package devices

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// The hub is pinned: its HTTP and WebSocket API is its own, undocumented, and changes between versions.
	hubPackage = "expo-device-hub"
	hubVersion = "0.26.1"
	// agent-device drives the devices for threads' agents; its CLI flags are the launcher's.
	agentPackage = "agent-device"
	agentVersion = "0.21.41"
	// A first install downloads the hub and its dependencies.
	installTimeout = 10 * time.Minute
)

// tool is a pinned npm package the module installs, and its program within it.
type tool struct {
	name, version string
	entry         []string
}

var (
	hubTool   = tool{hubPackage, hubVersion, []string{"dist", "server", "cli.mjs"}}
	agentTool = tool{agentPackage, agentVersion, []string{"bin", "agent-device.mjs"}}
)

// One install at a time on the host, so two never write the same folder.
var installMu sync.Mutex

// toolDir is where the pinned hub is installed.
func toolDir(base string) string { return hubTool.dir(base) }

// hubEntry is the hub's command-line program in an install.
func hubEntry(dir string) string { return hubTool.entryIn(dir) }

func installed(dir string) bool { return hubTool.installed(dir) }

// install puts the pinned hub under base, if it is not there yet, and returns its entry.
func install(ctx context.Context, base string) (string, error) { return hubTool.install(ctx, base) }

func (t tool) dir(base string) string { return filepath.Join(base, "tools", t.name, t.version) }

func (t tool) entryIn(dir string) string {
	return filepath.Join(append([]string{dir, "node_modules", t.name}, t.entry...)...)
}

// installed reports whether dir holds a whole install: npm writes the entry before it has
// finished, so only the sentinel written after it proves one.
func (t tool) installed(dir string) bool {
	sentinel, err := os.ReadFile(filepath.Join(dir, ".install-complete"))
	if err != nil || strings.TrimSpace(string(sentinel)) != t.version {
		return false
	}
	_, err = os.Stat(t.entryIn(dir))
	return err == nil
}

// install puts the package under base, if it is not there yet, and returns its entry. It
// installs into a staging folder and moves that into place only once it is whole.
func (t tool) install(ctx context.Context, base string) (string, error) {
	installMu.Lock()
	defer installMu.Unlock()
	dir := t.dir(base)
	if t.installed(dir) {
		return t.entryIn(dir), nil
	}
	fail := func(step string, err error) error {
		return fmt.Errorf("installing %s failed while %s: %w", t.name, step, err)
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", fail("removing an incomplete install", err)
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fail("preparing the install folder", err)
	}
	staging, err := os.MkdirTemp(parent, ".staging-")
	if err != nil {
		return "", fail("preparing the install folder", err)
	}
	defer os.RemoveAll(staging)
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "npm", "install", "--prefix", staging, "--no-fund", "--no-audit", t.name+"@"+t.version)
	// Its output is dropped: npm can print the registry's credentials.
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		switch {
		case ctx.Err() != nil:
			return "", fail("running npm install", errors.New("it took longer than 10 minutes"))
		case errors.As(err, &exit):
			return "", fmt.Errorf("installing %s failed while running npm install (exit code %d)", t.name, exit.ExitCode())
		default:
			return "", fail("running npm install", errors.New("npm could not be started"))
		}
	}
	if _, err := os.Stat(t.entryIn(staging)); err != nil {
		return "", fail("checking the installed program", errors.New("npm did not install it"))
	}
	if err := os.WriteFile(filepath.Join(staging, ".install-complete"), []byte(t.version+"\n"), 0o644); err != nil {
		return "", fail("recording the finished install", err)
	}
	if err := os.Rename(staging, dir); err != nil && !t.installed(dir) {
		return "", fail("moving the install into place", err)
	}
	return t.entryIn(dir), nil
}
