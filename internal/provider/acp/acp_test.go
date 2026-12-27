package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/coder/acp-go-sdk"

	"google.golang.org/protobuf/types/known/structpb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/pkg/provider"
)

func providerConfig(t *testing.T, resume string) provider.Config {
	return provider.Config{Cwd: t.TempDir(), NativeSessionID: resume}
}

// The test binary doubles as the agent under test.
func TestMain(m *testing.M) {
	if f := os.Getenv("INABA_FAKE_SPAWNS"); f != "" {
		// Each start of the fake agent, counted for the tests of falling back to v1.
		if out, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = out.WriteString("x")
			out.Close()
		}
	}
	switch os.Getenv("INABA_FAKE_ACP") {
	case "1":
		fakeAgent()
		return
	case "2":
		fakeAgent2()
		return
	}
	os.Exit(m.Run())
}

// FakeProvider is the fake agent as a Provider; the host tests use it too.
func fakeProvider(t *testing.T) *Provider {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return &Provider{Name: "fake", Command: []string{exe}, Env: []string{"INABA_FAKE_ACP=1"}}
}

func TestDiscoverOptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		new  func(*testing.T) *Provider
	}{
		{name: "v1", new: fakeProvider},
		{name: "v2", new: fakeProvider2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			options, err := tc.new(t).DiscoverOptions(ctx)
			if err != nil || len(options) == 0 || options[0].Category != "model" ||
				options[0].Value != "opus" || len(options[0].Choices) == 0 {
				t.Fatalf("initial session options: %v, %v", options, err)
			}
		})
	}
}

type recorder struct {
	mu     sync.Mutex
	events []*inabav1.Event
	notify chan struct{}
}

func (r *recorder) emit(e *inabav1.Event) {
	r.mu.Lock()
	r.events = append(r.events, e)
	r.mu.Unlock()
	select {
	case r.notify <- struct{}{}:
	default:
	}
}

func (r *recorder) waitFor(t *testing.T, match func(*inabav1.Event) bool) *inabav1.Event {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		r.mu.Lock()
		for _, e := range r.events {
			if match(e) {
				r.mu.Unlock()
				return e
			}
		}
		r.mu.Unlock()
		select {
		case <-r.notify:
		case <-deadline:
			t.Fatal("event did not arrive")
		}
	}
}

func TestTurnWithPermissionAndUnknownUpdate(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	ctx := context.Background()
	sess, err := fakeProvider(t).Open(ctx, providerConfig(t, ""), rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if sess.NativeSessionID() != "s1" {
		t.Fatalf("native session id = %q", sess.NativeSessionID())
	}

	done := make(chan string, 1)
	go func() {
		stop, err := sess.Prompt(ctx, provider.Prompt{Text: "hi"})
		if err != nil {
			t.Error(err)
		}
		done <- stop
	}()
	req := rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetPermissionRequest() != nil }).GetPermissionRequest()
	if req.Title != "Run ls" || len(req.Options) != 1 || req.Options[0].Id != "yes" {
		t.Fatalf("permission request = %v", req)
	}
	if err := sess.Respond(ctx, req.RequestId, "yes"); err != nil {
		t.Fatal(err)
	}
	if stop := <-done; stop != "end_turn" {
		t.Fatalf("stop reason = %q", stop)
	}

	// The last update may land just after the turn's answer; wait for it, then read under the lock.
	rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetRaw().GetMethod() == "session/update" })
	var text string
	var tool, raw, resolved bool
	rec.mu.Lock()
	for _, e := range rec.events {
		text += e.GetTextDelta().GetText()
		tool = tool || e.GetToolCall().GetId() == "t1"
		raw = raw || e.GetRaw().GetMethod() == "session/update"
		resolved = resolved || e.GetPermissionResolved().GetOptionId() == "yes"
	}
	// Raw below waits for updates still being delivered, which take the lock.
	rec.mu.Unlock()
	if text != "helloselected:yes" || !tool || !raw || !resolved {
		t.Fatalf("text=%q tool=%v raw=%v resolved=%v", text, tool, raw, resolved)
	}

	echoed, err := sess.(interface {
		Raw(context.Context, string, json.RawMessage) (json.RawMessage, error)
	}).Raw(ctx, "_inaba/echo", json.RawMessage(`{"a":1}`))
	if err != nil || string(echoed) != `{"a":1}` {
		t.Fatalf("raw = %s, %v", echoed, err)
	}
}

