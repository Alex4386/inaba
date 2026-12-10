package browser

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/testdir"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

type idleAgent struct{}

func (idleAgent) ID() string { return "idle" }
func (idleAgent) Open(context.Context, provider.Config, provider.Emit) (provider.Session, error) {
	return idleSession{}, nil
}

type idleSession struct{}

func (idleSession) NativeSessionID() string                                 { return "n" }
func (idleSession) Prompt(context.Context, provider.Prompt) (string, error) { return "end_turn", nil }
func (idleSession) Interrupt(context.Context) error                         { return nil }
func (idleSession) Respond(context.Context, string, string) error           { return nil }
func (idleSession) Close() error                                            { return nil }

// A page that shows what is done to it in its title.
const testPage = `<!doctype html><title>start</title>
<style>body{margin:0} button{position:absolute;left:0;top:0;width:200px;height:100px} input{position:absolute;left:0;top:200px;width:200px;height:40px}</style>
<button onclick="document.title='clicked'">click</button>
<input oninput="document.title='typed:'+this.value">`

func TestABrowserForEachThread(t *testing.T) {
	if _, ok := launcher.LookPath(); !ok && os.Getenv("INABA_BROWSER") == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	if _, err := exec.LookPath("npx"); err != nil {
		t.Skip("no Node on this machine")
	}
	ctx := rpc.Trusted(context.Background())
	h := host.New(idleAgent{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	s, err := newService(h, h, module.DataDir(h.DataDir()), module.Store{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	if err := h.Contribute([]module.Contribution{s.contribution()}); err != nil {
		t.Fatal(err)
	}
	handler, _ := h.Handler()
	api := httptest.NewServer(handler)
	t.Cleanup(api.Close)
	client := inabav1connect.NewBrowserServiceClient(connect.NewClient(connecthttp.NewTransport(api.Client(), api.URL)))
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery == "passkey" {
			w.Write([]byte(`<title>start</title><script>setTimeout(() => navigator.credentials.get({publicKey: {challenge: new Uint8Array(16), timeout: 600000}}).then(() => document.title = "signed", e => document.title = "passkey:" + e.name), 300)</script>`))
			return
		}
		if r.URL.RawQuery == "dialog" {
			w.Write([]byte(`<title>start</title><script>setTimeout(() => { document.title = "typed:" + prompt("name?", "x") }, 300)</script>`))
			return
		}
		w.Write([]byte(testPage))
	}))
	t.Cleanup(site.Close)

	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "idle", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.OpenBrowser(ctx, &inabav1.OpenBrowserRequest{ThreadId: "nope"}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("a browser for no thread: %v", err)
	}
	st, err := client.Navigate(ctx, &inabav1.NavigateRequest{ThreadId: th.Id, Url: site.URL})
	if err != nil || len(st.Pages) != 1 || st.Pages[0].Url != site.URL+"/" {
		t.Fatalf("navigate: %v %v", st, err)
	}
	page := st.Pages[0].Id
	titled := func(want string) {
		t.Helper()
		for range 100 {
			st, _ := client.OpenBrowser(ctx, &inabav1.OpenBrowserRequest{ThreadId: th.Id})
			if len(st.GetPages()) > 0 && st.Pages[0].Title == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("the page's title never became %q", want)
	}
	titled("start")

	// What a person sees: a picture of the page, with the viewport size to aim by.
	watchCtx, stopWatching := context.WithCancel(ctx)
	frames, err := client.WatchPage(watchCtx, &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: page, MaxWidth: 640})
	if err != nil {
		t.Fatal(err)
	}
	frame, err := picture(frames.Receive)
	if err != nil || len(frame.Jpeg) < 100 || string(frame.Jpeg[:2]) != "\xff\xd8" || frame.ViewportWidth < 100 || frame.PageId != page {
		t.Fatalf("frame: %d bytes, %vx%v, %v", len(frame.GetJpeg()), frame.GetViewportWidth(), frame.GetViewportHeight(), err)
	}

	// What a person does: click, then type into the field.
	// Each click says whether a text field then has focus, for a phone's keyboard.
	click := func(x, y float64) *bool {
		t.Helper()
		var res *inabav1.BrowserInputResponse
		for _, kind := range []string{"pressed", "released"} {
			if res, err = client.Input(ctx, &inabav1.BrowserInputRequest{ThreadId: th.Id, PageId: page, Event: &inabav1.BrowserInputRequest_Mouse{Mouse: &inabav1.MouseInput{Type: kind, X: x, Y: y, Button: "left", Clicks: 1}}}); err != nil {
				t.Fatal(err)
			}
		}
		return res.Editing
	}
	if e := click(50, 50); e == nil || *e {
		t.Fatalf("a button clicked reads as editing %v", e)
	}
	titled("clicked")
	if e := click(50, 220); e == nil || !*e {
		t.Fatalf("a text field clicked reads as editing %v", e)
	}
	if _, err := client.Input(ctx, &inabav1.BrowserInputRequest{ThreadId: th.Id, PageId: page, Event: &inabav1.BrowserInputRequest_Text{Text: "hi"}}); err != nil {
		t.Fatal(err)
	}
	titled("typed:hi")
	// A change shows: a new frame arrives after the input.
	if _, err := picture(frames.Receive); err != nil {
		t.Fatalf("no frame after the change: %v", err)
	}

	// A page's own dialog, which nothing shows headless: its watchers are told, and answer it.
	if _, err := client.Navigate(ctx, &inabav1.NavigateRequest{ThreadId: th.Id, PageId: page, Url: site.URL + "/?dialog"}); err != nil {
		t.Fatal(err)
	}
	for {
		f, err := frames.Receive()
		if err != nil {
			t.Fatal("no dialog came:", err)
		}
		if d := f.Dialog; d != nil {
			if d.Type != "prompt" || d.Message != "name?" || d.DefaultPrompt != "x" {
				t.Fatalf("dialog: %v", d)
			}
			break
		}
	}
	if _, err := client.AnswerDialog(ctx, &inabav1.AnswerDialogRequest{ThreadId: th.Id, PageId: page, Accept: true, PromptText: "inaba"}); err != nil {
		t.Fatal(err)
	}
	titled("typed:inaba")
	if _, err := client.AnswerDialog(ctx, &inabav1.AnswerDialogRequest{ThreadId: th.Id, PageId: page, Accept: true}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("answering no dialog: %v", err)
	}
	// A passkey request the browser would ask about, unseen: told as the page's dialog, and cancelled as a
	// person would. WebAuthn takes a domain, not an address.
	if _, err := client.Navigate(ctx, &inabav1.NavigateRequest{ThreadId: th.Id, PageId: page, Url: strings.Replace(site.URL, "127.0.0.1", "localhost", 1) + "/?passkey"}); err != nil {
		t.Fatal(err)
	}
	for {
		f, err := frames.Receive()
		if err != nil {
			t.Fatal("no passkey request came:", err)
		}
		if f.Dialog.GetType() == passkeyDialog {
			break
		}
	}
	if _, err := client.AnswerDialog(ctx, &inabav1.AnswerDialogRequest{ThreadId: th.Id, PageId: page}); err != nil {
		t.Fatal(err)
	}
	titled("passkey:NotAllowedError")
	for {
		f, err := frames.Receive()
		if err != nil {
			t.Fatal("the passkey request stayed:", err)
		}
		if f.Dialog == nil {
			break
		}
	}
	// Back as it was, for what follows.
	if _, err := client.Navigate(ctx, &inabav1.NavigateRequest{ThreadId: th.Id, PageId: page, Url: site.URL}); err != nil {
		t.Fatal(err)
	}
	titled("start")
	click(50, 220)
	if _, err := client.Input(ctx, &inabav1.BrowserInputRequest{ThreadId: th.Id, PageId: page, Event: &inabav1.BrowserInputRequest_Text{Text: "hi"}}); err != nil {
		t.Fatal(err)
	}
	titled("typed:hi")
	stopWatching()

	// Hangul, as an input method composes it: shown in place, then committed.
	input := func(e any) {
		t.Helper()
		req := &inabav1.BrowserInputRequest{ThreadId: th.Id, PageId: page}
		switch v := e.(type) {
		case *inabav1.BrowserInputRequest_Composition:
			req.Event = v
		case *inabav1.BrowserInputRequest_Text:
			req.Event = v
		case *inabav1.BrowserInputRequest_Key:
			req.Event = v
		}
		if _, err := client.Input(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []string{"ㅎ", "하", "한"} {
		input(&inabav1.BrowserInputRequest_Composition{Composition: c})
	}
	titled("typed:hi한")
	input(&inabav1.BrowserInputRequest_Text{Text: "한"})
	for _, c := range []string{"ㄱ", "그", "글"} {
		input(&inabav1.BrowserInputRequest_Composition{Composition: c})
	}
	input(&inabav1.BrowserInputRequest_Text{Text: "글"})
	titled("typed:hi한글")
	// A shortcut headless Chrome only follows as an editing command.
	input(&inabav1.BrowserInputRequest_Key{Key: &inabav1.KeyInput{Type: "down", Key: "a", Code: "KeyA", KeyCode: 65, Modifiers: 2, Commands: []string{"selectAll"}}})
	input(&inabav1.BrowserInputRequest_Key{Key: &inabav1.KeyInput{Type: "up", Key: "a", Code: "KeyA", KeyCode: 65, Modifiers: 2}})
	input(&inabav1.BrowserInputRequest_Text{Text: "x"})
	titled("typed:x")

	// Japanese: romaji becomes kana as it is typed, then the kana become kanji.
	input(&inabav1.BrowserInputRequest_Key{Key: &inabav1.KeyInput{Type: "down", Key: "a", Code: "KeyA", KeyCode: 65, Modifiers: 2, Commands: []string{"selectAll"}}})
	for _, c := range []string{"n", "に", "にh", "にほ", "にほn", "にほん"} {
		input(&inabav1.BrowserInputRequest_Composition{Composition: c})
	}
	titled("typed:にほん")
	input(&inabav1.BrowserInputRequest_Composition{Composition: "日本"})
	input(&inabav1.BrowserInputRequest_Text{Text: "日本"})
	titled("typed:日本")

	// Chinese pinyin: the letters show while they are typed, then the characters chosen replace them.
	for _, c := range []string{"z", "zh", "zho", "zhon", "zhong", "zhong w", "zhong we", "zhong wen"} {
		input(&inabav1.BrowserInputRequest_Composition{Composition: c})
	}
	titled("typed:日本zhong wen")
	input(&inabav1.BrowserInputRequest_Text{Text: "中文"})
	titled("typed:日本中文")
	// A composition given up leaves nothing behind.
	input(&inabav1.BrowserInputRequest_Composition{Composition: "ㅎ"})
	input(&inabav1.BrowserInputRequest_Composition{Composition: ""})
	input(&inabav1.BrowserInputRequest_Text{Text: "!"})
	titled("typed:日本中文!")

	// The window takes the size it is shown at, and the page lays itself out for it.
	for _, size := range [][2]uint32{{600, 400}, {1000, 700}} {
		watching, stop := context.WithCancel(ctx)
		sized, err := client.WatchPage(watching, &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: page, WindowWidth: size[0], WindowHeight: size[1]})
		if err != nil {
			stop()
			t.Fatal(err)
		}
		f, err := picture(sized.Receive)
		// Ended before any check can fail, so a failure does not leave the stream holding the server open.
		stop()
		if err != nil || f.ViewportWidth != float64(size[0]) || f.ViewportHeight != float64(size[1]) {
			t.Fatalf("at %v the page is %vx%v: %v", size, f.GetViewportWidth(), f.GetViewportHeight(), err)
		}
	}
	// A phone's panel, narrower than Chrome lets a window be: the page is wider, and as much taller, its shape kept.
	{
		watching, stop := context.WithCancel(ctx)
		sized, err := client.WatchPage(watching, &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: page, WindowWidth: 400, WindowHeight: 800})
		if err != nil {
			stop()
			t.Fatal(err)
		}
		f, err := picture(sized.Receive)
		for err == nil && f.ViewportWidth == 1000 {
			f, err = picture(sized.Receive)
		}
		stop()
		if err != nil || f.ViewportWidth < 400 || math.Abs(f.ViewportHeight/f.ViewportWidth-2) > 0.02 {
			t.Fatalf("at a phone's 400x800 the page is %vx%v: %v", f.GetViewportWidth(), f.GetViewportHeight(), err)
		}
	}

	// Two viewers of the page, as two tabs on one thread: both see it, neither ends the other's picture.
	firstCtx, stopFirst := context.WithCancel(ctx)
	first, err := client.WatchPage(firstCtx, &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: page})
	if err != nil {
		stopFirst()
		t.Fatal(err)
	}
	if _, err := picture(first.Receive); err != nil {
		stopFirst()
		t.Fatalf("first viewer: %v", err)
	}
	secondCtx, stopSecond := context.WithCancel(ctx)
	second, err := client.WatchPage(secondCtx, &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: page})
	if err != nil {
		stopFirst()
		stopSecond()
		t.Fatal(err)
	}
	if _, err := picture(second.Receive); err != nil {
		stopFirst()
		stopSecond()
		t.Fatalf("second viewer: %v", err)
	}
	// A change reaches both.
	if _, err := client.Input(ctx, &inabav1.BrowserInputRequest{ThreadId: th.Id, PageId: page, Event: &inabav1.BrowserInputRequest_Mouse{Mouse: &inabav1.MouseInput{Type: "moved", X: 3, Y: 3}}}); err != nil {
		t.Fatal(err)
	}
	_, err1 := picture(first.Receive)
	_, err2 := picture(second.Receive)
	stopFirst()
	stopSecond()
	if err1 != nil || err2 != nil {
		t.Fatalf("after a change: first %v, second %v", err1, err2)
	}
	// With both gone, the page stops streaming.
	for range 50 {
		s.mu.Lock()
		left := len(s.casts)
		s.mu.Unlock()
		if left == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.mu.Lock()
	if len(s.casts) != 0 {
		s.mu.Unlock()
		t.Fatal("a page nobody watches is still streaming")
	}
	s.mu.Unlock()

	// What the agent's Playwright does: discover the browser through the proxy and drive it.
	mcp := s.mcpFor(th, nil)
	args := strings.Join(mcp[0].Args, " ")
	endpoint := mcp[0].Args[slices.Index(mcp[0].Args, "--cdp-endpoint")+1]
	if mcp[0].Command != "npx" || !strings.HasPrefix(endpoint, "http://127.0.0.1:") || !strings.Contains(args, "--output-dir "+filepath.Join(s.dir, th.Id+"-output")) {
		t.Fatalf("mcp server: %+v", mcp)
	}
	res, err := http.Get(endpoint + "/json/version/")
	if err != nil {
		t.Fatal(err)
	}
	var version struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	json.NewDecoder(res.Body).Decode(&version)
	res.Body.Close()
	if !strings.HasPrefix(version.WebSocketDebuggerURL, "ws://127.0.0.1:") || !strings.Contains(version.WebSocketDebuggerURL, "/"+th.Id+"/devtools/browser/") {
		t.Fatalf("discovery: %+v", version)
	}
	// A proper handshake key, as Playwright sends: rod's own is "nil", which the proxy's WebSocket refuses.
	devtools, err := cdp.StartWithURL(ctx, version.WebSocketDebuggerURL, http.Header{"Sec-WebSocket-Key": {"dGhlIHNhbXBsZSBub25jZQ=="}})
	if err != nil {
		t.Fatalf("connecting through the proxy: %v", err)
	}
	agent := rod.New().Client(devtools)
	if err := agent.Connect(); err != nil {
		t.Fatalf("connecting through the proxy: %v", err)
	}
	pages, err := agent.Pages()
	if err != nil || len(pages) != 1 || pages[0].MustInfo().Title != "typed:日本中文!" {
		t.Fatalf("what the agent sees: %v %v", pages, err)
	}

	// Using the browser, the agent has it: a person's clicks are refused, and so is a new window size.
	controlOf := func() inabav1.BrowserControl {
		t.Helper()
		st, err := client.OpenBrowser(ctx, &inabav1.OpenBrowserRequest{ThreadId: th.Id})
		if err != nil {
			t.Fatal(err)
		}
		return st.Control
	}
	// Looking round, as Playwright does by itself whenever a tab or frame appears, is not using it.
	if c := controlOf(); c != inabav1.BrowserControl_BROWSER_CONTROL_UNSPECIFIED {
		t.Fatalf("after the agent only looked, the browser is %v", c)
	}
	if _, err := pages[0].Eval(`() => document.title`); err != nil {
		t.Fatal(err)
	}
	if c := controlOf(); c != inabav1.BrowserControl_BROWSER_CONTROL_AGENT {
		t.Fatalf("after the agent's commands the browser is %v", c)
	}
	if _, err := client.Input(ctx, &inabav1.BrowserInputRequest{ThreadId: th.Id, PageId: page, Event: &inabav1.BrowserInputRequest_Text{Text: "x"}}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("typing while the agent has the browser: %v", err)
	}
	watchAgent, stopAgent := context.WithCancel(ctx)
	beside, err := client.WatchPage(watchAgent, &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: page, WindowWidth: 500, WindowHeight: 300})
	if err != nil {
		stopAgent()
		t.Fatal(err)
	}
	told, err := beside.Receive()
	f, err2 := picture(beside.Receive)
	stopAgent()
	if err != nil || err2 != nil || told.Control != inabav1.BrowserControl_BROWSER_CONTROL_AGENT || f.ViewportWidth == 500 {
		t.Fatalf("watching while the agent works: told %v, page %vx%v, %v %v", told.GetControl(), f.GetViewportWidth(), f.GetViewportHeight(), err, err2)
	}

	// Taken from it, the agent's next command waits until it is given back.
	if st, err := client.SetBrowserControl(ctx, &inabav1.SetBrowserControlRequest{ThreadId: th.Id, Control: inabav1.BrowserControl_BROWSER_CONTROL_USER}); err != nil || st.Control != inabav1.BrowserControl_BROWSER_CONTROL_USER {
		t.Fatalf("taking control: %v %v", st, err)
	}
	// A viewport the agent's Playwright gave the page gives way to the window a person sizes it to.
	if err := (proto.EmulationSetDeviceMetricsOverride{Width: 390, Height: 844, DeviceScaleFactor: 1}).Call(pages[0]); err != nil {
		t.Fatal(err)
	}
	// No narrower than 500: Chrome on Windows makes no window narrower.
	for _, size := range [][2]uint32{{640, 420}, {520, 700}} {
		watching, stop := context.WithCancel(ctx)
		sized, err := client.WatchPage(watching, &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: page, WindowWidth: size[0], WindowHeight: size[1]})
		if err != nil {
			stop()
			t.Fatal(err)
		}
		f, err := picture(sized.Receive)
		stop()
		if err != nil || f.ViewportWidth != float64(size[0]) || f.ViewportHeight != float64(size[1]) {
			t.Fatalf("emulated by the agent, at %v the page is %vx%v: %v", size, f.GetViewportWidth(), f.GetViewportHeight(), err)
		}
	}
	if _, err := client.Input(ctx, &inabav1.BrowserInputRequest{ThreadId: th.Id, PageId: page, Event: &inabav1.BrowserInputRequest_Mouse{Mouse: &inabav1.MouseInput{Type: "moved", X: 1, Y: 1}}}); err != nil {
		t.Fatalf("a person with control: %v", err)
	}
	answered := make(chan error, 1)
	go func() {
		_, err := pages[0].Eval(`() => 1`)
		answered <- err
	}()
	select {
	case err := <-answered:
		t.Fatalf("the agent went on while a person had the browser: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	// Behind the waiting command, Playwright's bookkeeping still goes through: what it sends for a new tab or
	// process, which Chrome holds paused until it does, and the person's page with it.
	looked := make(chan error, 1)
	go func() {
		_, err := proto.TargetGetTargets{}.Call(agent)
		looked <- err
	}()
	select {
	case err := <-looked:
		if err != nil {
			t.Fatalf("the agent's bookkeeping behind a waiting command: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the agent's bookkeeping waited behind a command held for the person")
	}
	if _, err := client.SetBrowserControl(ctx, &inabav1.SetBrowserControlRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-answered:
		if err != nil {
			t.Fatalf("the agent's waiting command: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent's command never went once the browser was given back")
	}
	// Where the agent puts the mouse is shown to whoever watches the page.
	cursorCtx, stopCursor := context.WithCancel(ctx)
	watched, err := client.WatchPage(cursorCtx, &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: page})
	if err != nil {
		stopCursor()
		t.Fatal(err)
	}
	if err := pages[0].Mouse.MoveTo(proto.Point{X: 57, Y: 63}); err != nil {
		stopCursor()
		t.Fatal(err)
	}
	var seen *inabav1.AgentCursor
	for range 50 {
		f, err := watched.Receive()
		if err != nil {
			break
		}
		if c := f.AgentCursor; c != nil && c.X == 57 && c.Y == 63 {
			seen = c
			break
		}
	}
	stopCursor()
	if seen == nil {
		t.Fatal("the agent's mouse never showed")
	}

	// Its turn over, the agent lets go.
	s.turnEnded(th.Id)
	if c := controlOf(); c != inabav1.BrowserControl_BROWSER_CONTROL_UNSPECIFIED {
		t.Fatalf("after the agent's turn the browser is %v", c)
	}
	agent.Close()
	if res, _ := http.Get(strings.Replace(endpoint, s.token, "wrong", 1) + "/json/version"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("the proxy without its token answered %d", res.StatusCode)
	}

	// A deleted thread's browser goes, profile and all.
	profile := filepath.Join(s.dir, th.Id)
	if _, err := os.Stat(profile); err != nil {
		t.Fatalf("no profile: %v", err)
	}
	if _, err := h.DeleteThread(ctx, &inabav1.DeleteThreadRequest{ThreadId: th.Id}); err != nil {
		t.Fatal(err)
	}
	// Heard of at once, not at the next look round.
	for i := 0; ; i++ {
		s.mu.Lock()
		running := len(s.browsers)
		s.mu.Unlock()
		_, statErr := os.Stat(profile)
		if running == 0 && os.IsNotExist(statErr) {
			break
		}
		if i == 100 {
			t.Fatalf("a deleted thread's browser: %d running, profile: %v", running, statErr)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// The threads of a project set to share one browser get the same browser, with the switches
	// chosen; deleting one of them leaves it to the other.
	proj, err := h.CreateProject(ctx, &inabav1.CreateProjectRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// Settings are for those who look after the host: a caller inaba-server vouched no such permission for is refused.
	if _, err := client.SaveBrowserSettings(ctx, &inabav1.BrowserSettings{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("settings saved without the hosts permission: %v", err)
	}
	if _, err := s.SaveBrowserSettings(ctx, &inabav1.BrowserSettings{
		Defaults: &inabav1.BrowserProfile{Flags: []string{"--user-agent=host-default"}},
		Projects: map[string]*inabav1.BrowserProfile{proj.Id: {Sharing: inabav1.BrowserSharing_BROWSER_SHARING_PROJECT, Flags: []string{"user-agent=project-agent"}}},
	}); err != nil {
		t.Fatal(err)
	}
	one, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "idle", ProjectId: proj.Id})
	two, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "idle", ProjectId: proj.Id})
	a, err := s.open(ctx, one.Id)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.open(ctx, two.Id)
	if err != nil || a != b {
		t.Fatalf("a project's threads share one browser: %v, same %v", err, a == b)
	}
	// The project's switch replaces the host's of the same name.
	ua, err := a.browser.MustPage("about:blank").Eval(`() => navigator.userAgent`)
	if err != nil || ua.Value.Str() != "project-agent" {
		t.Fatalf("the project's user-agent switch: %v %v", ua, err)
	}
	if _, err := h.DeleteThread(ctx, &inabav1.DeleteThreadRequest{ThreadId: one.Id}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if again, err := s.open(ctx, two.Id); err != nil || again != a {
		t.Fatalf("the shared browser after one thread went: %v, same %v", err, again == a)
	}
}

// Someone in the thread who watches its browser's list sees the pages its agent opens and closes as it does, and
// whose agent has it, without the watching starting a browser.
func TestAWatcherSeesTheAgentsPages(t *testing.T) {
	if _, ok := launcher.LookPath(); !ok && os.Getenv("INABA_BROWSER") == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	if _, err := exec.LookPath("npx"); err != nil {
		t.Skip("no Node on this machine")
	}
	ctx := rpc.Trusted(context.Background())
	h := host.New(idleAgent{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	s, err := newService(h, h, module.DataDir(h.DataDir()), module.Store{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	if err := h.Contribute([]module.Contribution{s.contribution()}); err != nil {
		t.Fatal(err)
	}
	handler, _ := h.Handler()
	api := httptest.NewServer(handler)
	t.Cleanup(api.Close)
	client := inabav1connect.NewBrowserServiceClient(connect.NewClient(connecthttp.NewTransport(api.Client(), api.URL)))
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(testPage)) }))
	t.Cleanup(site.Close)
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "idle", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}

	watching, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	list, err := client.WatchBrowser(watching, &inabav1.WatchBrowserRequest{ThreadId: th.Id})
	if err != nil {
		t.Fatal(err)
	}
	first, err := list.Receive()
	if err != nil || len(first.Pages) != 0 || s.running(th.Id) != nil {
		t.Fatalf("before any browser: %v %v, running %v", first, err, s.running(th.Id) != nil)
	}
	until := func(what string, ok func(*inabav1.BrowserState) bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			st, err := list.Receive()
			if err != nil {
				t.Fatalf("waiting for %s: %v", what, err)
			}
			if ok(st) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s within 2s; last %v", what, st)
			}
		}
	}

	// The agent connects as its Playwright does, through the proxy, and opens a page.
	endpoint := s.endpoint(th.Id)
	res, err := http.Get(endpoint + "/json/version/")
	if err != nil {
		t.Fatal(err)
	}
	var version struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	json.NewDecoder(res.Body).Decode(&version)
	res.Body.Close()
	devtools, err := cdp.StartWithURL(ctx, version.WebSocketDebuggerURL, http.Header{"Sec-WebSocket-Key": {"dGhlIHNhbXBsZSBub25jZQ=="}})
	if err != nil {
		t.Fatal(err)
	}
	agent := rod.New().Client(devtools)
	if err := agent.Connect(); err != nil {
		t.Fatal(err)
	}
	opened, err := proto.TargetCreateTarget{URL: site.URL + "/?x"}.Call(agent)
	if err != nil {
		t.Fatal(err)
	}
	until("the agent's page", func(st *inabav1.BrowserState) bool {
		return slices.ContainsFunc(st.Pages, func(p *inabav1.BrowserPage) bool { return p.Id == string(opened.TargetID) && p.Url == site.URL+"/?x" }) &&
			st.Control == inabav1.BrowserControl_BROWSER_CONTROL_AGENT && st.AgentThread == th.Id
	})
	if _, err := (proto.TargetCloseTarget{TargetID: opened.TargetID}).Call(agent); err != nil {
		t.Fatal(err)
	}
	until("the page gone", func(st *inabav1.BrowserState) bool {
		return !slices.ContainsFunc(st.Pages, func(p *inabav1.BrowserPage) bool { return p.Id == string(opened.TargetID) })
	})
}

