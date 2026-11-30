//go:build unix

package ptyterm

import (
	"testing"
	"time"
)

// A process that exits on its own lets go of the PTY without Close, and its last output is kept.
func TestExitClosesThePTY(t *testing.T) {
	term, ctx := start(t, t.TempDir())
	if err := term.Write([]byte("leave\r")); err != nil {
		t.Fatal(err)
	}
	// Resize fails only once the master is closed; the slave's hang-up alone does not stop it.
	for term.Resize(80, 24) == nil {
		select {
		case <-ctx.Done():
			t.Fatal("the PTY stayed open after the process exited")
		case <-time.After(20 * time.Millisecond):
		}
	}
	term.mu.Lock()
	got := string(term.buf)
	term.mu.Unlock()
	if !term.Exited() || len(got) == 0 {
		t.Fatalf("exited %v, output %q", term.Exited(), got)
	}
}