func TestInterruptEndsTurn(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	ctx := context.Background()
	sess, err := fakeProvider(t).Open(ctx, providerConfig(t, ""), rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	done := make(chan string, 1)
	go func() {
		stop, _ := sess.Prompt(ctx, provider.Prompt{Text: "hang"})
		done <- stop
	}()
	time.Sleep(50 * time.Millisecond)
	if err := sess.Interrupt(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case stop := <-done:
		if stop != "cancelled" {
			t.Fatalf("stop reason = %q", stop)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not end")
	}
}

func TestLoadDoesNotReplayHistory(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	sess, err := fakeProvider(t).Open(context.Background(), providerConfig(t, "s-old"), rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if sess.NativeSessionID() != "s-old" || len(rec.events) != 0 {
		t.Fatalf("id=%q events=%v", sess.NativeSessionID(), rec.events)
	}
}

func TestSessionOptionsAreReportedAndSet(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	ctx := context.Background()
	sess, err := fakeProvider(t).Open(ctx, providerConfig(t, ""), rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	latest := func() []*inabav1.SessionOption {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		for i := len(rec.events) - 1; i >= 0; i-- {
			if o := rec.events[i].GetOptionsChanged(); o != nil {
				return o.Options
			}
		}
		return nil
	}
	opts := latest()
	if len(opts) != 2 || opts[0].Id != "model" || opts[0].Value != "opus" || opts[0].Category != "model" ||
		len(opts[0].Choices) != 2 || opts[0].Choices[1].Value != "haiku" || opts[0].Choices[1].Group != "Small" ||
		!opts[1].Boolean || opts[1].Value != "false" {
		t.Fatalf("options at start = %v", opts)
	}
	set := sess.(interface {
		SetOption(context.Context, string, string) error
	})
	if err := set.SetOption(ctx, "model", "haiku"); err != nil {
		t.Fatal(err)
	}
	if got := latest()[0].Value; got != "haiku" {
		t.Fatalf("model after set = %q", got)
	}
	if err := set.SetOption(ctx, "fast", "true"); err != nil {
		t.Fatal(err)
	}
	if got := latest()[1].Value; got != "true" {
		t.Fatalf("fast after set = %q", got)
	}
}

func TestPromptWithImagesAndFilesReportsCommandsAndUsage(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	ctx := context.Background()
	sess, err := fakeProvider(t).Open(ctx, providerConfig(t, ""), rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	cmds := rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetCommandsChanged() != nil }).GetCommandsChanged().Commands
	if len(cmds) != 2 || cmds[0].Name != "review" || cmds[0].Hint != "what to look at" || cmds[1].Hint != "" {
		t.Fatalf("commands = %v", cmds)
	}
	_, err = sess.Prompt(ctx, provider.Prompt{Text: "look", Images: []provider.Image{{MimeType: "image/png", Data: []byte("hi")}}, Files: []string{"/w/a b.go"}})
	if err != nil {
		t.Fatal(err)
	}
	usage := rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetUsageChanged() != nil }).GetUsageChanged().Usage
	if usage.Used != 1200 || usage.Size != 200000 || usage.Cost != 0.25 || usage.Currency != "USD" {
		t.Fatalf("usage = %v", usage)
	}
	got := rec.waitFor(t, func(e *inabav1.Event) bool { return strings.Contains(e.GetTextDelta().GetText(), "image") }).GetTextDelta().Text
	if got != "image:image/pngaGk= resource_link:file:///w/a%20b.go" {
		t.Fatalf("the agent got %q", got)
	}
}

func TestPlanUpdates(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	ctx := context.Background()
	sess, err := fakeProvider(t).Open(ctx, providerConfig(t, ""), rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if _, err := sess.Prompt(ctx, provider.Prompt{Text: "plan"}); err != nil {
		t.Fatal(err)
	}
	// The turn's token counts come back with its end.
	if u := sess.(provider.TurnUsageReporter).LastTurnUsage(); u.GetInputTokens() != 120 || u.GetOutputTokens() != 30 || u.GetCachedReadTokens() != 7 || u.GetTotalTokens() != 157 {
		t.Fatalf("turn usage = %v", u)
	}
	plan := rec.waitFor(t, func(e *inabav1.Event) bool {
		p := e.GetPlan()
		return p != nil && p.Entries[1].Status == "completed"
	}).GetPlan()
	if len(plan.Entries) != 2 || plan.Entries[0].Content != "Read the code" || plan.Entries[0].Priority != "high" {
		t.Fatalf("plan = %v", plan)
	}
}

func TestSessionGetsMCPServers(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	ctx := context.Background()
	cfg := providerConfig(t, "")
	cfg.MCPServers = []provider.MCPServer{
		{Name: "browser", Command: "npx", Args: []string{"@playwright/mcp", "--headless"}, Env: map[string]string{"B": "2", "A": "1"}},
		{Name: "docs", URL: "https://mcp.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer t"}},
	}
	sess, err := fakeProvider(t).Open(ctx, cfg, rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if _, err := sess.Prompt(ctx, provider.Prompt{Text: "mcp"}); err != nil {
		t.Fatal(err)
	}
	got := rec.waitFor(t, func(e *inabav1.Event) bool { return strings.HasPrefix(e.GetTextDelta().GetText(), "mcp:") }).GetTextDelta().Text
	if got != "mcp: browser=npx @playwright/mcp --headless A=1 B=2; docs=https://mcp.example.com/mcp" {
		t.Fatalf("the agent got %q", got)
	}
}

func TestHTTPServersAreBridgedForAgentsWithoutHTTP(t *testing.T) {
	saved := MCPBridge
	t.Cleanup(func() { MCPBridge = saved })
	servers := []provider.MCPServer{{Name: "tools", URL: "http://127.0.0.1:1/x/mcp", Headers: map[string]string{"Authorization": "Bearer t"}}, {Name: "cmd", Command: "c"}}

	if got := mcpServers(servers, sdk.McpCapabilities{Http: true}); len(got) != 2 || got[0].Http == nil || got[0].Http.Url != servers[0].URL {
		t.Fatalf("an agent with HTTP gets the address: %+v", got)
	}
	MCPBridge = nil
	if got := mcpServers(servers, sdk.McpCapabilities{}); len(got) != 1 || got[0].Stdio.Name != "cmd" {
		t.Fatalf("with no bridge, the HTTP server is left out: %+v", got)
	}
	MCPBridge = []string{"/bin/inaba", "mcp-bridge"}
	got := mcpServers(servers, sdk.McpCapabilities{})
	b := got[0].Stdio
	if len(got) != 2 || b == nil || b.Command != "/bin/inaba" || strings.Join(b.Args, " ") != "mcp-bridge http://127.0.0.1:1/x/mcp" ||
		len(b.Env) != 1 || b.Env[0].Name != "INABA_MCP_HEADERS" || b.Env[0].Value != `{"Authorization":"Bearer t"}` {
		t.Fatalf("bridged for an agent without HTTP: %+v", b)
	}
}

// A check starts the agent and reads what it says of itself; a missing command fails it.
func TestCheck(t *testing.T) {
	got, err := fakeProvider(t).Check(context.Background())
	if err != nil || got.Name != "fake-agent" || got.Version != "1.2.3" {
		t.Fatalf("check: %+v %v", got, err)
	}
	if _, err := (&Provider{Name: "gone", Command: []string{"inaba-no-such-agent"}}).Check(context.Background()); err == nil {
		t.Fatal("a missing agent checked fine")
	}
}

func TestFileURI(t *testing.T) {
	path, want := "/a b/c.txt", "file:///a%20b/c.txt"
	if runtime.GOOS == "windows" {
		path, want = `C:\a b\c.txt`, "file:///C:/a%20b/c.txt"
	}
	if got := fileURI(path); got != want {
		t.Fatalf("%s, want %s", got, want)
	}
}

// A thread's language reaches an agent that takes the client's instructions, named so it
// need not know the tag, and the modules' instructions after it; a thread with neither adds nothing.
func TestLanguageIsToldToTheAgent(t *testing.T) {
	for _, c := range []struct{ language, instructions, want string }{
		{"ko", "", "system: Talk to the user in Korean (ko):"},
		{"", "", "system: "},
		{"", "Run the tests.", "system: Run the tests."},
		{"ko", "Run the tests.", "system: Talk to the user in Korean (ko):"},
	} {
		rec := &recorder{notify: make(chan struct{}, 1)}
		cfg := providerConfig(t, "")
		cfg.Language, cfg.Instructions = c.language, c.instructions
		sess, err := fakeProvider(t).Open(context.Background(), cfg, rec.emit)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: "system"}); err != nil {
			t.Fatal(err)
		}
		rec.waitFor(t, func(e *inabav1.Event) bool { return strings.HasPrefix(e.GetTextDelta().GetText(), "system:") })
		rec.mu.Lock()
		var text string
		for _, e := range rec.events {
			text += e.GetTextDelta().GetText()
		}
		rec.mu.Unlock()
		sess.Close()
		if !strings.HasPrefix(text, c.want) || (c.language == "" && text != c.want) || (c.instructions != "" && !strings.HasSuffix(text, "|"+c.instructions) && c.language != "") {
			t.Errorf("language %q: the agent was told %q", c.language, text)
		}
	}
}

