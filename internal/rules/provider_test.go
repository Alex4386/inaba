package rules

import (
	"strings"
	"testing"
)

func TestCheckProviderID(t *testing.T) {
	for _, ok := range []string{"claude", "c", "0", "claude-2", "my_agent", strings.Repeat("a", 40)} {
		if err := CheckProviderID(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-claude", "_x", "Claude", "a b", "a.b", "ünï", strings.Repeat("a", 41), "claude\n"} {
		if CheckProviderID(bad) == nil {
			t.Errorf("%q taken", bad)
		}
	}
}
