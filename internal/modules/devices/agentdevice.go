package devices

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

const (
	// The host's id in agent-device session names: the module has the one host.
	agentHostID = "local"
	// How long agent-device's daemon gets to start, and to stop.
	daemonReadyTimeout, daemonStopTimeout = 30 * time.Second, 10 * time.Second
	// How long releasing a thread's agent-device session may take.
	releaseTimeout = 15 * time.Second
	staleRuntime   = "This agent-device command is out of date because inaba moved or updated its runtime. Call device_open again for a fresh one."
)

// agentSession is the agent-device session of a thread's use of a device, the same each time.
func agentSession(threadID, deviceID string) string {
	key, _ := json.Marshal([]string{threadID, agentHostID, deviceID})
	sum := sha256.Sum256(key)
	return "inaba-" + hex.EncodeToString(sum[:])[:24]
}

// The folders of agent-device's daemon, and of the threads' launchers.
func (s *service) daemonDir() string  { return filepath.Join(s.dir, "agent-device") }
func (s *service) targetsDir() string { return filepath.Join(s.dir, "targets") }

// daemonFile is what agent-device's daemon publishes in its folder.
type daemonFile struct {
	HTTPPort int    `json:"httpPort"`
	Token    string `json:"token"`
	Version  string `json:"version"`
}

func (f daemonFile) url() string { return "http://127.0.0.1:" + strconv.Itoa(f.HTTPPort) }

func (s *service) readDaemon() (daemonFile, bool) {
	var f daemonFile
	data, err := os.ReadFile(filepath.Join(s.daemonDir(), "daemon.json"))
	return f, err == nil && json.Unmarshal(data, &f) == nil && f.HTTPPort > 0 && f.Token != ""
}

