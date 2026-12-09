package devices

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Alex4386/inaba/internal/proc"
)

const (
	// How long a new hub gets to answer and to print its token.
	hubReadyTimeout = 30 * time.Second
	// A hub that ran this long before it exited is restarted at once, as if for the first time.
	stableUptime = time.Minute
	// The longest wait between restarts of a hub that keeps exiting.
	maxRestartDelay = 30 * time.Second
	// How long a stopping hub gets before it is killed.
	hubStopGrace = 5 * time.Second
)

// tokenPattern finds the session token in the link the hub prints as it starts.
var tokenPattern = regexp.MustCompile(`\btoken=([\w.~-]+)`)

// hub is a running device hub.
type hub struct {
	origin string
	token  string
	// The Android SDK it was started with, empty when there is none.
	sdk   string
	group *proc.Group
	// Held for the hub's life: once it is closed, by stop or by the host's own end, the hub ends (leash).
	stdin io.WriteCloser
	// exited is closed once the hub's process has ended.
	exited  chan struct{}
	started time.Time
}

// stop ends the hub and what it started in its process group. Emulators it booted run
// detached from it, so they keep running.
func (h *hub) stop() {
	h.group.Ask(h.stdin)
	select {
	case <-h.exited:
	case <-time.After(hubStopGrace):
		h.group.Kill()
		<-h.exited
	}
}

// backoff spaces out restarts of a hub that keeps exiting: at once, then 1s, 2s, 4s and on,
// up to 30s, and at once again after a run of a minute or more.
type backoff struct{ next time.Duration }

func (b *backoff) after(uptime time.Duration) time.Duration {
	if uptime >= stableUptime {
		b.next = 0
	}
	d := b.next
	b.next = min(max(2*d, time.Second), maxRestartDelay)
	return d
}

// androidSDK is the Android SDK's folder: the one set, else the first that holds adb or the
// emulator among ANDROID_HOME, ANDROID_SDK_ROOT, the usual places, and the folders above the
// SDK's tools on the PATH (Homebrew's android-commandlinetools puts sdkmanager there, not adb);
// empty when there is none.
func androidSDK(set string) string {
	if set != "" {
		return set
	}
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	has := func(root string) bool {
		for _, p := range []string{filepath.Join(root, "platform-tools", "adb"+exe), filepath.Join(root, "emulator", "emulator"+exe)} {
			if _, err := os.Stat(p); err == nil {
				return true
			}
		}
		return false
	}
	home, _ := os.UserHomeDir()
	candidates := []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"), filepath.Join(home, "Library", "Android", "sdk"), filepath.Join(home, "Android", "Sdk")}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates, filepath.Join(local, "Android", "Sdk"))
	}
	// platform-tools/adb and emulator/emulator are a folder under the SDK, cmdline-tools/latest/bin/sdkmanager three.
	for _, tool := range []string{"adb", "emulator", "sdkmanager", "avdmanager"} {
		p, err := exec.LookPath(tool)
		if err != nil {
			continue
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		for range 4 {
			p = filepath.Dir(p)
			candidates = append(candidates, p)
		}
	}
	for _, root := range candidates {
		if root = strings.TrimSpace(root); root != "" && has(root) {
			return root
		}
	}
	return ""
}

// hubEnv is the hub's environment: the host's, with the SDK's tools on the PATH, and plain output.
func hubEnv(sdk, stateDir string) []string {
	env := os.Environ()
	if sdk != "" {
		path := strings.Join([]string{filepath.Join(sdk, "platform-tools"), filepath.Join(sdk, "emulator"), os.Getenv("PATH")}, string(os.PathListSeparator))
		env = append(env, "ANDROID_HOME="+sdk, "PATH="+path)
	}
	env = append(env, "FORCE_COLOR=0", "NO_COLOR=1", "EXPO_DEVICE_HUB_STATE_DIR="+stateDir)
	// An SSH session may have no runtime folder, where the emulator publishes its gRPC token.
	if runtime.GOOS == "linux" && os.Getenv("XDG_RUNTIME_DIR") == "" {
		dir := "/run/user/" + strconv.Itoa(os.Getuid())
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			env = append(env, "XDG_RUNTIME_DIR="+dir)
		}
	}
	return env
}

