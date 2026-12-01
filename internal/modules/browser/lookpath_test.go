package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInUserApps(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit, and runs only .exe files")
	}
	home := t.TempDir()
	if _, ok := inUserApps("darwin", home); ok {
		t.Fatal("found a browser in an empty ~/Applications")
	}
	edge := filepath.Join(home, "Applications", "Microsoft Edge.app/Contents/MacOS/Microsoft Edge")
	if err := os.MkdirAll(filepath.Dir(edge), 0o755); err != nil {
		t.Fatal(err)
	}
	// Not executable: an app half copied is not one to run.
	if err := os.WriteFile(edge, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := inUserApps("darwin", home); ok {
		t.Fatal("took a file that does not run")
	}
	if err := os.Chmod(edge, 0o755); err != nil {
		t.Fatal(err)
	}
	if bin, ok := inUserApps("darwin", home); !ok || bin != edge {
		t.Fatalf("found %q %v, want %q", bin, ok, edge)
	}
	// Chrome comes before Edge, as rod has them.
	chrome := filepath.Join(home, "Applications", "Google Chrome.app/Contents/MacOS/Google Chrome")
	if err := os.MkdirAll(filepath.Dir(chrome), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chrome, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if bin, _ := inUserApps("darwin", home); bin != chrome {
		t.Fatalf("found %q, want %q", bin, chrome)
	}
	// Only macOS keeps apps there.
	if _, ok := inUserApps("linux", home); ok {
		t.Fatal("looked in ~/Applications off macOS")
	}
}
