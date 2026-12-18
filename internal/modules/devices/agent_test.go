package devices

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

func TestAgentSessionNamesAreStable(t *testing.T) {
	a := agentSession("thread-1", "emulator-5554")
	if !regexp.MustCompile(`^inaba-[0-9a-f]{24}$`).MatchString(a) {
		t.Fatalf("session %q", a)
	}
	if a != agentSession("thread-1", "emulator-5554") || a == agentSession("thread-2", "emulator-5554") || a == agentSession("thread-1", "emulator-5556") {
		t.Fatal("a session name is not one per thread and device")
	}
}

func TestTheDeviceToolsFollowAgentAccess(t *testing.T) {
	s := &service{dir: t.TempDir(), settings: &inabav1.DevicesSettings{}, state: &inabav1.DeviceState{}}
	if err := s.startAgent(); err != nil {
		t.Fatal(err)
	}
	defer s.stopAgent()
	thread := &inabav1.Thread{Id: "t1"}
	if got := s.contribution().MCPServers(thread, nil); len(got) != 0 {
		t.Fatalf("agent access off, but the thread got %v", got)
	}
	s.settings.AgentAccess = true
	got := s.contribution().MCPServers(thread, nil)
	if len(got) != 1 {
		t.Fatalf("agent access on, but the thread got %v", got)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: got[0].URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	// A session that has the tools loses them when agent access is turned off.
	s.mu.Lock()
	s.settings.AgentAccess = false
	s.mu.Unlock()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "device_list", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || res.Content[0].(*mcp.TextContent).Text != accessOff {
		t.Fatalf("device_list with agent access off: %+v", res.Content)
	}
}

func TestTheLauncherBindsItsSessionAndRefusesWhatInabaManages(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		src := launcherSource("/node", "/entry.mjs", []string{"--session", "x"})
		for _, want := range []string{`["connect", "disconnect", "auth", "daemon"]`, `name === "device"`, "delete env.AGENT_DEVICE_CONFIG;", `const bound = ["--session","x"];`} {
			if !strings.Contains(src, want) {
				t.Errorf("the launcher lacks %s", want)
			}
		}
		t.Skip("no node to run the launcher")
	}
	daemon := httptest.NewServer(http.NotFoundHandler())
	defer daemon.Close()
	s := &service{dir: t.TempDir(), node: node}
	config := filepath.Join(s.dir, "agent-device.json")
	if err := os.WriteFile(config, []byte(`{"daemonBaseUrl":"`+daemon.URL+`","daemonAuthToken":"tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// The stand-in for agent-device prints what it was run with.
	entry := filepath.Join(s.dir, "agent-device.mjs")
	if err := os.WriteFile(entry, []byte(`console.log(JSON.stringify({args: process.argv.slice(2), config: process.env.AGENT_DEVICE_CONFIG ?? null}))`), 0o600); err != nil {
		t.Fatal(err)
	}
	launcher, err := s.bindLauncher(entry, "inaba-x", []string{"--platform", "android", "--serial", "emulator-5554", "--config", config, "--session", "inaba-x"})
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		cmd := exec.Command(launcher, args...)
		cmd.Env = append(os.Environ(), "AGENT_DEVICE_CONFIG=/elsewhere.json")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for _, refused := range [][]string{{"connect"}, {"daemon", "stop"}, {"--platform", "ios", "auth"}, {"device", "status"}} {
		if out, err := run(refused...); err == nil || !strings.Contains(out, "not available through") {
			t.Errorf("%v ran: %v, %s", refused, err, out)
		}
	}
	out, err := run("snapshot", "-i")
	if err != nil {
		t.Fatalf("snapshot: %v, %s", err, out)
	}
	var got struct {
		Args   []string `json:"args"`
		Config *string  `json:"config"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if want := "snapshot -i --platform android --serial emulator-5554 --config " + config + " --session inaba-x"; strings.Join(got.Args, " ") != want || got.Config != nil {
		t.Fatalf("ran with %v, AGENT_DEVICE_CONFIG %v", got.Args, got.Config)
	}
	// Help gets no bound flags.
	if out, err := run("help"); err != nil || strings.Contains(out, "--session") {
		t.Fatalf("help: %v, %s", err, out)
	}
}

func TestASlowOpenAnswersStartingAndACallAgainJoinsIt(t *testing.T) {
	s := &service{life: context.Background(), state: &inabav1.DeviceState{}}
	release := make(chan struct{})
	call := &openCall{done: make(chan struct{})}
	s.opening = map[string]*openCall{"th\x00dev": call}
	go func() { <-release; call.out = openOut{QuickStart: "ready"}; close(call.done) }()
	old := openBudget
	openBudget = 10 * time.Millisecond
	defer func() { openBudget = old }()
	tools := &deviceTools{s: s, thread: "th"}
	_, out, err := tools.joinOrStart(context.Background(), "dev")
	if err != nil || !out.Starting {
		t.Fatalf("first: %+v %v", out, err)
	}
	close(release)
	_, out, err = tools.joinOrStart(context.Background(), "dev")
	if err != nil || out.Starting || out.QuickStart != "ready" {
		t.Fatalf("again: %+v %v", out, err)
	}
}

func TestAnEmulatorIsFoundByItsAVDNameOnceBooted(t *testing.T) {
	s := &service{state: &inabav1.DeviceState{Devices: []*inabav1.Device{{Id: "emulator-5554", Name: "Pixel", Platform: "android", Booted: true}}}}
	if d := s.find("Pixel"); d == nil || d.Id != "emulator-5554" {
		t.Fatalf("found %v", d)
	}
}

func TestTheDeviceToolsRunTheBoundCommandWithTheirOwnWords(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node to run the launcher")
	}
	daemon := httptest.NewServer(http.NotFoundHandler())
	defer daemon.Close()
	s := &service{dir: t.TempDir(), node: node, settings: &inabav1.DevicesSettings{AgentAccess: true},
		state: &inabav1.DeviceState{Sessions: []*inabav1.DeviceSession{{ThreadId: "th", DeviceId: "emulator-5554", Agent: true}}}}
	config := filepath.Join(s.dir, "agent-device.json")
	if err := os.WriteFile(config, []byte(`{"daemonBaseUrl":"`+daemon.URL+`","daemonAuthToken":"tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(s.dir, "agent-device.mjs")
	if err := os.WriteFile(entry, []byte(`console.log(process.argv.slice(2).join(" "))`), 0o600); err != nil {
		t.Fatal(err)
	}
	session := agentSession("th", "emulator-5554")
	if _, err := s.bindLauncher(entry, session, []string{"--platform", "android", "--serial", "emulator-5554", "--config", config, "--session", session}); err != nil {
		t.Fatal(err)
	}
	tools := &deviceTools{s: s, thread: "th"}
	ctx := context.Background()
	ran := func(want string, out actOut, err error) {
		t.Helper()
		if err != nil || !strings.HasPrefix(out.Output, want+" --platform android") {
			t.Errorf("ran %q, %v; want %q", out.Output, err, want)
		}
	}
	_, out, err := tools.press(ctx, nil, pressIn{Target: "@e3"})
	ran("press @e3 --settle", out, err)
	_, out, err = tools.press(ctx, nil, pressIn{Target: "120, 48.5", DurationMs: 800})
	ran("longpress 120 48.5 800 --settle", out, err)
	_, out, err = tools.fill(ctx, nil, fillIn{Target: `label="Server"`, Text: "http://x"})
	ran(`fill label="Server" http://x --settle`, out, err)
	_, out, err = tools.launch(ctx, nil, launchIn{App: "com.example", Relaunch: true})
	ran("open com.example --relaunch", out, err)
	// A word that would read as a flag is refused, not passed.
	if _, _, err := tools.typeText(ctx, nil, typeIn{Text: "--session other"}); err == nil {
		t.Error("typed text that agent-device would read as a flag")
	}
	if _, _, err := tools.press(ctx, nil, pressIn{DeviceID: "emulator-5556", Target: "@e1"}); err == nil || !strings.Contains(err.Error(), "device_open") {
		t.Errorf("pressed on a device not open in the thread: %v", err)
	}
}
