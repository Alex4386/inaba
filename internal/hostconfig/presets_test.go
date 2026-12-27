package hostconfig

import (
	"slices"
	"strings"
	"testing"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func TestOffer(t *testing.T) {
	registry := []*inabav1.AcpAgent{
		{Id: "Fast-ACP", Name: "fast", Command: []string{"uvx", "fast"}},
		{Id: "claude-acp", Name: "Claude Agent", Icon: "c.svg", Command: []string{"npx", "-y", "@agentclientprotocol/claude-agent-acp@1.0"}, Env: map[string]string{"A": "a"}},
		// Download only: the preset's command stands in.
		{Id: "opencode", Name: "OpenCode", Icon: "o.svg"},
	}
	got := offer(registry, map[string]bool{"claude": true, "claude-2": true, "fast": true})
	by := map[string]*inabav1.AcpAgent{}
	var ids []string
	for _, a := range got {
		by[a.Id] = a
		ids = append(ids, a.Id)
	}
	// The well-known agents first, in their order, then the rest of the registry.
	if len(got) != len(presets)+1 || ids[0] != "claude-acp" || ids[len(ids)-1] != "Fast-ACP" {
		t.Fatalf("order %v", ids)
	}
	c := by["claude-acp"]
	if !c.Featured || c.Name != "Claude" || c.ProviderId != "claude-3" || c.Icon != "c.svg" || c.Env["A"] != "a" ||
		strings.Join(c.Command, " ") != "npx -y @agentclientprotocol/claude-agent-acp@1.0" ||
		!slices.Equal(c.Terminal, []string{"claude"}) || strings.Join(c.TerminalResume, " ") != "claude --resume {session}" {
		t.Fatalf("claude: %v", c)
	}
	if o := by["opencode"]; strings.Join(o.Command, " ") != "opencode acp" || o.Icon != "o.svg" || o.ProviderId != "opencode" {
		t.Fatalf("opencode: %v", o)
	}
	if a := by["antigravity-acp"]; strings.Join(a.Command, " ") != "agy acp --process-per-session" || a.ProviderId != "antigravity" || !a.Featured {
		t.Fatalf("antigravity: %v", a)
	}
	// Not in the registry: listed anyway, with inaba's command.
	if k := by["kilo"]; k == nil || k.Name != "Kilo" || strings.Join(k.Command, " ") != "npx -y @kilocode/cli@latest acp" || len(k.Terminal) != 0 {
		t.Fatalf("kilo: %v", k)
	}
	if f := by["Fast-ACP"]; f.Featured || f.ProviderId != "fast-2" {
		t.Fatalf("fast: %v", f)
	}
	// The registry's own entries stay as they were.
	if registry[1].ProviderId != "" || registry[2].Command != nil {
		t.Fatal("changed the registry")
	}
	// No registry at all still offers the well-known agents.
	if got := offer(nil, nil); len(got) != len(presets) || got[0].ProviderId != "claude" {
		t.Fatalf("without the registry: %v", got)
	}
}
