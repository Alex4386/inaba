package mcp

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

// recorder is an agent that remembers the MCP servers each thread was given.
type recorder struct {
	mu   sync.Mutex
	seen [][]provider.MCPServer
}

func (r *recorder) ID() string { return "rec" }
func (r *recorder) Open(_ context.Context, cfg provider.Config, _ provider.Emit) (provider.Session, error) {
	r.mu.Lock()
	r.seen = append(r.seen, cfg.MCPServers)
	r.mu.Unlock()
	return idle{}, nil
}
func (r *recorder) last() []provider.MCPServer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seen[len(r.seen)-1]
}

type idle struct{}

func (idle) NativeSessionID() string                                 { return "n" }
func (idle) Prompt(context.Context, provider.Prompt) (string, error) { return "end_turn", nil }
func (idle) Interrupt(context.Context) error                         { return nil }
func (idle) Respond(context.Context, string, string) error           { return nil }
func (idle) Close() error                                            { return nil }

func names(servers []provider.MCPServer) []string {
	var out []string
	for _, m := range servers {
		out = append(out, m.Name)
	}
	return out
}

func TestSessionsGetTheServersThatApplyToThem(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	dbPath := filepath.Join(testdir.New(t), "inaba.db")
	rec := &recorder{}
	h := host.New(rec)
	t.Cleanup(h.Close)
	if err := h.OpenData(dbPath); err != nil {
		t.Fatal(err)
	}
	s, err := newService(module.Store{DB: h.DB()}, h)
	if err != nil {
		t.Fatal(err)
	}
	contribution := s.contribution()
	contribution.Module = "mcp"
	if err := h.Contribute([]module.Contribution{contribution}); err != nil {
		t.Fatal(err)
	}
	project, _ := h.CreateProject(ctx, &inabav1.CreateProjectRequest{Cwd: t.TempDir()})

	for name, bad := range map[string]*inabav1.McpServer{
		"no name": {Command: "x"},
		"neither": {Name: "a"},
		"both":    {Name: "a", Command: "x", Url: "https://x"},
		"bad url": {Name: "a", Url: "ftp://x"},
	} {
		if _, err := s.CreateMcpServer(ctx, bad); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.CreateMcpServer(context.Background(), &inabav1.McpServer{Name: "x", Command: "x"}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("without the projects permission: %v", err)
	}
	everywhere, err := s.CreateMcpServer(ctx, &inabav1.McpServer{Name: "browser", Enabled: true, Command: "npx", Args: []string{"@playwright/mcp"}, Env: map[string]string{"K": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMcpServer(ctx, &inabav1.McpServer{Name: "browser", Command: "y"}); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("a second server named the same: %v", err)
	}
	if _, err := s.CreateMcpServer(ctx, &inabav1.McpServer{Name: "docs", Enabled: true, Url: "https://mcp.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer t"}, ProjectIds: []string{project.Id}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateMcpServer(ctx, &inabav1.McpServer{Name: "off", Command: "z"}); err != nil {
		t.Fatal(err)
	}

	if _, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "rec", ProjectId: project.Id}); err != nil {
		t.Fatal(err)
	}
	got := rec.last()
	if n := names(got); len(n) != 2 || n[0] != "browser" || n[1] != "docs" || got[0].Args[0] != "@playwright/mcp" || got[0].Env["K"] != "v" || got[1].URL == "" || got[1].Headers["Authorization"] != "Bearer t" {
		t.Fatalf("a thread in the project got %+v", got)
	}
	if _, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "rec", Cwd: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if n := names(rec.last()); len(n) != 1 || n[0] != "browser" {
		t.Fatalf("a thread outside the project got %v", n)
	}

	// A project goes without a server, then without the module's tools at all.
	for _, c := range []struct {
		tools *inabav1.ProjectTools
		want  int
	}{{&inabav1.ProjectTools{OffMcpServers: []string{everywhere.Id}}, 1}, {&inabav1.ProjectTools{OffModules: []string{"mcp"}}, 0}} {
		if _, err := h.UpdateProject(ctx, &inabav1.UpdateProjectRequest{ProjectId: project.Id, Tools: c.tools}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "rec", ProjectId: project.Id}); err != nil {
			t.Fatal(err)
		}
		if n := names(rec.last()); len(n) != c.want || (c.want == 1 && n[0] != "docs") {
			t.Fatalf("with %v the project's thread got %v", c.tools, n)
		}
	}

	// Turned off, a server is no longer given; the servers outlive the process.
	everywhere.Enabled = false
	if _, err := s.UpdateMcpServer(ctx, everywhere); err != nil {
		t.Fatal(err)
	}
	again, err := newService(module.Store{DB: h.DB()}, h)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.forThread(&inabav1.Thread{ProjectId: project.Id}, nil); len(got) != 1 || got[0].Name != "docs" {
		t.Fatalf("after a reload: %+v", got)
	}
}

// Other agents' MCP servers are found in their own settings and in the host's projects' folders,
// one set up the same in several listed once, and those inaba cannot give agents left out.
func TestServersAreFoundInOtherAgentsSettings(t *testing.T) {
	ctx := rpc.Trusted(context.Background())
	home, config := t.TempDir(), t.TempDir()
	old := dirs
	dirs = func() (string, string) { return home, config }
	t.Cleanup(func() { dirs = old })
	h := host.New(&recorder{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	project, err := h.CreateProject(ctx, &inabav1.CreateProjectRequest{Cwd: cwd})
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".claude.json"), `{"mcpServers": {
		"fs": {"command": "npx", "args": ["-y", "fs"], "env": {"K": "v"}},
		"web": {"type": "http", "url": "https://mcp.example/mcp", "headers": {"Authorization": "Bearer x"}},
		"old": {"type": "sse", "url": "https://sse.example/sse"}},
		"projects": {`+strconv.Quote(cwd)+`: {"mcpServers": {"db": {"command": "db-mcp"}}}}}`)
	write(filepath.Join(home, ".cursor", "mcp.json"), `{"mcpServers": {"fs": {"command": "npx", "args": ["-y", "fs"], "env": {"K": "v"}}}}`)
	write(filepath.Join(home, ".gemini", "settings.json"), `{"mcpServers": {"g": {"httpUrl": "https://g.example/mcp"}, "gs": {"url": "https://g.example/sse"}}}`)
	write(filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.cx]\ncommand = \"cx\"\nargs = [\"serve\"]\n")
	write(filepath.Join(config, "Code", "User", "mcp.json"), `{"servers": {"vs": {"type": "http", "url": "https://vs.example/mcp"}}}`)
	write(filepath.Join(cwd, ".mcp.json"), `{"mcpServers": {"local": {"command": "./tool"}}}`)
	write(filepath.Join(home, ".codeium", "windsurf", "mcp_config.json"), `not json`)

	s, err := newService(module.Store{DB: h.DB()}, h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListImportableMcpServers(context.Background(), &inabav1.ListImportableMcpServersRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("without the host settings permission: %v", err)
	}
	// Without an agent, nothing is read: only the agents are listed.
	res, err := s.ListImportableMcpServers(ctx, &inabav1.ListImportableMcpServersRequest{})
	if err != nil || len(res.Servers) != 0 || !slices.Equal(res.Agents, agents) {
		t.Fatalf("without an agent: %v %v", res, err)
	}
	if _, err := s.ListImportableMcpServers(ctx, &inabav1.ListImportableMcpServersRequest{Agent: "Nope"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("an unknown agent: %v", err)
	}
	// Pasted text is read instead of the agent's settings.
	if res, err := s.ListImportableMcpServers(ctx, &inabav1.ListImportableMcpServersRequest{Agent: "Cursor", Text: `{"jira": {"url": "https://mcp.atlassian.com/v1/mcp"}}`}); err != nil || len(res.Servers) != 1 || res.Servers[0].Server.Name != "jira" {
		t.Fatalf("pasted: %v %v", res, err)
	}
	if _, err := s.ListImportableMcpServers(ctx, &inabav1.ListImportableMcpServersRequest{Text: "hello"}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("pasted text that is not MCP settings: %v", err)
	}
	got := map[string]*inabav1.ImportableMcpServer{}
	count := map[string]int{}
	for _, a := range agents {
		res, err := s.ListImportableMcpServers(ctx, &inabav1.ListImportableMcpServersRequest{Agent: a})
		if err != nil {
			t.Fatal(err)
		}
		count[a] = len(res.Servers)
		for _, f := range res.Servers {
			if !slices.Equal(f.Sources, []string{a}) {
				t.Fatalf("%s gave %v", a, f)
			}
			got[f.Server.Name] = f
		}
	}
	if want := map[string]int{"Claude Code": 4, "Claude Desktop": 0, "Cursor": 1, "Gemini CLI": 1, "VS Code": 1, "Codex": 1, "Windsurf": 0}; !maps.Equal(count, want) {
		t.Fatalf("found per agent %v", count)
	}
	if fs := got["fs"]; fs.Server.Command != "npx" || fs.Server.Env["K"] != "v" || !fs.Server.Enabled || len(fs.Server.ProjectIds) != 0 {
		t.Fatalf("fs %v", fs)
	}
	if w := got["web"].Server; w.Url != "https://mcp.example/mcp" || w.Headers["Authorization"] != "Bearer x" {
		t.Fatalf("web %v", w)
	}
	if got["g"].Server.Url != "https://g.example/mcp" || got["cx"].Server.Command != "cx" || got["vs"].Server.Url != "https://vs.example/mcp" {
		t.Fatalf("gemini, codex, vs code: %v %v %v", got["g"], got["cx"], got["vs"])
	}
	for _, n := range []string{"db", "local"} {
		if p := got[n].Server.ProjectIds; len(p) != 1 || p[0] != project.Id {
			t.Fatalf("%s is for the project: %v", n, got[n])
		}
	}
	// And it adds as it is.
	if _, err := s.CreateMcpServer(ctx, got["web"].Server); err != nil {
		t.Fatal(err)
	}
}
