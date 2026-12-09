package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// TestMain lets the test binary stand in for an MCP server on stdio: it says back each request's
// method and tool, fails the tool named "fail", answers "slow" only once a "release" comes, and
// ends at "die".
func TestMain(m *testing.M) {
	if os.Getenv("INABA_GATE_TEST_SERVER") == "" {
		os.Exit(m.Run())
	}
	var held []string
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		_ = json.Unmarshal(lines.Bytes(), &msg)
		reply := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"got":"%s %s"}}`, msg.ID, msg.Method, msg.Params.Name)
		failed := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"its own error"}],"isError":true,"got":"failed"}}`, msg.ID)
		switch {
		case msg.Method == "release":
			for _, r := range held {
				fmt.Println(r)
			}
			held = nil
		case msg.Params.Name == "die":
			os.Exit(3)
		case msg.Params.Name == "slow":
			held = append(held, failed)
		case msg.Params.Name == "fail":
			fmt.Println(failed)
		case len(msg.ID) > 0:
			fmt.Println(reply)
		}
	}
}

// gated is an agent's end of a gate before the stand-in server, with who has the browser to set.
type gated struct {
	t       *testing.T
	taken   atomic.Bool
	to      io.WriteCloser
	answers *bufio.Reader
	ended   chan error
}

func gate(t *testing.T) *gated {
	g := &gated{t: t, ended: make(chan error, 1)}
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if g.taken.Load() {
			_, _ = io.WriteString(w, controlUser)
		}
	}))
	t.Cleanup(control.Close)
	t.Setenv("INABA_GATE_TEST_SERVER", "1")
	toGate, agentOut := io.Pipe()
	agentIn, fromGate := io.Pipe()
	go func() {
		g.ended <- RunGate(context.Background(), control.URL, []string{os.Args[0]}, toGate, fromGate)
		fromGate.Close()
	}()
	// A test that fails before it hangs up still ends the server.
	t.Cleanup(func() { agentOut.Close() })
	g.to, g.answers = agentOut, bufio.NewReader(agentIn)
	return g
}

func (g *gated) send(line string) {
	g.t.Helper()
	if _, err := io.WriteString(g.to, line+"\n"); err != nil {
		g.t.Fatal(err)
	}
}

func (g *gated) call(id, tool string) {
	g.t.Helper()
	g.send(`{"jsonrpc":"2.0","id":` + id + `,"method":"tools/call","params":{"name":"` + tool + `"}}`)
}