func healthy(f daemonFile) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, f.url()+"/health", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// daemon installs agent-device if need be and returns its running daemon, starting it if
// none of its version answers.
func (s *service) daemon(ctx context.Context) (string, daemonFile, error) {
	// The module's stop ends an install or start too, which would otherwise hold it for minutes.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	// Access may have been turned off while this call waited.
	if !s.agentAccess() {
		return "", daemonFile{}, errors.New(accessOff)
	}
	entry, err := agentTool.install(ctx, s.dir)
	if err != nil {
		return "", daemonFile{}, err
	}
	if f, ok := s.readDaemon(); ok && healthy(f) && (f.Version == "" || f.Version == agentVersion) {
		return entry, f, nil
	}
	dir := s.daemonDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", daemonFile{}, fmt.Errorf("could not make agent-device's folder: %w", err)
	}
	s.mu.Lock()
	sdk := s.settings.AndroidSdkPath
	s.mu.Unlock()
	run, cancel := context.WithTimeout(ctx, daemonReadyTimeout)
	defer cancel()
	// No command only starts the daemon; devices is the cheapest that starts and waits for it.
	cmd := exec.CommandContext(run, s.node, entry, "devices", "--json")
	cmd.Env = append(hubEnv(androidSDK(sdk), filepath.Join(s.dir, "hub")),
		"AGENT_DEVICE_STATE_DIR="+dir,
		"AGENT_DEVICE_DAEMON_SERVER_MODE=http",
		// The module stops it, not an idle timeout.
		"AGENT_DEVICE_DAEMON_IDLE_TIMEOUT_MS=0",
		"AGENT_DEVICE_NO_UPDATE_NOTIFIER=1")
	runErr := cmd.Run()
	for {
		// A failed run can leave a dead daemon's file, so it is taken then only if it answers.
		if f, ok := s.readDaemon(); ok && (runErr == nil || healthy(f)) {
			return entry, f, nil
		}
		var exit *exec.ExitError
		switch {
		case run.Err() != nil:
			return "", daemonFile{}, errors.New("agent-device's daemon did not start within 30s")
		case errors.As(runErr, &exit):
			return "", daemonFile{}, fmt.Errorf("agent-device's daemon could not start (exit code %d)", exit.ExitCode())
		case runErr != nil:
			return "", daemonFile{}, errors.New("agent-device could not be started")
		}
		select {
		case <-run.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// stopDaemon stops agent-device's daemon, if one runs, with its own CLI.
func (s *service) stopDaemon() {
	s.agentMu.Lock()
	defer s.agentMu.Unlock()
	tools := agentTool.dir(s.dir)
	if _, ok := s.readDaemon(); !ok || !agentTool.installed(tools) {
		return
	}
	entry := agentTool.entryIn(tools)
	ctx, cancel := context.WithTimeout(context.Background(), daemonStopTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.node, entry, "daemon", "stop", "--state-dir", s.daemonDir())
	cmd.Env = append(os.Environ(), "AGENT_DEVICE_NO_UPDATE_NOTIFIER=1")
	if err := cmd.Run(); err != nil {
		slog.Warn("agent-device's daemon could not be stopped", "error", err.Error())
	}
}

// writeConfig points agent-device at the daemon, in a file only the host's user reads: it
// holds the daemon's token.
func (s *service) writeConfig(f daemonFile) (string, error) {
	path := filepath.Join(s.dir, "agent-device.json")
	// Through the relay, which passes each command on to the daemon.
	content, _ := json.Marshal(map[string]string{"daemonBaseUrl": s.relayURL(), "daemonAuthToken": f.Token})
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, content) {
		return path, nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(s.dir, ".endpoint-")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(content)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	return path, err
}

// release ends the agent-device sessions of thread uses of devices that ended, and removes
// their launchers.
func (s *service) release(ended []*inabav1.DeviceSession) {
	for _, e := range ended {
		if e.ThreadId == "" {
			continue
		}
		session := agentSession(e.ThreadId, e.DeviceId)
		dir := filepath.Join(s.targetsDir(), session)
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		_ = os.RemoveAll(dir)
		if f, ok := s.readDaemon(); ok {
			go closeSession(f, session)
		}
	}
}

// closeSession lets go of an agent-device session on the daemon; one already let go is fine.
func closeSession(f daemonFile, session string) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseTimeout)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": session, "method": "agent_device.command",
		"params": map[string]any{"command": "close", "session": session, "positionals": []string{}, "flags": map[string]any{}}})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, f.url()+"/rpc", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+f.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("could not release an agent-device session", "error", err.Error())
		return
	}
	res.Body.Close()
	// agent-device answers 404 for a session it has let go already.
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNotFound {
		slog.Warn("could not release an agent-device session", "status", res.Status)
	}
}

// bindLauncher writes the thread's agent-device command for a device, with the device's and
// session's flags built in, so the agent passes none, and returns its path.
func (s *service) bindLauncher(entry, session string, bound []string) (string, error) {
	dir := filepath.Join(s.targetsDir(), session)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	mjs := filepath.Join(dir, "agent-device-launcher.mjs")
	if err := os.WriteFile(mjs, []byte(launcherSource(s.node, entry, bound)), 0o600); err != nil {
		return "", err
	}
	script := s.launcher(session)
	if runtime.GOOS == "windows" {
		body := "@echo off\r\nsetlocal EnableExtensions DisableDelayedExpansion\r\nif not exist \"" + s.node + "\" (echo " + staleRuntime + " 1>&2 & exit /b 1)\r\n\"" + s.node + "\" \"" + mjs + "\" %*\r\n"
		return script, os.WriteFile(script, []byte(body), 0o700)
	}
	body := "#!/bin/sh\n[ -x " + shellQuote(s.node) + " ] || { echo " + shellQuote(staleRuntime) + " >&2; exit 1; }\nexec " + shellQuote(s.node) + " " + shellQuote(mjs) + " \"$@\"\n"
	return script, os.WriteFile(script, []byte(body), 0o700)
}

// launcher is the bound agent-device command of a session, which the device tools run.
func (s *service) launcher(session string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(s.targetsDir(), session, "agent-device.cmd")
	}
	return filepath.Join(s.targetsDir(), session, "agent-device")
}