// Claude Code is asked to spare background subagents on a turn's stop, and a task the agent sends to the
// background is stopped by its own id.
func TestBackgroundTasksAreStoppedByTheirID(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	p := fakeProvider(t)
	p.Env = append(p.Env, "CLAUDE_CONFIG_DIR="+t.TempDir())
	sess, err := p.Open(context.Background(), providerConfig(t, ""), rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	stopper := sess.(provider.BackgroundStopper)
	if got := stopper.StopTaskPrompt("bg1", "sleep"); got != "" {
		t.Fatalf("a call with no task gave %q", got)
	}
	for _, text := range []string{"claude", "background"} {
		if _, err := sess.Prompt(context.Background(), provider.Prompt{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	got := rec.waitFor(t, func(e *inabav1.Event) bool { return strings.HasPrefix(e.GetTextDelta().GetText(), "claude:") })
	if text := got.GetTextDelta().GetText(); text != `claude: {"options":{"perTaskStopAffordance":true}}` {
		t.Fatalf("the agent was given %s", text)
	}
	rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetToolCall().GetBackground() != "" })
	if ask := stopper.StopTaskPrompt("bg1", "sleep"); !strings.Contains(ask, "TaskStop (task_id task7)") {
		t.Fatalf("asked %q", ask)
	}
}

// An agent's own sessions are listed newest first across pages, and one taken up from elsewhere brings
// its conversation in: the person's messages whole, then the answers.
func TestImportingASession(t *testing.T) {
	p := fakeProvider(t)
	cwd := t.TempDir()
	list, err := p.Sessions(context.Background(), cwd)
	if err != nil || len(list) != 2 || list[0].ID != "s-new" || list[1].ID != "s-old" || list[1].Title != "Fix the build" || list[1].Cwd != cwd {
		t.Fatalf("sessions: %+v %v", list, err)
	}
	rec := &recorder{notify: make(chan struct{}, 1)}
	cfg := providerConfig(t, "s-old")
	cfg.Replay = true
	sess, err := p.Open(context.Background(), cfg, rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if said := conversation(t, rec); said != "user:old question|agent:old history|user:later question|agent:later answer" {
		t.Fatalf("imported history: %v", said)
	}
}

// A long session comes in whole: its replay, written faster than the SDK decodes it, as an agent
// reading it from a file does, must not overflow the SDK's queue of 1024 and cut the agent off.
func TestImportingALongSession(t *testing.T) {
	const updates = 3000
	var n atomic.Int64
	s := &session{emit: func(*inabav1.Event) { n.Add(1) }, pending: map[string]chan answer{}, booleans: map[string]bool{}, watching: map[string]bool{}, closed: make(chan struct{})}
	toAgent, fromClient := io.Pipe()
	fromAgent, toClient := io.Pipe()
	s.conn = sdk.NewClientSideConnection(client{s}, fromClient, s.updatesOut(fromAgent))
	large := strings.Repeat("x", 16<<10)
	go func() {
		in := bufio.NewReader(toAgent)
		for {
			line, err := in.ReadBytes('\n')
			if err != nil {
				return
			}
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			_ = json.Unmarshal(line, &req)
			switch req.Method {
			case "initialize":
				fmt.Fprintf(toClient, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}}`+"\n", req.ID)
			case "session/load":
				var out bytes.Buffer
				for i := range updates {
					text := "."
					if i%10 == 0 {
						text = large
					}
					fmt.Fprintf(&out, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%q}}}}`+"\n", text)
				}
				fmt.Fprintf(&out, `{"jsonrpc":"2.0","id":%s,"result":{}}`+"\n", req.ID)
				_, _ = toClient.Write(out.Bytes())
			}
		}
	}()
	defer toClient.Close()
	if _, err := s.initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn.LoadSession(context.Background(), sdk.LoadSessionRequest{SessionId: "s1", Cwd: t.TempDir(), McpServers: []sdk.McpServer{}}); err != nil {
		t.Fatalf("a long session: %v", err)
	}
	if n.Load() != updates {
		t.Fatalf("%d of its %d updates came in before the answer", n.Load(), updates)
	}
}

