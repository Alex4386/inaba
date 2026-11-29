package embed

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoginPath(t *testing.T) {
	out := "Last login: today\n" + pathMark + "/opt/homebrew/bin:/usr/bin" + pathMark + "\nbye"
	if got := mergePath(between(out), "/usr/bin:/bin"); got != "/opt/homebrew/bin:/usr/bin:/bin" {
		t.Fatalf("merged: %q", got)
	}
	if got := mergePath(between("no marks"), "/usr/bin"); got != "" {
		t.Fatalf("without the marks: %q", got)
	}
}

// The tests' hosts hold a lock of their own, not the machine's, which a running app holds.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "inaba-embed-lock")
	if err != nil {
		panic(err)
	}
	lockPath = func() string { return filepath.Join(dir, "host.lock") }
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
