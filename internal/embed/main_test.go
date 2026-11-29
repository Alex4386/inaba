package embed

import (
	"os"
	"path/filepath"
	"testing"
)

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
