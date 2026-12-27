package ezmode

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The agent is a plist launchd reads back as written, odd characters and all.
func TestEzPlist(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.plist")
	exe := "/Users/a & b/<bin>/inaba"
	s := Spec{Name: "inaba-server"}
	text := plistText(s, exe, []string{"connect", "--config", "/x/\"q\".json"}, "/usr/bin:/bin", "/Users/a & b", "/Users/a & b/Library/Logs/inaba.log")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("plutil", "-lint", p).CombinedOutput(); err != nil {
		t.Fatalf("%s\n%s", out, text)
	}
	for key, want := range map[string]string{
		"ProgramArguments.0":        exe,
		"ProgramArguments.3":        `/x/"q".json`,
		"EnvironmentVariables.PATH": "/usr/bin:/bin",
		"Label":                     "me.alex4386.inaba-server",
	} {
		out, err := exec.Command("plutil", "-extract", key, "raw", "-o", "-", p).Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != want {
			t.Errorf("%s = %q (%v), want %q", key, got, err, want)
		}
	}
}

// An update goes on only for the program the agent runs, by its old name too.
func TestRunsThisProgram(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s, exe := Spec{Name: "inaba"}, "/Users/a & b/bin/inaba"
	if runs(s, exe) {
		t.Fatal("runs with no agent")
	}
	for _, label := range []string{s.oldLabel(), s.label()} {
		if err := os.MkdirAll(filepath.Dir(agentPath(label)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(agentPath(label), []byte(plistText(s, exe, []string{"connect"}, "/bin", "/", "/l")), 0o644); err != nil {
			t.Fatal(err)
		}
		if setUp(s) != label || !runs(s, exe) || runs(s, "/Users/a & b/bin/inab") {
			t.Errorf("%s: set up as %s, runs it %v", label, setUp(s), runs(s, exe))
		}
	}
}

// An agent installed by its old name counts as installed, and goes with the new one.
func TestTheOldAgentIsFoundAndRemoved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := Spec{Name: "inaba"}
	if installed(s) {
		t.Fatal("installed with no agent")
	}
	old := agentPath("io.github.alex4386.inaba")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{old, plistPath(s)} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !installed(s) || filepath.Base(plistPath(s)) != "me.alex4386.inaba.plist" {
		t.Fatalf("installed %v, path %s", installed(s), plistPath(s))
	}
	if err := remove(s); err != nil || installed(s) {
		t.Fatalf("after remove: %v %v", installed(s), err)
	}
}
