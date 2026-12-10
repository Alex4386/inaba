package desktop

import (
	"errors"
	"strings"
	"testing"
)

func TestRefused(t *testing.T) {
	const medium = 0x2000
	denied := errors.New("Access is denied.")
	for _, c := range []struct {
		desktop    string
		front, own uint32
		want       string
	}{
		{"", medium, medium, "secure screen"},
		{"Winlogon", 0, medium, "secure screen"},
		{"Default", integrityHigh, medium, "runs as administrator"},
		{"default", integritySystem, medium, "Windows' own"},
		{"Default", integritySystem, integrityHigh, "Windows' own"},
		{"Default", integrityHigh, integrityHigh, "Access is denied"},
		{"Default", medium, medium, "Access is denied"},
		{"Default", 0, medium, "Access is denied"},
		{"Default", integrityHigh, 0, "Access is denied"},
	} {
		got := refused(c.desktop, c.front, c.own, denied).Error()
		if !strings.Contains(got, c.want) {
			t.Errorf("refused(%q, %#x, %#x) = %q, want %q in it", c.desktop, c.front, c.own, got, c.want)
		}
		// Each that the helper solves points at its setting; none at a flag that does not exist.
		if helps := c.want != "Access is denied"; helps != strings.Contains(got, "Secure screens and administrator windows") || strings.Contains(got, "--admin") {
			t.Errorf("refused(%q, %#x, %#x) = %q: the setting is named wrongly", c.desktop, c.front, c.own, got)
		}
	}
}