// hubPlatform is the one platform the hub is to list, empty for both. Only a Mac lists Apple's
// simulators, and a Mac without the Android SDK has no emulators: the hub's attempt at the
// missing ones is an error in every listing.
func hubPlatform(goos, sdk string) string {
	switch {
	case goos != "darwin":
		return "android"
	case sdk == "":
		return "ios"
	}
	return ""
}

// leash, loaded into the hub's node before the hub, ends the hub and what it started once its input closes:
// when the host stops it, or when the host is gone, killed or quit with no time to stop it, which on
// macOS and Linux left the hub running on its own, one more each time.
var leash = "--import=data:text/javascript;base64," + base64.StdEncoding.EncodeToString([]byte(
	`const end = () => { try { process.kill(-process.pid, "SIGTERM") } catch {} process.exit(0) };`+
		`process.stdin.on("end", end).on("error", end).resume();`))

// hubArgs are the hub's arguments, to listen on port for inaba alone.
func hubArgs(entry string, port int, platform string) []string {
	args := []string{leash, entry, "--port", strconv.Itoa(port), "--host", "127.0.0.1",
		// Only the module, which reads the token the hub prints, talks to the hub.
		"--require-token", "--hide-sidebar", "--hide-boot-device"}
	if platform != "" {
		args = append(args, "--platform", platform)
	}
	return args
}

// freePort is a loopback port no one listens on now.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// spawn starts a hub from entry, for the Android SDK at sdk if there is one, and waits until it answers.
func spawn(ctx context.Context, node, entry, dir, sdk string, env []string) (*hub, error) {
	port, err := freePort()
	if err != nil {
		return nil, fmt.Errorf("could not find a port for the device hub: %w", err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(node, hubArgs(entry, port, hubPlatform(runtime.GOOS, sdk))...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, w, w
	stdin, err := cmd.StdinPipe()
	if err != nil {
		r.Close()
		w.Close()
		return nil, err
	}
	group, err := proc.Start(cmd)
	w.Close()
	if err != nil {
		r.Close()
		return nil, fmt.Errorf("could not start the device hub: %w", err)
	}
	h := &hub{origin: "http://127.0.0.1:" + strconv.Itoa(port), group: group, stdin: stdin, exited: make(chan struct{}), started: time.Now()}
	go func() {
		_ = cmd.Wait()
		group.Release()
		close(h.exited)
	}()
	token := make(chan string, 1)
	go readOutput(r, token)
	fail := func(err error) (*hub, error) {
		h.stop()
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, hubReadyTimeout)
	defer cancel()
	if err := waitReady(ctx, h); err != nil {
		return fail(err)
	}
	select {
	case h.token = <-token:
	case <-h.exited:
		return fail(errors.New("the device hub exited as it started"))
	case <-ctx.Done():
		return fail(errors.New("the device hub did not print its session token"))
	}
	slog.Info("device hub started", "pid", cmd.Process.Pid, "port", port)
	return h, nil
}

// readOutput passes on the token the hub prints, and logs its lines without it.
func readOutput(r io.ReadCloser, token chan<- string) {
	defer r.Close()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if m := tokenPattern.FindStringSubmatch(line); m != nil {
			select {
			case token <- m[1]:
			default:
			}
		}
		if line != "" {
			slog.Debug("device hub", "output", tokenPattern.ReplaceAllString(line, "token=<redacted>"))
		}
	}
}

// waitReady polls the hub's readiness until it answers, exits or ctx ends.
func waitReady(ctx context.Context, h *hub) error {
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, h.origin+"/readyz", nil)
		if res, err := http.DefaultClient.Do(req); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-h.exited:
			return errors.New("the device hub exited as it started")
		case <-ctx.Done():
			return errors.New("the device hub did not answer within 30 seconds")
		case <-time.After(100 * time.Millisecond):
		}
	}
}
