package hostconfig

import (
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// preset is a well-known agent: the registry entry it is, the id a provider of it takes, its own
// CLI, and how it starts when the registry cannot be reached or offers it only as a download.
type preset struct {
	registry, id, name        string
	command, terminal, resume []string
}

// presets are the agents most people want, first. Their commands come from the registry when it
// answers, at the newest version.
var presets = []preset{
	{"claude-acp", "claude", "Claude", []string{"npx", "-y", "@agentclientprotocol/claude-agent-acp@latest"}, []string{"claude"}, []string{"claude", "--resume", "{session}"}},
	{"codex-acp", "codex", "Codex", []string{"npx", "-y", "@agentclientprotocol/codex-acp@latest"}, []string{"codex"}, []string{"codex", "resume", "{session}"}},
	// Google's agent since Gemini CLI, which is still in the registry. Published there only as a download, as OpenCode is:
	// these run the CLI already installed. Its docs do not say that an ACP session's id is one agy --conversation takes.
	{"antigravity-acp", "antigravity", "Antigravity", []string{"agy", "acp", "--process-per-session"}, []string{"agy"}, nil},
	{"github-copilot-cli", "copilot", "GitHub Copilot", []string{"npx", "-y", "@github/copilot@latest", "--acp"}, []string{"copilot"}, nil},
	{"opencode", "opencode", "OpenCode", []string{"opencode", "acp"}, []string{"opencode"}, nil},
	{"grok-build", "grok", "Grok", []string{"npx", "-y", "@xai-official/grok@latest", "agent", "stdio"}, []string{"grok"}, nil},
	{"qwen-code", "qwen", "Qwen Code", []string{"npx", "-y", "@qwen-code/qwen-code@latest", "--acp"}, []string{"qwen"}, nil},
	{"kilo", "kilo", "Kilo", []string{"npx", "-y", "@kilocode/cli@latest", "acp"}, nil, nil},
}

// offer is the registry as a dialog that adds a provider shows it: the well-known agents first,
// then the rest, each with the id a provider of it would take, free among taken. The registry's
// own entries are not changed.
func offer(registry []*inabav1.AcpAgent, taken map[string]bool) []*inabav1.AcpAgent {
	byID := map[string]*inabav1.AcpAgent{}
	for _, a := range registry {
		byID[a.Id] = a
	}
	var out []*inabav1.AcpAgent
	for _, p := range presets {
		a := &inabav1.AcpAgent{Id: p.registry}
		if r := byID[p.registry]; r != nil {
			a = proto.Clone(r).(*inabav1.AcpAgent)
			delete(byID, p.registry)
		}
		// Its everyday name, not the registry's (Claude, not Claude Agent).
		a.Name = p.name
		if len(a.Command) == 0 {
			a.Command, a.Env = p.command, nil
		}
		a.ProviderId, a.Terminal, a.TerminalResume, a.Featured = freeID(p.id, taken), p.terminal, p.resume, true
		out = append(out, a)
	}
	for _, r := range registry {
		if byID[r.Id] == nil {
			continue
		}
		a := proto.Clone(r).(*inabav1.AcpAgent)
		a.ProviderId = freeID(strings.TrimSuffix(strings.ToLower(r.Id), "-acp"), taken)
		out = append(out, a)
	}
	return out
}

// freeID is want, or want-2, want-3… when it is taken, so a second Claude becomes claude-2.
func freeID(want string, taken map[string]bool) string {
	id := want
	for n := 2; taken[id]; n++ {
		id = want + "-" + strconv.Itoa(n)
	}
	return id
}
