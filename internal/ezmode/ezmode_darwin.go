package ezmode

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// On macOS it is a launchd agent: it starts when its user logs in and runs while they are.

func home() string { h, _ := os.UserHomeDir(); return h }

func plistPath(s Spec) string { return agentPath(s.label()) }

func agentPath(label string) string {
	return filepath.Join(home(), "Library", "LaunchAgents", label+".plist")
}

func logPath(s Spec) string { return filepath.Join(home(), "Library", "Logs", s.Name+".log") }

// domain is the logged-in user's launchd domain, where agents run.
func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func check() error {
	if _, err := exec.LookPath("launchctl"); err != nil {
		return errors.New("ezmode runs it as a launchd agent, and launchctl is not here")
	}
	return nil
}

func installed(s Spec) bool {
	for _, label := range []string{s.label(), s.oldLabel()} {
		if _, err := os.Stat(agentPath(label)); err == nil {
			return true
		}
	}
	return false
}

func runs(s Spec, exe string) bool {
	text, _ := os.ReadFile(agentPath(setUp(s)))
	return strings.Contains(html.UnescapeString(string(text)), "<string>"+exe+"</string>")
}

// setUp is the label the agent is set up by: its own, or the old one when that is all there is.
func setUp(s Spec) string {
	if _, err := os.Stat(plistPath(s)); err != nil {
		return s.oldLabel()
	}
	return s.label()
}

func what(s Spec) string { return "the launchd agent " + plistPath(s) }

func logOf(s Spec) string { return logPath(s) }

func stop(s Spec) error {
	// Booting out what is not loaded is not a failure here.
	for _, label := range []string{s.label(), s.oldLabel()} {
		_ = run("launchctl", "bootout", domain()+"/"+label)
	}
	return nil
}

// plistText is the agent running exe with args, with this PATH, in home, logging to log.
func plistText(s Spec, exe string, args []string, path, home, log string) string {
	esc := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	var program strings.Builder
	for _, a := range append([]string{exe}, args...) {
		program.WriteString("\n    <string>" + esc(a) + "</string>")
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- Written by %[1]s ezmode install, which writes it afresh; %[1]s ezmode uninstall removes it. -->
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%[2]s</string>
  <key>ProgramArguments</key>
  <array>%[3]s
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <!-- The PATH of the shell that installed it, so it finds the same programs. -->
    <key>PATH</key>
    <string>%[4]s</string>
  </dict>
  <key>WorkingDirectory</key>
  <string>%[5]s</string>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <dict>
    <key>SuccessfulExit</key>
    <false/>
  </dict>
  <key>ThrottleInterval</key>
  <integer>5</integer>
  <key>ProcessType</key>
  <string>Standard</string>
  <key>StandardOutPath</key>
  <string>%[6]s</string>
  <key>StandardErrorPath</key>
  <string>%[6]s</string>
</dict>
</plist>
`, esc(s.Name), esc(s.label()), program.String(), esc(path), esc(home), esc(log))
}

func start(s Spec, exe string, args []string) ([]string, error) {
	p := plistPath(s)
	for _, dir := range []string{filepath.Dir(p), filepath.Dir(logPath(s))} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(p, []byte(plistText(s, exe, args, os.Getenv("PATH"), home(), logPath(s))), 0o644); err != nil {
		return nil, err
	}
	// The agent by its old name would come back at the next login beside this one.
	_ = run("launchctl", "bootout", domain()+"/"+s.oldLabel())
	if err := os.Remove(agentPath(s.oldLabel())); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := load(s.label()); err != nil {
		return nil, err
	}
	return []string{"It starts whenever you log in to this Mac, and runs while you are logged in."}, nil
}

func again(s Spec) error { return load(setUp(s)) }

// load has launchd run the agent by that label.
func load(label string) error {
	// An agent turned off by launchctl disable stays off through a bootstrap.
	_ = run("launchctl", "enable", domain()+"/"+label)
	// launchd may still be letting go of the one just booted out.
	var err error
	for range 10 {
		if err = run("launchctl", "bootstrap", domain(), agentPath(label)); err == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("%w (launchd agents need you logged in to this Mac; over SSH alone there is no session to run in)", err)
}

func remove(s Spec) error {
	for _, label := range []string{s.label(), s.oldLabel()} {
		if err := os.Remove(agentPath(label)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// The desktop helper is a service of its own only on Windows: on Linux it is a file beside inaba, which the host runs.
func helperHere() bool    { return false }
func removeHelper() error { return nil }
