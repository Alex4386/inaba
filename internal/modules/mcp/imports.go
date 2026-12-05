package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pelletier/go-toml/v2"
	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
)

// dirs are where the host's user keeps their settings: their home, and the folder each OS keeps
// apps' settings in (os.UserConfigDir). A variable, so tests read their own.
var dirs = func() (home, config string) {
	home, _ = os.UserHomeDir()
	config, _ = os.UserConfigDir()
	return home, config
}

// foreign is one agent's entry for an MCP server, in the shape most of them share: a command, or
// an address; each agent's own names for the address are read into the fields here.
type foreign struct {
	Type    string            `json:"type" toml:"type"`
	Command string            `json:"command" toml:"command"`
	Args    []string          `json:"args" toml:"args"`
	Env     map[string]string `json:"env" toml:"env"`
	URL     string            `json:"url" toml:"url"`
	// Gemini CLI's Streamable HTTP address; its url is SSE.
	HTTPURL string `json:"httpUrl"`
	// Windsurf's address.
	ServerURL string            `json:"serverUrl"`
	Headers   map[string]string `json:"headers"`
	// Codex's headers.
	HTTPHeaders map[string]string `json:"-" toml:"http_headers"`
}

// server is the entry as inaba keeps one, or nil for one inaba cannot give agents: an SSE server,
// or one with neither a command nor an address. sseURL says the agent's url means SSE.
func (f foreign) server(name string, sseURL bool) *inabav1.McpServer {
	m := &inabav1.McpServer{Name: name, Enabled: true}
	switch addr := cmp.Or(f.HTTPURL, f.ServerURL, f.URL); {
	case f.Command != "":
		m.Command, m.Args, m.Env = f.Command, f.Args, f.Env
	case addr != "" && f.Type != "sse" && !(sseURL && f.HTTPURL == ""):
		m.Url, m.Headers = addr, f.Headers
		if len(m.Headers) == 0 {
			m.Headers = f.HTTPHeaders
		}
	default:
		return nil
	}
	return m
}

// found is what one settings file gives: its servers by name.
type found struct {
	source, path, project string
	servers               map[string]foreign
	sseURL                bool
}

// readJSON reads a JSON settings file's servers under key; nothing for a file that is not there or
// not JSON, as another agent's settings are not inaba's to complain about.
func readJSON(path, key string) map[string]foreign {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(b, &doc) != nil {
		return nil
	}
	var out map[string]foreign
	_ = json.Unmarshal(doc[key], &out)
	return out
}

// agents are the agents whose settings can be read, in the order they are listed.
var agents = []string{"Claude Code", "Claude Desktop", "Cursor", "Gemini CLI", "VS Code", "Codex", "Windsurf"}

// importable is every MCP server one of the host's other agents is set up with: the user's own,
// then each project's, those of a project for that project. Only that agent's files are read.
func importable(agent string, projects []*inabav1.Project) []*inabav1.ImportableMcpServer {
	home, config := dirs()
	var files []found
	add := func(source, path, project, key string, sseURL bool) {
		if source != agent {
			return
		}
		if s := readJSON(path, key); len(s) > 0 {
			files = append(files, found{source: source, path: path, project: project, servers: s, sseURL: sseURL})
		}
	}
	claude := filepath.Join(home, ".claude.json")
	add("Claude Code", claude, "", "mcpServers", false)
	add("Claude Desktop", filepath.Join(config, "Claude", "claude_desktop_config.json"), "", "mcpServers", false)
	add("Cursor", filepath.Join(home, ".cursor", "mcp.json"), "", "mcpServers", false)
	add("Gemini CLI", filepath.Join(home, ".gemini", "settings.json"), "", "mcpServers", true)
	add("VS Code", filepath.Join(config, "Code", "User", "mcp.json"), "", "servers", false)
	add("Windsurf", filepath.Join(home, ".codeium", "windsurf", "mcp_config.json"), "", "mcpServers", false)
	codex := filepath.Join(home, ".codex", "config.toml")
	if agent == "Codex" {
		var doc struct {
			Servers map[string]foreign `toml:"mcp_servers"`
		}
		if b, err := os.ReadFile(codex); err == nil && toml.Unmarshal(b, &doc) == nil && len(doc.Servers) > 0 {
			files = append(files, found{source: "Codex", path: codex, servers: doc.Servers})
		}
	}
	// Claude Code keeps a folder's own servers in ~/.claude.json too, under the folder.
	var perFolder struct {
		Projects map[string]struct {
			Servers map[string]foreign `json:"mcpServers"`
		} `json:"projects"`
	}
	if agent == "Claude Code" {
		if b, err := os.ReadFile(claude); err == nil {
			_ = json.Unmarshal(b, &perFolder)
		}
	}
	for _, p := range projects {
		if s := perFolder.Projects[p.Cwd].Servers; len(s) > 0 {
			files = append(files, found{source: "Claude Code", path: claude, project: p.Id, servers: s})
		}
		add("Claude Code", filepath.Join(p.Cwd, ".mcp.json"), p.Id, "mcpServers", false)
		add("Cursor", filepath.Join(p.Cwd, ".cursor", "mcp.json"), p.Id, "mcpServers", false)
		add("VS Code", filepath.Join(p.Cwd, ".vscode", "mcp.json"), p.Id, "servers", false)
	}

	var out []*inabav1.ImportableMcpServer
	for _, f := range files {
		names := make([]string, 0, len(f.servers))
		for n := range f.servers {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			m := f.servers[n].server(n, f.sseURL)
			if m == nil {
				continue
			}
			if f.project != "" {
				m.ProjectIds = []string{f.project}
			}
			// One set up the same in several agents is one to pick.
			if i := slices.IndexFunc(out, func(o *inabav1.ImportableMcpServer) bool { return proto.Equal(o.Server, m) }); i >= 0 {
				if !slices.Contains(out[i].Sources, f.source) {
					out[i].Sources = append(out[i].Sources, f.source)
				}
				if !slices.Contains(out[i].Paths, f.path) {
					out[i].Paths = append(out[i].Paths, f.path)
				}
				continue
			}
			out = append(out, &inabav1.ImportableMcpServer{Sources: []string{f.source}, Paths: []string{f.path}, Server: m})
		}
	}
	return out
}

func (s *service) ListImportableMcpServers(ctx context.Context, req *inabav1.ListImportableMcpServersRequest) (*inabav1.ListImportableMcpServersResponse, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	res := &inabav1.ListImportableMcpServersResponse{Agents: agents}
	if strings.TrimSpace(req.Text) != "" {
		servers, err := pasted(req.Text)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		res.Servers = servers
		return res, nil
	}
	if req.Agent == "" {
		return res, nil
	}
	if !slices.Contains(agents, req.Agent) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "no agent "+req.Agent+" to import from")
	}
	var projects []*inabav1.Project
	if s.threads != nil {
		if r, err := s.threads.ListProjects(rpc.Trusted(context.Background()), &inabav1.ListProjectsRequest{}); err == nil {
			projects = r.Projects
		}
	}
	// A folder's own settings are read only from the host's projects' folders.
	projects = slices.DeleteFunc(projects, func(p *inabav1.Project) bool { return strings.TrimSpace(p.Cwd) == "" })
	res.Servers = importable(req.Agent, projects)
	return res, nil
}
