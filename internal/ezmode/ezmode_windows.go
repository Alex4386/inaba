package ezmode

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"html"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"github.com/Alex4386/inaba/internal/desktophelper"
)

// On Windows it is a Task Scheduler task started when its user signs in. A console
// program would open a window there, so the task runs it in a headless console host,
// and its log goes to a file.

func logPath(s Spec) string { return filepath.Join(s.Dir, s.Name+".log") }

func check() error {
	if _, err := exec.LookPath("schtasks"); err != nil {
		return fmt.Errorf("ezmode runs it as a Task Scheduler task, and schtasks is not here: %w", err)
	}
	return nil
}

func installed(s Spec) bool { return exec.Command("schtasks", "/Query", "/TN", s.Name).Run() == nil }

func runs(s Spec, exe string) bool {
	text, err := exec.Command("schtasks", "/Query", "/TN", s.Name, "/XML").Output()
	return err == nil && taskRuns(text, exe)
}

// taskRuns is whether the task, as schtasks prints it, runs exe. Its output is in the console's code page, so a path
// past ASCII cannot be compared and is taken to be the one.
func taskRuns(text []byte, exe string) bool {
	if strings.ContainsFunc(exe, func(r rune) bool { return r > 127 }) {
		return true
	}
	text = bytes.ReplaceAll(text, []byte{0}, nil) // UTF-16, if it comes as that
	return strings.Contains(strings.ToLower(html.UnescapeString(string(text))), strings.ToLower(exe))
}

func again(s Spec) error { return run("schtasks", "/Run", "/TN", s.Name) }

func what(s Spec) string { return `the Task Scheduler task \` + s.Name }

func logOf(s Spec) string { return logPath(s) }

func stop(s Spec) error {
	// Ending a task that is not running is not a failure here.
	_ = run("schtasks", "/End", "/TN", s.Name)
	if wait(s, false, 5*time.Second) {
		return nil
	}
	// Ending the task ends the console host it started, which may leave the program behind.
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	script := fmt.Sprintf(`Get-CimInstance Win32_Process -Filter "Name=%s" | Where-Object { $_.ProcessId -ne %d -and $_.CommandLine -match ' %s( |$)' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }`,
		quote(filepath.Base(exe)), os.Getpid(), s.Sub)
	return run("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
}

// taskText is the task running exe with args as account at its sign-in, in dir, logging to log.
func taskText(s Spec, exe string, args []string, account, dir, log string) string {
	esc := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	line := []string{"--headless", syscall.EscapeArg(exe)}
	for _, a := range append(args, "--"+LogFileFlagName, log) {
		line = append(line, syscall.EscapeArg(a))
	}
	conhost := filepath.Join(os.Getenv("SystemRoot"), "System32", "conhost.exe")
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<!-- Written by %[5]s ezmode install, which writes it afresh; %[5]s ezmode uninstall removes it. -->
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>%[5]s, run in the background by ezmode.</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>%[1]s</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>%[1]s</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <StartWhenAvailable>true</StartWhenAvailable>
    <IdleSettings>
      <StopOnIdleEnd>false</StopOnIdleEnd>
      <RestartOnIdle>false</RestartOnIdle>
    </IdleSettings>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%[2]s</Command>
      <Arguments>%[3]s</Arguments>
      <WorkingDirectory>%[4]s</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`, esc(account), esc(conhost), esc(strings.Join(line, " ")), esc(dir), esc(s.Name))
}

func start(s Spec, exe string, args []string) ([]string, error) {
	u, err := user.Current()
	if err != nil {
		return nil, err
	}
	task := taskText(s, exe, args, u.Username, s.Dir, logPath(s))
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	// schtasks reads the definition as UTF-16, as its declaration says.
	f, err := os.CreateTemp("", s.Name+"-task-*.xml")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	body := append([]uint16{0xFEFF}, utf16.Encode([]rune(task))...)
	if err := binary.Write(f, binary.LittleEndian, body); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	if err := run("schtasks", "/Create", "/TN", s.Name, "/XML", f.Name(), "/F"); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "access is denied") {
			return nil, fmt.Errorf("%w; this Windows lets only administrators add a task that starts at sign-in: run this once from a terminal opened as administrator (it still runs as %s)", err, u.Username)
		}
		return nil, err
	}
	if err := again(s); err != nil {
		return nil, err
	}
	return []string{"It starts whenever you sign in to Windows as " + u.Username + ", and runs while you are signed in."}, nil
}

func remove(s Spec) error { return run("schtasks", "/Delete", "/TN", s.Name, "/F") }

// helperHere is whether the desktop helper is installed for this user.
func helperHere() bool { return desktophelper.Query().Ours() }

// removeHelper removes the desktop helper through Windows' prompt for an administrator, by its own program in Program
// Files, which stops its service first.
func removeHelper() error { return desktophelper.UninstallService(context.Background()) }