func shellQuote(v string) string { return "'" + strings.ReplaceAll(v, "'", `'"'"'`) + "'" }

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// launcherSource is the launcher's program. Help gets no bound flags (agent-device reads
// --config even for help); only arguments before -- are flags. connect, disconnect, auth and
// daemon would replace inaba's connection, and device status reads this machine's claims. It
// checks first that the shell reaches the daemon, which agent-device reports no better than a
// dropped connection.
func launcherSource(node, entry string, bound []string) string {
	return strings.NewReplacer(
		"__ENTRY__", jsonText(entry),
		"__BOUND__", jsonText(bound),
		"__VALUED__", jsonText(valueFlags),
		"__STALE__", jsonText(staleRuntime),
		"__NODE__", jsonText(node),
	).Replace(launcherTemplate)
}

const launcherTemplate = `import { spawn } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { connect } from "node:net";
const entry = __ENTRY__;
const bound = __BOUND__;
const refused = new Map([["cdp", ["--platform", "--udid", "--config", "--session"]], ["connection", ["--platform", "--udid"]]]);
const managed = ["connect", "disconnect", "auth", "daemon"];
const args = process.argv.slice(2);
const end = args.indexOf("--");
const options = end < 0 ? args : args.slice(0, end);
const valued = new Set(__VALUED__);
let name = "";
for (let index = 0; index < args.length; index++) {
  const arg = args[index];
  if (arg === "--") { name = args[index + 1] ?? ""; break; }
  if (!arg.startsWith("-")) { name = arg; break; }
  if (!arg.includes("=") && valued.has(arg)) index++;
}
const informational = args.length === 0 || ["help", "--help", "-h", "--version", "version"].includes(args[0]) || options.includes("--help") || options.includes("-h");
if (!informational && managed.includes(name)) {
  console.error("inaba manages this command's connection to the device, so \u0060" + name + "\u0060 is not available through it.");
  process.exit(1);
}
if (!informational && name === "device") {
  console.error("\u0060device status\u0060 reads this machine's device claims, not those on the device's host, so it is not available through this command. Quote the DEVICE_IN_USE error instead.");
  process.exit(1);
}
const skip = refused.get(name) ?? [];
if (!informational) for (let index = 0; index + 1 < bound.length; index += 2) if (!skip.includes(bound[index]) && !options.some(arg => arg === bound[index] || arg.startsWith(bound[index] + "="))) options.push(bound[index], bound[index + 1]);
const command = end < 0 ? options : [...options, ...args.slice(end)];
const hasValue = flag => { const index = options.indexOf(flag); return options.some(arg => arg.startsWith(flag + "=") && arg.length > flag.length + 1) || (index >= 0 && !!options[index + 1] && !options[index + 1].startsWith("--")); };
if (!informational && !skip.includes("--session") && !(hasValue("--config") && hasValue("--session"))) {
  console.error("Use the device_ tools: they act on the device the agent opened with device_open.");
  process.exit(1);
}
if (!existsSync(entry)) {
  console.error(__STALE__);
  process.exit(1);
}
const valueOf = flag => { const inline = options.find(arg => arg.startsWith(flag + "=")); if (inline) return inline.slice(flag.length + 1); const index = options.indexOf(flag); return index >= 0 ? options[index + 1] : undefined; };
const endpoint = () => { try { const url = new URL(valueOf("--daemon-base-url") ?? JSON.parse(readFileSync(valueOf("--config"), "utf8")).daemonBaseUrl); return ["127.0.0.1", "localhost", "[::1]"].includes(url.hostname) && url.port ? url : undefined; } catch { return undefined; } };
const local = informational || refused.has(name) ? undefined : endpoint();
if (local) {
  const failure = await new Promise(resolve => {
    const socket = connect({ host: local.hostname.replace(/^\[|\]$/g, ""), port: Number(local.port) });
    socket.setTimeout(3000, () => { socket.destroy(); resolve("ETIMEDOUT"); });
    socket.once("connect", () => { socket.destroy(); resolve(undefined); });
    socket.once("error", error => resolve(error.code ?? "ERROR"));
  });
  if (failure === "EPERM" || failure === "EACCES") {
    console.error("This shell cannot reach inaba's device connection at " + local.host + " (connect " + failure + "): a network sandbox is blocking localhost. Run this command again with network access, outside the sandbox.");
    process.exit(1);
  }
  if (failure) {
    console.error("inaba's device connection at " + local.host + " is not reachable from this shell (connect " + failure + "). Call device_open again to reconnect; if that succeeds and this repeats, this shell runs in a network sandbox, so run the command with network access, outside the sandbox.");
    process.exit(1);
  }
}
const env = { ...process.env };
delete env.AGENT_DEVICE_DAEMON_BASE_URL;
delete env.AGENT_DEVICE_DAEMON_AUTH_TOKEN;
delete env.AGENT_DEVICE_CONFIG;
const child = spawn(__NODE__, [entry, ...command], { stdio: "inherit", env });
child.on("error", error => { console.error(error.message); process.exitCode = 1; });
child.on("exit", code => { process.exitCode = code ?? 1; });
`

