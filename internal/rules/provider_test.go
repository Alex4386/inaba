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

// An npx or uvx agent follows the newest at @latest or locks to a version; anything else has none.
func TestPackageVersion(t *testing.T) {
	for _, c := range []struct {
		command, version string
		ok               bool
		locked, follows  string
	}{
		{"npx -y @agentclientprotocol/claude-agent-acp@0.118.1", "0.118.1", true, "npx -y @agentclientprotocol/claude-agent-acp@2.0", "npx -y @agentclientprotocol/claude-agent-acp@latest"},
		{"npx -y @agentclientprotocol/claude-agent-acp", "", true, "npx -y @agentclientprotocol/claude-agent-acp@2.0", "npx -y @agentclientprotocol/claude-agent-acp@latest"},
		{"npx -y @google/gemini-cli@latest --acp", "", true, "npx -y @google/gemini-cli@2.0 --acp", "npx -y @google/gemini-cli@latest --acp"},
		{"uvx fast-agent-acp==0.1 -x", "0.1", true, "uvx fast-agent-acp@2.0 -x", "uvx fast-agent-acp@latest -x"},
		{"opencode acp", "", false, "opencode acp", "opencode acp"},
		{"npx", "", false, "npx", "npx"},
	} {
		cmd := strings.Fields(c.command)
		v, ok := PackageVersion(cmd)
		locked, follows := strings.Join(WithPackageVersion(cmd, " 2.0 "), " "), strings.Join(WithPackageVersion(cmd, ""), " ")
		if v != c.version || ok != c.ok || locked != c.locked || follows != c.follows {
			t.Errorf("%s: %q %v, %s, %s", c.command, v, ok, locked, follows)
		}
	}
}