// next is the next answer: its id, what the server said it got, and the texts of a failed tool's.
func (g *gated) next() (id, got string, texts []string) {
	g.t.Helper()
	line, err := g.answers.ReadString('\n')
	if err != nil {
		g.t.Fatal(err)
	}
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Result struct {
			Got     string `json:"got"`
			IsError bool   `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		g.t.Fatalf("%s: %v", line, err)
	}
	if msg.Result.IsError != (len(msg.Result.Content) > 0) {
		g.t.Fatalf("a tool's answer says and fails, or neither: %s", line)
	}
	for _, c := range msg.Result.Content {
		texts = append(texts, c.Text)
	}
	return string(msg.ID), strings.TrimSpace(msg.Result.Got), texts
}

// A tool called while a person has the browser is answered that they have it and never reaches the
// server; anything else passes, and so does a tool once the browser is given back. A tool that fails
// while they have it, as one they took the browser under does, says so before its own error.
func TestToolsForATakenBrowserAreAnswered(t *testing.T) {
	g := gate(t)
	g.call("1", "click")
	if id, got, texts := g.next(); id != "1" || got != "tools/call click" || texts != nil {
		t.Fatalf("a tool on a free browser: %s %q %q", id, got, texts)
	}
	g.call("2", "fail")
	if id, got, texts := g.next(); id != "2" || got != "failed" || !slices.Equal(texts, []string{"its own error"}) {
		t.Fatalf("a tool failing on a free browser: %s %q %q", id, got, texts)
	}

	g.taken.Store(true)
	g.call(`"three"`, "click")
	if id, got, texts := g.next(); id != `"three"` || got != "" || !slices.Equal(texts, []string{takenMessage}) {
		t.Fatalf("a tool on a taken browser: %s %q %q", id, got, texts)
	}
	g.send(`{"jsonrpc":"2.0","id":4,"method":"tools/list"}`)
	if id, got, texts := g.next(); id != "4" || got != "tools/list" || texts != nil {
		t.Fatalf("what is not a tool, on a taken browser: %s %q %q", id, got, texts)
	}

	// Called on a free browser, taken before it failed: what else the answer holds stays.
	g.taken.Store(false)
	g.call("5", "slow")
	g.send(`{"jsonrpc":"2.0","id":6,"method":"tools/list"}`)
	if id, _, _ := g.next(); id != "6" {
		t.Fatalf("behind a running tool: %s", id)
	}
	g.taken.Store(true)
	g.send(`{"jsonrpc":"2.0","method":"release"}`)
	if id, got, texts := g.next(); id != "5" || got != "failed" || !slices.Equal(texts, []string{takenLateMessage, "its own error"}) {
		t.Fatalf("a tool the browser was taken under: %s %q %q", id, got, texts)
	}

	g.taken.Store(false)
	g.call("7", "click")
	if id, got, texts := g.next(); id != "7" || got != "tools/call click" || texts != nil {
		t.Fatalf("a tool on a browser given back: %s %q %q", id, got, texts)
	}
	// The agent hanging up ends the server.
	g.to.Close()
	select {
	case err := <-g.ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the gate outlived its agent")
	}
}

// A server that ends takes the gate with it, though the agent has not hung up: it is how the agent sees it gone.
func TestTheGateEndsWithItsServer(t *testing.T) {
	g := gate(t)
	g.call("1", "die")
	select {
	case err := <-g.ended:
		if err == nil {
			t.Fatal("a server that failed ended the gate without an error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the gate outlived its server")
	}
}

// The proxy says who has a thread's browser, at the address the agent's tools are given, and starts none to say it.
func TestTheProxySaysWhoHasTheBrowser(t *testing.T) {
	s := &service{token: "tok", dir: t.TempDir(), browsers: map[string]*instance{}, keyOf: map[string]string{}}
	proxy := httptest.NewServer(s.proxy())
	t.Cleanup(proxy.Close)
	s.listener = proxy.Listener
	defer func(was []string) { Gate = was }(Gate)
	Gate = []string{"/bin/inaba", GateCommand}
	servers := s.mcpFor(&inabav1.Thread{Id: "t1"}, nil)
	if len(servers) != 1 || servers[0].Command != "/bin/inaba" || len(servers[0].Args) < 5 ||
		!slices.Equal(servers[0].Args[:1], []string{GateCommand}) || !slices.Equal(servers[0].Args[2:5], []string{"npx", "-y", playwrightMCP}) {
		t.Fatalf("the agent's browser tools behind the gate: %+v", servers)
	}
	control := servers[0].Args[1]
	who := func(address string) (int, string) {
		t.Helper()
		res, err := http.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := who(control); code != http.StatusOK || body != "" || len(s.browsers) != 0 {
		t.Fatalf("a thread with no browser: %d %q, %d browsers", code, body, len(s.browsers))
	}
	in := &instance{}
	s.browsers["t1"] = in
	_ = in.agentActs(context.Background(), "t1")
	if _, body := who(control); body != "" {
		t.Fatalf("the agent's browser: %q", body)
	}
	in.mu.Lock()
	in.setControl(inabav1.BrowserControl_BROWSER_CONTROL_USER)
	in.mu.Unlock()
	if _, body := who(control); body != controlUser {
		t.Fatalf("a person's browser: %q", body)
	}
	if code, _ := who(strings.Replace(control, "/tok/", "/other/", 1)); code != http.StatusNotFound {
		t.Fatalf("without the token: %d", code)
	}
}

// An agent's command that has waited out takenWait for a person has its connection dropped, and
// what waited with it; one the person kept a moment goes on.
func TestAnAgentKeptWaitingIsDropped(t *testing.T) {
	defer func(was time.Duration) { takenWait = was }(takenWait)
	takenWait = 300 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reached := make(chan string, 8)
	chrome := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			_, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			reached <- string(data)
		}
	}))
	t.Cleanup(chrome.Close)
	in := &instance{debug: strings.TrimPrefix(chrome.URL, "http://")}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		(&service{}).relay(w, r, in, "t1", "/devtools/browser/x")
	}))
	t.Cleanup(proxy.Close)
	take := func(c inabav1.BrowserControl) {
		in.mu.Lock()
		in.setControl(c)
		in.mu.Unlock()
	}
	const acts = `{"id":1,"method":"Page.navigate","params":{"url":"about:blank"}}`
	dial := func() *websocket.Conn {
		t.Helper()
		agent, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(proxy.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { agent.CloseNow() })
		if err := agent.Write(ctx, websocket.MessageText, []byte(acts)); err != nil {
			t.Fatal(err)
		}
		return agent
	}

	take(inabav1.BrowserControl_BROWSER_CONTROL_USER)
	agent := dial()
	time.Sleep(takenWait / 6)
	take(inabav1.BrowserControl_BROWSER_CONTROL_UNSPECIFIED)
	select {
	case got := <-reached:
		if got != acts {
			t.Fatalf("the browser got %s", got)
		}
	case <-ctx.Done():
		t.Fatal("a command waited a moment never went")
	}

	take(inabav1.BrowserControl_BROWSER_CONTROL_USER)
	agent = dial()
	if _, _, err := agent.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("an agent kept waiting was not dropped: %v", err)
	}
	take(inabav1.BrowserControl_BROWSER_CONTROL_UNSPECIFIED)
	select {
	case got := <-reached:
		t.Fatalf("what waited with a dropped agent went on: %s", got)
	case <-time.After(100 * time.Millisecond):
	}
	if in.controlNow() != inabav1.BrowserControl_BROWSER_CONTROL_UNSPECIFIED {
		t.Fatalf("a dropped agent has the browser: %v", in.controlNow())
	}
}