// A thread back from the agent's CLI brings in what was said there: what follows the turns it holds, told by
// the agent's ids or else the words. Where the session no longer has a held turn, taken back elsewhere, the
// thread is told so first, and the rest comes in from there.
func TestCatchingUpOnASession(t *testing.T) {
	const all = "user:old question|agent:old history|user:later question|agent:later answer"
	for _, c := range []struct {
		name   string
		held   []provider.HeldTurn
		want   string
		rewind int
	}{
		{"by its words", []provider.HeldTurn{{Text: "old question"}}, "user:later question|agent:later answer", -1},
		{"by the answer's id", []provider.HeldTurn{{Text: "said otherwise here", IDs: []string{"a1"}}}, "user:later question|agent:later answer", -1},
		{"holding none", nil, all, -1},
		{"taken back to the start", []provider.HeldTurn{{Text: "another question", IDs: []string{"a9"}}}, all, 0},
		{"taken back past one", []provider.HeldTurn{{Text: "old question"}, {Text: "a question since taken back"}}, "user:later question|agent:later answer", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := &recorder{notify: make(chan struct{}, 1)}
			cfg := providerConfig(t, "s-old")
			rewound := -1
			cfg.CatchUp, cfg.Held, cfg.Rewind = true, c.held, func(held int) { rewound = held }
			sess, err := fakeProvider(t).Open(context.Background(), cfg, rec.emit)
			if err != nil {
				t.Fatal(err)
			}
			defer sess.Close()
			if said := conversation(t, rec); said != c.want || rewound != c.rewind {
				t.Errorf("brought in %v, rewound at %d", said, rewound)
			}
		})
	}
}