// valueFlags are agent-device 0.21.41's flags that take a value, so the launcher finds the
// command past them.
var valueFlags = []string{
	"--activity", "--all", "--android-device-allowlist", "--app", "--appium-version", "--artifact",
	"--artifacts-dir", "--aws-app-arn", "--aws-device-arn", "--aws-interaction-mode", "--aws-project-arn",
	"--aws-region", "-b", "--baseline", "--bearer-token", "--bundle-url", "--button", "--config", "--count",
	"--crop-on", "--custom-network", "-d", "--daemon-auth-token", "--daemon-base-url", "--daemon-server-mode",
	"--daemon-transport", "--delay-ms", "--depth", "--device", "--device-baseline", "--device-mode",
	"--device-orientation", "--dsym", "--duration-ms", "-e", "--env", "--fps", "--from", "--geo-location",
	"--github-actions-artifact", "--header", "--hold-ms", "--host", "--image-tag", "--in-app", "--include",
	"--interval-ms", "--ios-simulator-device-set", "--ios-xctest-derived-data-path", "--ios-xctest-env-dir",
	"--ios-xctestrun-file", "--jitter-px", "--keyframes", "--kind", "--language", "--launch-args",
	"--launch-console", "--launch-url", "--lease-backend", "--lease-id", "--level", "--listen-host",
	"--locale", "--max-passes", "--max-steps", "--metro-host", "--metro-kind", "--metro-port",
	"--network-profile", "--on-error", "--os", "--os-version", "--out", "--pattern", "--pause-ms", "--pick",
	"--pixel-density", "--pixels", "--plan-digest", "--platform", "--pointer-count", "--port",
	"--probe-timeout-ms", "--project-root", "--provider", "--provider-app", "--provider-appium-version",
	"--provider-build", "--provider-custom-network", "--provider-device-orientation", "--provider-device-type",
	"--provider-geo-location", "--provider-language", "--provider-locale", "--provider-network-hosts",
	"--provider-network-profile", "--provider-os-version", "--provider-project", "--provider-session",
	"--provider-session-name", "--provider-timezone", "--proxy-base-url", "--public-base-url",
	"--public-origin", "--quality", "--record-as", "--remote-config", "--reporter", "--report-junit",
	"--retention-ms", "--retries", "--run-id", "--runtime-file", "-s", "--scale", "--scope", "--search-path",
	"--serial", "--session", "--session-isolation", "--session-lock", "--settle-quiet", "--shard-all",
	"--shard-split", "--startup-timeout-ms", "--state-dir", "--status-host", "--steps", "--steps-file",
	"--surface", "--system", "--target", "--target-app", "--template", "--tenant", "--threshold", "--timeout",
	"--timezone", "--udid", "--until", "--wait",
}