func TestStaleProfileLocksAreCleared(t *testing.T) {
	for name, c := range map[string]struct {
		holder string
		stays  bool
	}{
		"its browser is gone":    {"somehost-999999", false},
		"its browser still runs": {"somehost-" + strconv.Itoa(os.Getpid()), true},
	} {
		profile := t.TempDir()
		lock := filepath.Join(profile, "SingletonLock")
		os.Symlink(c.holder, lock)
		os.Symlink("123", filepath.Join(profile, "SingletonCookie"))
		clearStaleLock(profile)
		if _, err := os.Lstat(lock); (err == nil) != c.stays {
			t.Errorf("%s: lock left = %v", name, err == nil)
		}
	}
}

func TestAStoppedModuleStartsNoBrowser(t *testing.T) {
	if _, ok := launcher.LookPath(); !ok && os.Getenv("INABA_BROWSER") == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	if _, err := exec.LookPath("npx"); err != nil {
		t.Skip("no Node on this machine")
	}
	ctx := rpc.Trusted(context.Background())
	h := host.New(idleAgent{})
	t.Cleanup(h.Close)
	th, _ := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "idle", Cwd: t.TempDir()})
	s, err := newService(h, h, "", module.Store{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.stop()
	// A call that arrives as the module stops, as from a viewer still open, starts nothing.
	if _, err := s.OpenBrowser(ctx, &inabav1.OpenBrowserRequest{ThreadId: th.Id}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("open after stop: %v", err)
	}
	if len(s.browsers) != 0 {
		t.Fatal("a browser started after the module stopped")
	}
}

// picture is the next frame with a picture in it, past those that only say who has the browser.
func picture(receive func() (*inabav1.PageFrame, error)) (*inabav1.PageFrame, error) {
	for {
		f, err := receive()
		if err != nil || len(f.Jpeg) > 0 {
			return f, err
		}
	}
}

// A login kept in a session cookie outlives its browser stopping, and a reset signs the profile out.
func TestProfilesKeepLoginsUntilReset(t *testing.T) {
	if _, ok := launcher.LookPath(); !ok && os.Getenv("INABA_BROWSER") == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "kept", Path: "/"}) // no expiry: a session cookie
		}
		w.Write([]byte("<title>ok</title>"))
	}))
	t.Cleanup(site.Close)
	s := &service{dir: t.TempDir(), settings: &inabav1.BrowserSettings{}, browsers: map[string]*instance{}, keyOf: map[string]string{}, starting: map[string]chan struct{}{}}
	p := plan{key: profileKey + "main"}
	cookie := func(in *instance) string {
		t.Helper()
		cookies, err := in.browser.GetCookies()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cookies {
			if c.Name == "sid" {
				return c.Value
			}
		}
		return ""
	}
	in, err := s.launch(p)
	if err != nil {
		t.Fatal(err)
	}
	in.browser.MustPage(site.URL + "/login").MustWaitLoad()
	in.close()
	if in, err = s.launch(p); err != nil {
		t.Fatal(err)
	}
	if got := cookie(in); got != "kept" {
		in.close()
		t.Fatalf("the session cookie after a restart: %q", got)
	}
	s.browsers[p.key] = in
	if _, err := s.DeleteBrowserProfile(rpc.Trusted(context.Background()), &inabav1.DeleteBrowserProfileRequest{Profile: "main"}); err != nil {
		t.Fatal(err)
	}
	if s.browsers[p.key] != nil {
		t.Fatal("the reset profile's browser still runs")
	}
	if in, err = s.launch(p); err != nil {
		t.Fatal(err)
	}
	defer in.close()
	if got := cookie(in); got != "" {
		t.Fatalf("the cookie after a reset: %q", got)
	}
}