// conversation is what a session brought in, once its last answer has come.
func conversation(t *testing.T, rec *recorder) string {
	rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetTextDelta().GetText() == "later answer" })
	rec.mu.Lock()
	defer rec.mu.Unlock()
	var said []string
	for _, e := range rec.events {
		if m := e.GetUserMessage(); m != nil {
			said = append(said, "user:"+m.Text)
		} else if d := e.GetTextDelta(); d != nil {
			said = append(said, "agent:"+d.Text)
		}
	}
	return strings.Join(said, "|")
}

// A form the agent asks to fill in becomes a FormRequest; accepted answers, a decline and a cancel go back as such.
func TestForm(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	ctx := context.Background()
	sess, err := fakeProvider(t).Open(ctx, providerConfig(t, ""), rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	done := make(chan error, 1)
	go func() {
		_, err := sess.Prompt(ctx, provider.Prompt{Text: "ask"})
		done <- err
	}()
	seen := map[string]bool{}
	next := func() *inabav1.FormRequest {
		r := rec.waitFor(t, func(e *inabav1.Event) bool {
			return e.GetFormRequest() != nil && !seen[e.GetFormRequest().RequestId]
		}).GetFormRequest()
		seen[r.RequestId] = true
		return r
	}
	first := next()
	if first.Message != "Which one?" || first.Schema.GetFields()["properties"].GetStructValue().GetFields()["question_0"] == nil {
		t.Fatalf("form = %v", first)
	}
	answers, _ := structpb.NewStruct(map[string]any{"question_0": "B", "question_0_custom": "because"})
	if err := sess.(provider.FormAnswerer).AnswerForm(ctx, first.RequestId, "accept", answers); err != nil {
		t.Fatal(err)
	}
	if err := sess.Respond(ctx, next().RequestId, "decline"); err != nil {
		t.Fatal(err)
	}
	if err := sess.Respond(ctx, next().RequestId, ""); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var text string
	var resolved []string
	rec.mu.Lock()
	for _, e := range rec.events {
		text += e.GetTextDelta().GetText()
		if r := e.GetPermissionResolved(); r != nil {
			resolved = append(resolved, r.OptionId+":"+r.GetContent().GetFields()["question_0"].GetStringValue())
		}
	}
	rec.mu.Unlock()
	want := `accept={"action":"accept","content":{"question_0":"B","question_0_custom":"because"}};decline={"action":"decline"};cancel={"action":"cancel"};`
	if text != want {
		t.Fatalf("the agent got %s", text)
	}
	if strings.Join(resolved, ",") != "accept:B,decline:,:" {
		t.Fatalf("resolved %v", resolved)
	}
}

// Plans by id, a notice and a page to open come through as their own events.
func TestPlansNoticeAndPage(t *testing.T) {
	rec := &recorder{notify: make(chan struct{}, 1)}
	ctx := context.Background()
	sess, err := fakeProvider(t).Open(ctx, providerConfig(t, ""), rec.emit)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	done := make(chan error, 1)
	go func() {
		_, err := sess.Prompt(ctx, provider.Prompt{Text: "extras"})
		done <- err
	}()
	page := rec.waitFor(t, func(e *inabav1.Event) bool { return e.GetFormRequest() != nil }).GetFormRequest()
	if page.Url != "https://example.com/auth" || page.Message != "Sign in" || page.Schema != nil {
		t.Fatalf("page = %v", page)
	}
	if err := sess.Respond(ctx, page.RequestId, "accept"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var plans []string
	var notice *inabav1.Notice
	var text string
	rec.mu.Lock()
	for _, e := range rec.events {
		if p := e.GetPlan(); p != nil {
			plans = append(plans, fmt.Sprintf("%s:%d:%s:%v", p.Id, len(p.Entries), p.Markdown, p.Removed))
		}
		if n := e.GetNotice(); n != nil {
			notice = n
		}
		text += e.GetTextDelta().GetText()
	}
	rec.mu.Unlock()
	if strings.Join(plans, ",") != "plan:1::false,approved:0:# Do it:false,plan:0::true" {
		t.Fatalf("plans %v", plans)
	}
	if notice.GetSeverity() != "warning" || notice.GetTitle() != "Limit" || notice.GetDescription() != "about to run out" {
		t.Fatalf("notice %v", notice)
	}
	if text != `{"action":"accept"}` {
		t.Fatalf("the agent got %s", text)
	}
}

// Suggested prompts are read off the line the SDK has no type for; read back in a replay, they are dropped.
func TestPromptSuggestions(t *testing.T) {
	var got []*inabav1.Event
	s := &session{emit: func(e *inabav1.Event) { got = append(got, e) }}
	line := []byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"prompt_suggestions_update","suggestions":[{"prompt":[{"type":"text","text":"run the tests"}]},{"prompt":[]}]}}}` + "\n")
	if !s.onSuggestions(line) || len(got) != 1 || strings.Join(got[0].GetPromptSuggestions().GetSuggestions(), "|") != "run the tests" {
		t.Fatalf("got %v", got)
	}
	s.replaying = true
	if !s.onSuggestions(line) || len(got) != 1 {
		t.Fatalf("a replay suggested %v", got)
	}
	if s.onSuggestions([]byte(`{"method":"session/update","params":{"update":{"sessionUpdate":"plan"}}}`)) {
		t.Fatal("took another update")
	}
}

// A line too long for the SDK ends the connection, and the relay feeding it does not stay blocked.
func TestOverlongLineDoesNotStrandTheRelay(t *testing.T) {
	ctx := context.Background()
	sess, err := fakeProvider(t).Open(ctx, providerConfig(t, ""), func(*inabav1.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := sess.Prompt(ctx, provider.Prompt{Text: "flood"})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the turn ended cleanly over a broken connection")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the turn did not end")
	}
	sess.Close()
	for deadline := time.Now().Add(5 * time.Second); ; {
		buf := make([]byte, 1<<20)
		if !bytes.Contains(buf[:runtime.Stack(buf, true)], []byte("updatesOut.func")) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the relay goroutine is still running")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A request withdrawn because its call ended is gone: a late answer finds nothing to answer.
func TestWithdrawnRequestTakesNoAnswer(t *testing.T) {
	var id string
	s := &session{pending: map[string]chan answer{}, emit: func(e *inabav1.Event) {
		if r := e.GetPermissionRequest(); r != nil {
			id = r.RequestId
		}
		if r := e.GetFormRequest(); r != nil {
			id = r.RequestId
		}
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.onPermission(ctx, sdk.RequestPermissionRequest{})
	if err := s.Respond(ctx, id, "yes"); err == nil || !strings.Contains(err.Error(), "no pending request") {
		t.Fatalf("late answer to a permission: %v", err)
	}
	if _, err := s.onForm(ctx, sdk.CreateElicitationForm{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Respond(ctx, id, "accept"); err == nil || !strings.Contains(err.Error(), "no pending request") {
		t.Fatalf("late answer to a form: %v", err)
	}
	if len(s.pending) != 0 {
		t.Fatalf("pending left: %v", s.pending)
	}
}

// A compaction comes through as its start and its end, the end with the summary streamed before it or given whole.
func TestCompaction(t *testing.T) {
	var got []string
	s := &session{summaries: map[sdk.CompactionId]string{}, emit: func(e *inabav1.Event) {
		c := e.GetCompaction()
		got = append(got, c.GetId()+":"+c.GetStatus()+":"+c.GetSummary()+":"+c.GetError())
	}}
	for _, u := range []string{
		`{"sessionUpdate":"compaction_update","compactionId":"c1","status":"in_progress"}`,
		`{"sessionUpdate":"compaction_summary_chunk","compactionId":"c1","content":{"type":"text","text":"we "}}`,
		`{"sessionUpdate":"compaction_summary_chunk","compactionId":"c1","content":{"type":"text","text":"did it"}}`,
		`{"sessionUpdate":"compaction_update","compactionId":"c1","status":"completed"}`,
		`{"sessionUpdate":"compaction_update","compactionId":"c2","status":"completed","summary":[{"type":"text","text":"whole"}]}`,
		`{"sessionUpdate":"compaction_update","compactionId":"c3","status":"failed","error":"too long"}`,
	} {
		if !s.onUpdateLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s1","update":` + u + `}}` + "\n")) {
			t.Fatalf("not taken: %s", u)
		}
	}
	if want := "c1:in_progress::,c1:completed:we did it:,c2:completed:whole:,c3:failed::too long"; strings.Join(got, ",") != want {
		t.Fatalf("got %v", got)
	}
}
