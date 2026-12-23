package ptyterm

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestReplay(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"questions go", "a\x1b]11;?\x07b\x1b]10;?\x1b\\c\x1b[cd\x1b[>ce\x1b[0cf\x1b[6ng\x1b[?6nh\x1b[?2026$pi\x1b[?uj\x1b[>0qk\x1b[14tl\x1bP$qm\x1b\\m\x1bP+q544e\x1b\\n", "abcdefghijklmn"},
		{"the rest stays", "\x1b[1;31mred?\x1b[0m\x1b]0;what?\x07\x1b]11;#fff\x07\x1b[2J\x1b[?25h\x1b[?2004h\x1b[>1u\x1b[<u\x1b[22;0t\x1b[2 q\x1b[3S", "\x1b[1;31mred?\x1b[0m\x1b]0;what?\x07\x1b]11;#fff\x07\x1b[2J\x1b[?25h\x1b[?2004h\x1b[>1u\x1b[<u\x1b[22;0t\x1b[2 q\x1b[3S"},
		{"reports a program ended", "\x1b[?1000h\x1b[?1003h\x1b[?1006h\x1b[?1004hx\x1b[?1006l\x1b[?1003l\x1b[?1004ly", "xy"},
		{"reports still on", "\x1b[?1000;1006hx\x1b[?1003hy", "xy\x1b[?1006;1003h"},
		{"a reset ends them", "\x1b[?1003hx\x1bcy", "x\x1bcy"},
	} {
		if got := string(replay([]byte(c.in))); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The first viewer is asked what the program asked before anyone watched, as it still waits for the
// answer; one attaching later is not asked again, but is what comes after.
func TestStreamAsksOnce(t *testing.T) {
	term := &Terminal{changed: make(chan struct{}), cols: 80, rows: 24, buf: []byte("old\x1b[6n>")}
	see := func(until string) string {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var got strings.Builder
		_ = term.Stream(ctx, func(data []byte, _, _ uint16) error {
			got.Write(data)
			if strings.HasSuffix(got.String(), until) {
				cancel()
			}
			return nil
		})
		return got.String()
	}
	if got := see(">"); got != "old\x1b[6n>" {
		t.Fatalf("first: %q", got)
	}
	term.buf = append(term.buf, "new\x1b[6n$"...)
	if got := see("$"); got != "old>new\x1b[6n$" {
		t.Fatalf("second: %q", got)
	}
	if got := see("$"); got != "old>new$" {
		t.Fatalf("third: %q", got)
	}
}