// On a thread someone else drives, a person watches its running browser as it is, but does not start it or size its
// window to their own screen.
func TestADrivenThreadsBrowserIsWatched(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	// Before the server closes, which waits on the streams.
	defer cancel()
	h := host.New(idleAgent{})
	t.Cleanup(h.Close)
	s, err := newService(h, h, module.DataDir(testdir.New(t)), module.Store{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	if err := h.Contribute([]module.Contribution{s.contribution()}); err != nil {
		t.Fatal(err)
	}
	handler, _ := h.Handler()
	api := httptest.NewServer(handler)
	t.Cleanup(api.Close)
	transport := connecthttp.NewTransport(api.Client(), api.URL)
	client := inabav1connect.NewBrowserServiceClient(connect.NewClient(transport))
	as := func(user, permissions string) context.Context {
		cctx, info := connect.NewClientContext(ctx)
		info.RequestHeader().Set(rpc.UserHeader, user)
		info.RequestHeader().Set(rpc.PermissionsHeader, permissions)
		return cctx
	}
	th, _ := h.CreateThread(rpc.Trusted(ctx), &inabav1.CreateThreadRequest{Provider: "idle", Cwd: testdir.New(t)})
	alerts := inabav1connect.NewAlertServiceClient(connect.NewClient(transport))
	if _, err := alerts.SetSeats(ctx, &inabav1.SetSeatsRequest{Seq: 1, Drivers: map[string]string{th.Id: "alice"}}); err != nil {
		t.Fatal(err)
	}
	// The first picture says the size of the page as the window has it.
	watch := func(user string, width uint32) (*inabav1.PageFrame, error) {
		frames, err := client.WatchPage(as(user, ""), &inabav1.WatchPageRequest{ThreadId: th.Id, WindowWidth: width, WindowHeight: 600})
		if err != nil {
			return nil, err
		}
		return picture(frames.Receive)
	}

	if _, err := watch("bob", 500); connect.CodeOf(err) != connect.CodePermissionDenied || s.running(th.Id) != nil {
		t.Fatalf("someone else started the driven thread's browser: %v", err)
	}
	if _, ok := launcher.LookPath(); !ok && os.Getenv("INABA_BROWSER") == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	first, err := watch("alice", 900)
	if err != nil {
		t.Fatalf("the driver's browser: %v", err)
	}
	// A new page has nowhere to go back or forward to, and says so.
	if first.CanGoBack == nil || first.GetCanGoBack() || first.CanGoForward == nil || first.GetCanGoForward() {
		t.Fatalf("a new page's history: back %v, forward %v", first.CanGoBack, first.CanGoForward)
	}
	if again, err := watch("bob", 500); err != nil || again.ViewportWidth != first.ViewportWidth {
		t.Fatalf("someone else watching the running browser: %v, %v wide, not %v", err, again.GetViewportWidth(), first.ViewportWidth)
	}
	// Back goes back, from a page to the one before, and then there is somewhere to go forward to.
	for _, to := range []string{"data:text/html,one", "data:text/html,two"} {
		if _, err := client.Navigate(as("alice", ""), &inabav1.NavigateRequest{ThreadId: th.Id, Url: to}); err != nil {
			t.Fatalf("going to %s: %v", to, err)
		}
	}
	if _, err := client.Navigate(as("alice", ""), &inabav1.NavigateRequest{ThreadId: th.Id, Action: "back"}); err != nil {
		t.Fatalf("going back: %v", err)
	}
	watching, stopWatching := context.WithTimeout(as("alice", ""), 15*time.Second)
	defer stopWatching()
	back, err := client.WatchPage(watching, &inabav1.WatchPageRequest{ThreadId: th.Id, WindowWidth: 900, WindowHeight: 600})
	if err != nil {
		t.Fatal(err)
	}
	// The picture from before may come first, and one painted as the history moves, before Chrome counts it.
	f, err := picture(back.Receive)
	for err == nil && (f.Url != "data:text/html,one" || !f.GetCanGoForward()) {
		f, err = picture(back.Receive)
	}
	if err != nil || !f.GetCanGoForward() || !f.GetCanGoBack() {
		t.Fatalf("after going back: %v, back %v, forward %v", err, f.GetCanGoBack(), f.GetCanGoForward())
	}
	// Back to the blank page the browser began with, as well.
	if _, err := client.Navigate(as("alice", ""), &inabav1.NavigateRequest{ThreadId: th.Id, Action: "back"}); err != nil {
		t.Fatalf("going back to the blank page: %v", err)
	}
	in := s.running(th.Id)
	// A page's developer tools open in a page of their own, Chrome's own, which find the page they are for.
	inspected, err := client.Navigate(as("alice", ""), &inabav1.NavigateRequest{ThreadId: th.Id, Url: "data:text/html,<title>inspected</title>", NewPage: true})
	if err != nil || inspected.Opened == "" {
		t.Fatalf("a page to inspect: %v, %v", inspected, err)
	}
	tools, err := client.Navigate(as("alice", ""), &inabav1.NavigateRequest{ThreadId: th.Id, PageId: inspected.Opened, Action: "devtools"})
	if err != nil || tools.Opened == "" || tools.Opened == inspected.Opened || len(tools.Pages) != 3 {
		t.Fatalf("opening the developer tools: %v, %v", tools, err)
	}
	for _, p := range tools.Pages {
		if p.Devtools != (p.Id == tools.Opened) {
			t.Fatalf("the pages that are developer tools: %v", tools.Pages)
		}
	}
	// Its title names the page once it has: its address, a data: one here.
	const found = "DevTools - data:text/html,<title>inspected</title>"
	title := ""
	for ; title != found && ctx.Err() == nil; time.Sleep(50 * time.Millisecond) {
		all, err := pageTargets(in.browser)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range all {
			if string(p.TargetID) == tools.Opened {
				title = p.Title
			}
		}
	}
	if title != found {
		t.Fatalf("the developer tools never found their page: %q", title)
	}
	// In a window of their own, they leave the page in front of its own: it runs on, and has a picture, beside them.
	page, err := pageFrom(in.browser, proto.TargetTargetID(inspected.Opened))
	if err != nil {
		t.Fatal(err)
	}
	if shown, err := page.Eval(`() => document.visibilityState`); err != nil || shown.Value.Str() != "visible" {
		t.Fatalf("the inspected page beside its developer tools: %v, %v", shown, err)
	}
	// They are a person's to use while the agent has the browser, where its pages are not.
	in.agentActs(ctx, th.Id)
	moved := &inabav1.BrowserInputRequest_Mouse{Mouse: &inabav1.MouseInput{Type: "moved", X: 1, Y: 1}}
	if _, err := client.Input(as("alice", ""), &inabav1.BrowserInputRequest{ThreadId: th.Id, PageId: tools.Opened, Event: moved}); err != nil {
		t.Fatalf("using the developer tools while the agent works: %v", err)
	}
	if _, err := client.Input(as("alice", ""), &inabav1.BrowserInputRequest{ThreadId: th.Id, PageId: inspected.Opened, Event: moved}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("using the agent's page while it works: %v", err)
	}
	in.agentDone(th.Id)
	if _, err := client.Navigate(as("bob", ""), &inabav1.NavigateRequest{ThreadId: th.Id, PageId: inspected.Opened, Action: "devtools"}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("someone else opening the driven thread's developer tools: %v", err)
	}
	// They close with their page, having nothing left to show.
	if _, err := client.Navigate(as("alice", ""), &inabav1.NavigateRequest{ThreadId: th.Id, PageId: inspected.Opened, Action: "close"}); err != nil {
		t.Fatal(err)
	}
	for left, _ := pageTargets(in.browser); len(left) != 1 && ctx.Err() == nil; left, _ = pageTargets(in.browser) {
		time.Sleep(20 * time.Millisecond)
	}
	if left, err := pageTargets(in.browser); err != nil || len(left) != 1 {
		t.Fatalf("the pages left once the inspected one closed: %v, %v", left, err)
	}
	// A page opened behind the one shown, as a sign-in popup is, still has a picture once watched.
	behind, err := proto.TargetCreateTarget{URL: "about:blank", Background: true}.Call(in.browser)
	if err != nil {
		t.Fatal(err)
	}
	frames, err := client.WatchPage(as("alice", ""), &inabav1.WatchPageRequest{ThreadId: th.Id, PageId: string(behind.TargetID)})
	if err != nil {
		t.Fatal(err)
	}
	if f, err := picture(frames.Receive); err != nil || f.PageId != string(behind.TargetID) {
		t.Fatalf("the page behind gave no picture: %v", err)
	}
	// Another page brought over it while it is watched, as the agent's browser tools do, does not stop its picture.
	if _, err := (proto.TargetCreateTarget{URL: "about:blank"}).Call(in.browser); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Navigate(as("alice", ""), &inabav1.NavigateRequest{ThreadId: th.Id, PageId: string(behind.TargetID), Url: "data:text/html,three"}); err != nil {
		t.Fatal(err)
	}
	for f, err := picture(frames.Receive); f.GetUrl() != "data:text/html,three"; f, err = picture(frames.Receive) {
		if err != nil {
			t.Fatalf("the watched page's picture stopped once another came over it: %v", err)
		}
	}
	// With its last page closed, the browser runs on with none, and someone else is not given one to watch.
	pages, err := pageTargets(in.browser)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		if _, err := (proto.TargetCloseTarget{TargetID: p.TargetID}).Call(in.browser); err != nil {
			t.Fatal(err)
		}
	}
	// Chrome lets a closed page go a moment after it answers.
	for pages, _ := pageTargets(in.browser); len(pages) > 0 && ctx.Err() == nil; pages, _ = pageTargets(in.browser) {
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := watch("bob", 500); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("someone else was given a page in the driven thread's browser: %v", err)
	}
	if pages, err := pageTargets(in.browser); err != nil || len(pages) != 0 {
		t.Fatalf("the browser has %d pages after someone else watched it: %v", len(pages), err)
	}
}

// The agent is told to open pages in the thread's browser, not the system's, unless its project goes without it.
func TestAgentsAreToldToPreferTheThreadsBrowser(t *testing.T) {
	if got := instructionsFor(&inabav1.Thread{}, nil); got != browserInstructions {
		t.Fatalf("outside a project: %q", got)
	}
	off := &inabav1.Project{Tools: &inabav1.ProjectTools{OffModules: []string{"browser"}}}
	if got := instructionsFor(&inabav1.Thread{}, off); got != "" {
		t.Fatalf("the module off: %q", got)
	}
}

// A page another module opens for the person goes into the blank page the panel shows, not a tab behind it;
// with no blank page, into a new one.
func TestOpenPageUsesTheBlankPage(t *testing.T) {
	if _, ok := launcher.LookPath(); !ok && os.Getenv("INABA_BROWSER") == "" {
		t.Skip("no Chrome or Chromium on this machine")
	}
	ctx := rpc.Trusted(context.Background())
	h := host.New(idleAgent{})
	t.Cleanup(h.Close)
	if err := h.OpenData(filepath.Join(testdir.New(t), "inaba.db")); err != nil {
		t.Fatal(err)
	}
	s, err := newService(h, h, module.DataDir(h.DataDir()), module.Store{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(testPage)) }))
	t.Cleanup(site.Close)
	th, err := h.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "idle", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	pages := func() []*inabav1.BrowserPage {
		st, err := s.OpenBrowser(ctx, &inabav1.OpenBrowserRequest{ThreadId: th.Id})
		if err != nil {
			t.Fatal(err)
		}
		return st.Pages
	}
	if got := pages(); len(got) != 1 || got[0].Url != "about:blank" {
		t.Fatalf("a new browser: %v", got)
	}
	open := s.contribution().OpenPage
	if err := open(ctx, th.Id, site.URL+"/a"); err != nil {
		t.Fatal(err)
	}
	if got := pages(); len(got) != 1 || got[0].Url != site.URL+"/a" {
		t.Fatalf("into the blank page: %v", got)
	}
	if err := open(ctx, th.Id, site.URL+"/b"); err != nil {
		t.Fatal(err)
	}
	if got := pages(); len(got) != 2 {
		t.Fatalf("with no blank page, a new one: %v", got)
	}
}
