// Package browser is the browser module: a browser on the host for each thread, which
// the thread's agent drives through Playwright MCP and people watch and use from the web.
package browser

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
	"go.uber.org/fx"
	pb "google.golang.org/protobuf/proto"
	"gorm.io/gorm"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/proc"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/pkg/module"
	"github.com/Alex4386/inaba/pkg/provider"
)

// Module is the browser module, for a host to run. It needs Chrome or Chromium on the
// host, and Node for the agent's Playwright MCP.
var Module = module.Module{
	Name:        "browser",
	Title:       "Browser",
	Description: "A browser for each thread, which its agent drives through Playwright MCP and you can watch and use. Needs Chrome or Chromium, and Node, on the host.",
	// On, as an agent that can see and use a page does more; a host without Chrome or Node
	// keeps it off by itself, saying which it lacks.
	Default: true,
	Option: fx.Options(
		fx.Provide(newService),
		module.Provide((*service).contribution),
		fx.Invoke(func(lc fx.Lifecycle, s *service) { lc.Append(fx.StartStopHook(s.start, s.stop)) }),
	),
}

const (
	// A browser no one has used for this long is stopped; its profile stays.
	idleTimeout = 30 * time.Minute
	// How often browsers are checked for being idle or their thread gone.
	reapEvery = time.Minute
	// The size of a new browser window, in CSS pixels.
	windowSize = "1280,800"
	// The Playwright MCP the agent drives the browser with.
	playwrightMCP = "@playwright/mcp@latest"
)

// instance is one thread's running browser.
type instance struct {
	launcher *launcher.Launcher
	browser  *rod.Browser
	// profile is its user data folder, where its session cookies are kept while it is stopped.
	profile string
	// debug is Chrome's DevTools address, host:port.
	debug string

	mu       sync.Mutex
	lastUsed time.Time
	// users counts what has it open now: viewers and the agent's connections.
	users int
	// Who has it, the thread whose agent last used it, and how many people watch its pages.
	control     inabav1.BrowserControl
	agentThread string
	viewers     int
	// changed is closed, and replaced, whenever control, an agent's cursor or the pointer's shape changes.
	changed chan struct{}
	// Where the agent last put the mouse, by page (target) id.
	cursors map[string]*inabav1.AgentCursor
	// Where the mouse last went on each page, the person's or the agent's, and the pointer's shape there as a CSS
	// keyword, for watchers to see.
	mice   map[string]mouseAt
	shapes map[string]string
	// The dialog each page shows and waits on, by page id.
	dialogs map[string]*inabav1.PageDialog
	// tools are the pages that are another's developer tools, by id, with the page each is for.
	tools map[string]string
	// followed are the pages whose native prompts are caught.
	followed map[proto.TargetTargetID]bool
	// unwatched gives back a taken browser once no one has watched it for a while; restarted by each who leaves.
	unwatched *time.Timer
	// emulated undoes, by page and then by the agent's session, a viewport its Playwright set in place of the window's.
	emulated map[string]map[string]func()
	// listed is rung whenever its pages or who has it change, for WatchBrowser.
	listed *bell
}

// bell wakes whoever waits on it: its channel is closed, and replaced, on each ring.
type bell struct {
	mu sync.Mutex
	c  chan struct{}
}

func (b *bell) ring() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.c != nil {
		close(b.c)
	}
	b.c = make(chan struct{})
}

// wait is a channel closed on the next ring.
func (b *bell) wait() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.c == nil {
		b.c = make(chan struct{})
	}
	return b.c
}

func (in *instance) touch(delta int) {
	in.mu.Lock()
	in.users += delta
	in.lastUsed = time.Now()
	in.mu.Unlock()
}

func (in *instance) idle() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.users <= 0 && time.Since(in.lastUsed) > idleTimeout
}

// cdpTimeout bounds one call to the browser. Chrome answering nothing (a page it never finished
// setting up, a connection that went quiet) would otherwise hold the call, and every call after it
// that waits on the same browser starting, for good.
func cdpTimeout() time.Duration {
	if d := cdpWait.Load(); d > 0 {
		return time.Duration(d)
	}
	return 15 * time.Second
}

// cdpWait is a test's shorter cdpTimeout, atomic as calls a test before it left running still read it.
var cdpWait atomic.Int64

// removeProfile removes a browser's folder. On Windows a Chrome just killed holds its files a moment
// longer, which left a deleted thread's profile behind; it is tried again for a few seconds.
func removeProfile(dir string) error {
	err := os.RemoveAll(dir)
	for i := 0; err != nil && i < 20; i++ {
		time.Sleep(250 * time.Millisecond)
		err = os.RemoveAll(dir)
	}
	return err
}

func (in *instance) close() {
	in.saveSessions()
	_ = in.browser.Close()
	in.launcher.Kill()
	// Its pages are gone with it.
	in.listed.ring()
}

type service struct {
	inabav1connect.UnimplementedBrowserServiceHandler
	threads module.Threads
	events  module.Events
	// stopFollow ends the module's hearing of deleted threads.
	stopFollow func()
	dir        string

	// The DevTools proxy the agents' Playwright MCP connects through, and the token in
	// its paths that keeps other local users out.
	listener net.Listener
	token    string

	db *gorm.DB

	mu sync.Mutex
	// browsers are the running ones, by key: a thread id, or a project's key when its threads share one.
	browsers map[string]*instance
	// keyOf is the browser each thread last used, by thread id.
	keyOf    map[string]string
	settings *inabav1.BrowserSettings
	// starting holds a thread's browser while it starts, so two callers start one.
	starting map[string]chan struct{}
	// stopped is set once the module stops; a late call must not start a browser no one will stop.
	stopped bool
	// casts are the pages being watched, by page id: one screencast each, however many watch.
	casts map[string]*cast
	// listens are the pages being listened to, by page id: one capture of its sound each, however many listen.
	listens map[string]*listening
	// listed rings when any browser's pages or control change, or one starts or stops: WatchBrowser waits on it.
	listed bell

	done chan struct{}
}

func newService(threads module.Threads, events module.Events, dataDir module.DataDir, store module.Store) (*service, error) {
	settings, err := loadSettings(store.DB)
	if err != nil {
		return nil, err
	}
	// The agent's Playwright MCP runs with npx: without it every agent would be given a tool that never starts.
	if _, err := exec.LookPath("npx"); err != nil {
		return nil, errors.New("no Node found on this host, which the agent's Playwright MCP runs with; install Node, so npx is on the PATH")
	}
	dir := filepath.Join(string(dataDir), "browser")
	if dataDir == "" {
		var err error
		if dir, err = os.MkdirTemp("", "inaba-browser-"); err != nil {
			return nil, err
		}
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return &service{threads: threads, events: events, db: store.DB, settings: settings, keyOf: map[string]string{}, dir: dir, token: hex.EncodeToString(b), browsers: map[string]*instance{}, starting: map[string]chan struct{}{}, casts: map[string]*cast{}, listens: map[string]*listening{}, done: make(chan struct{})}, nil
}

func (s *service) start() error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("could not open the DevTools proxy: %w", err)
	}
	s.listener = l
	go func() { _ = http.Serve(l, s.proxy()) }()
	go s.reap()
	stopDeletes := s.events.OnDelete(s.forget)
	// An agent has the browser until its turn ends.
	stopTurns := s.events.Follow(func(e *inabav1.Event) bool { return e.GetTurnEnded() != nil }, func(e module.ThreadEvent) {
		if !e.Copied {
			s.turnEnded(e.Thread.GetId())
		}
	})
	s.stopFollow = func() { stopDeletes(); stopTurns() }
	return nil
}

// forget stops a deleted thread's own browser and removes its profile; a browser its project's
// other threads share stays.
func (s *service) forget(threadID string) {
	s.mu.Lock()
	in := s.browsers[threadID]
	delete(s.browsers, threadID)
	delete(s.keyOf, threadID)
	s.mu.Unlock()
	if in != nil {
		in.close()
	}
	_ = removeProfile(filepath.Join(s.dir, threadID))
	_ = os.RemoveAll(s.output(threadID))
}

func (s *service) stop() {
	if s.stopFollow != nil {
		s.stopFollow()
	}
	close(s.done)
	if s.listener != nil {
		_ = s.listener.Close()
	}
	s.mu.Lock()
	s.stopped = true
	browsers := s.browsers
	s.browsers = map[string]*instance{}
	s.mu.Unlock()
	for _, in := range browsers {
		in.close()
	}
}

func (s *service) contribution() module.Contribution {
	return module.Contribution{
		Services:     func(server *connect.Server) { inabav1connect.RegisterBrowserServiceHandler(server, s) },
		MCPServers:   s.mcpFor,
		Instructions: instructionsFor,
		OpenPage: func(ctx context.Context, threadID, url string) error {
			ctx = rpc.Trusted(ctx)
			// A blank page is the one the panel shows when nothing was opened yet: the page goes there, where the
			// person is looking, not into a new tab behind it.
			if st, err := s.OpenBrowser(ctx, &inabav1.OpenBrowserRequest{ThreadId: threadID}); err == nil {
				for _, p := range st.Pages {
					if p.Url == "" || p.Url == "about:blank" {
						if _, err := s.Navigate(ctx, &inabav1.NavigateRequest{ThreadId: threadID, PageId: p.Id, Url: url}); err == nil {
							return nil
						}
						break
					}
				}
			}
			_, err := s.Navigate(ctx, &inabav1.NavigateRequest{ThreadId: threadID, Url: url, NewPage: true})
			return err
		},
	}
}

// browserInstructions has the agent open pages in the thread's browser, which its people see in inaba, rather than
// the system's: "open" puts a page on the host's own screen, which is seldom where they are.
// And says what a taken browser answers, so it asks for it rather than trying again.
const browserInstructions = "To open a web page for the person, such as a sign-in, use your browser tools: they drive " +
	"this thread's browser, which the person sees and can use in inaba. Do not open pages in the system's browser " +
	"(open, xdg-open, start), which shows them on the host machine's screen, not to the person. " +
	"The person can take the browser from you: a tool then answers that the user has taken the browser. " +
	"Ask them to give control back rather than trying again."

// instructionsFor tells the agent of the browser, unless the project goes without the module's tools.
func instructionsFor(_ *inabav1.Thread, project *inabav1.Project) string {
	if slices.Contains(project.GetTools().GetOffModules(), "browser") {
		return ""
	}
	return browserInstructions
}

// mcpFor gives the thread's agent Playwright MCP, on the thread's browser.
func (s *service) mcpFor(thread *inabav1.Thread, _ *inabav1.Project) []provider.MCPServer {
	// Its snapshots and logs go to the module's folder, not the thread's: they are not the thread's work.
	command := []string{"npx", "-y", playwrightMCP, "--cdp-endpoint", s.endpoint(thread.Id), "--output-dir", s.output(thread.Id)}
	// Behind the gate where there is one, which answers a tool called while a person has the browser.
	if len(Gate) > 0 {
		command = append(append(slices.Clone(Gate), s.endpoint(thread.Id)+"/control"), command...)
	}
	return []provider.MCPServer{{Name: "browser", Command: command[0], Args: command[1:]}}
}

// output is where the thread's Playwright MCP writes the files it names itself.
func (s *service) output(threadID string) string { return filepath.Join(s.dir, threadID+"-output") }

// endpoint is where Playwright finds the thread's browser.
func (s *service) endpoint(threadID string) string {
	return "http://" + s.listener.Addr().String() + "/" + s.token + "/" + threadID
}

// open returns the thread's browser, starting it if it is not running. Which browser that is,
// and how it starts, follows the host's browser settings and the thread's project's.
func (s *service) open(ctx context.Context, threadID string) (*instance, error) {
	thread, err := s.threads.GetThread(rpc.Trusted(ctx), &inabav1.GetThreadRequest{ThreadId: threadID})
	if err != nil {
		return nil, err
	}
	var p plan
	for {
		s.mu.Lock()
		if s.stopped {
			s.mu.Unlock()
			return nil, connect.NewError(connect.CodeUnavailable, "the browser module is stopping")
		}
		p = s.planFor(thread)
		s.keyOf[threadID] = p.key
		if in := s.browsers[p.key]; in != nil {
			s.mu.Unlock()
			in.touch(0)
			return in, nil
		}
		wait, busy := s.starting[p.key]
		if !busy {
			wait = make(chan struct{})
			s.starting[p.key] = wait
			s.mu.Unlock()
			break
		}
		s.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	in, err := s.launch(p)
	s.mu.Lock()
	if err == nil && s.stopped {
		// Stopped while this one started: it would outlive the module.
		in.close()
		in, err = nil, connect.NewError(connect.CodeUnavailable, "the browser module is stopping")
	}
	if err == nil {
		s.browsers[p.key] = in
		s.listed.ring()
	}
	close(s.starting[p.key])
	delete(s.starting, p.key)
	s.mu.Unlock()
	return in, err
}

// chrome is the browser to run: the one set in the settings, else the host's.
// Without one the module still runs, so its settings can say where one is.
func (s *service) chrome() (string, error) {
	s.mu.Lock()
	set := s.settings.GetChromePath()
	s.mu.Unlock()
	if bin := cmp.Or(set, os.Getenv("INABA_BROWSER")); bin != "" {
		return bin, nil
	}
	if bin, ok := LookPath(); ok {
		return bin, nil
	}
	return "", connect.NewError(connect.CodeFailedPrecondition, "no Chrome or Chromium found on this host; install one, or set its path in the browser module's settings")
}

func (s *service) launch(p plan) (*instance, error) {
	bin, err := s.chrome()
	if err != nil {
		return nil, err
	}
	profile := filepath.Join(s.dir, p.key)
	clearStaleLock(profile)
	// leakless watches the host: if it dies without stopping its browsers, they go too.
	// The wait for Chrome to say where it listens is bounded; the browser itself is not bound to it.
	ctx, cancel := context.WithTimeout(context.Background(), 2*cdpTimeout())
	defer cancel()
	l := withFlags(launcher.New().Context(ctx).Bin(bin).Headless(true).
		UserDataDir(profile).
		Set("window-size", windowSize).
		// A page's sound is captured from the tab it plays in (audio.go), with no one there to accept the capture.
		Set("auto-accept-this-tab-capture"), p.flags)
	u, err := l.Launch()
	if err != nil {
		l.Kill()
		return nil, connect.NewError(connect.CodeUnavailable, "could not start the browser: "+err.Error())
	}
	b, err := dial(u)
	if err != nil {
		l.Kill()
		return nil, connect.NewError(connect.CodeUnavailable, "could not reach the browser: "+err.Error())
	}
	in := &instance{launcher: l, browser: b, profile: profile, debug: hostOf(u), lastUsed: time.Now(), listed: &s.listed}
	in.restoreSessions()
	in.follow()
	if pages, err := pageTargets(b); err == nil && len(pages) == 0 {
		_, _ = proto.TargetCreateTarget{URL: "about:blank"}.Call(b.Timeout(cdpTimeout()))
	}
	slog.Info("browser started", "browser", p.key, "flags", len(p.flags))
	return in, nil
}

// dial connects to the browser at u, giving up after cdpTimeout. Connect asks the browser something
// with no bound of its own, and its events live as long as the context it was given, so it runs
// unbounded and is waited on here; the caller kills a browser that never answered, which ends it.
func dial(u string) (*rod.Browser, error) {
	// Viewport and device are the page's own business, and Playwright's: no emulation of rod's.
	b := rod.New().ControlURL(u).NoDefaultDevice()
	done := make(chan error, 1)
	go func() { done <- b.Connect() }()
	select {
	case err := <-done:
		return b, err
	case <-time.After(cdpTimeout()):
		return nil, errors.New("it did not answer")
	}
}

// reap stops browsers no one uses, and removes those of threads that are gone.
func (s *service) reap() {
	t := time.NewTicker(reapEvery)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
		}
		s.reapOnce()
	}
}

// reapOnce looks at each browser once.
func (s *service) reapOnce() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.browsers))
	for id := range s.browsers {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		// A project's shared browser outlives any one thread; only being idle stops it.
		// shortcut: a deleted project's shared profile stays on disk; remove it with the project when that matters.
		gone := false
		if !strings.HasPrefix(id, projectKey) && !strings.HasPrefix(id, profileKey) {
			_, err := s.threads.GetThread(rpc.Trusted(context.Background()), &inabav1.GetThreadRequest{ThreadId: id})
			gone = connect.CodeOf(err) == connect.CodeNotFound
		}
		s.mu.Lock()
		in := s.browsers[id]
		if in != nil && (gone || in.idle()) {
			delete(s.browsers, id)
		} else {
			in = nil
		}
		s.mu.Unlock()
		if in == nil {
			continue
		}
		in.close()
		if gone {
			_ = removeProfile(filepath.Join(s.dir, id))
			_ = os.RemoveAll(s.output(id))
		}
		slog.Info("browser stopped", "thread", id, "thread_gone", gone)
	}
}

func (s *service) OpenBrowser(ctx context.Context, req *inabav1.OpenBrowserRequest) (*inabav1.BrowserState, error) {
	in, err := s.open(ctx, req.ThreadId)
	if err != nil {
		return nil, err
	}
	return state(in)
}

// listDebounce gathers a burst of changes, as a page loading retitles and navigates it, into one state sent.
const listDebounce = 100 * time.Millisecond

// WatchBrowser sends the thread's browser's pages and who has it, whenever they change and every heartbeat.
// It starts no browser, so watching costs nothing until the agent or a person opens one.
func (s *service) WatchBrowser(ctx context.Context, req *inabav1.WatchBrowserRequest, stream inabav1connect.BrowserServiceWatchBrowserServerStream) error {
	thread, err := s.threads.GetThread(rpc.Trusted(ctx), &inabav1.GetThreadRequest{ThreadId: req.ThreadId})
	if err != nil {
		return err
	}
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	var last *inabav1.BrowserState
	due := true
	for {
		wake := s.listed.wait()
		// The browser the thread last used, else the one it would open: a project's, started by another of its threads.
		s.mu.Lock()
		key, ok := s.keyOf[req.ThreadId]
		if !ok {
			key = s.planFor(thread).key
		}
		in := s.browsers[key]
		s.mu.Unlock()
		st := &inabav1.BrowserState{}
		if in != nil {
			if st, err = state(in); err != nil {
				// A browser that did not answer just now keeps its last list rather than seeming empty.
				st = cmp.Or(last, &inabav1.BrowserState{})
			}
		}
		if due || !pb.Equal(st, last) {
			if err := stream.Send(st); err != nil {
				return err
			}
			last, due = st, false
		}
		select {
		case <-ctx.Done():
			return nil
		case <-beat.C:
			due = true
		case <-wake:
			select {
			case <-time.After(listDebounce):
			case <-ctx.Done():
				return nil
			}
		}
	}
}

// running is the thread's browser if it runs, or nil; unlike open, it starts none.
func (s *service) running(threadID string) *instance {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.browsers[s.key(threadID)]
}

// key is the browser the thread last used, or its own before it has used one.
func (s *service) key(threadID string) string {
	if k, ok := s.keyOf[threadID]; ok {
		return k
	}
	return threadID
}

func (s *service) CloseBrowser(_ context.Context, req *inabav1.CloseBrowserRequest) (*inabav1.CloseBrowserResponse, error) {
	s.mu.Lock()
	key := s.key(req.ThreadId)
	in := s.browsers[key]
	delete(s.browsers, key)
	s.mu.Unlock()
	if in != nil {
		in.close()
	}
	return &inabav1.CloseBrowserResponse{}, nil
}

// state lists the browser's pages, oldest first.
func state(in *instance) (*inabav1.BrowserState, error) {
	pages, err := pageTargets(in.browser)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, "the browser did not answer: "+err.Error())
	}
	res := &inabav1.BrowserState{}
	in.mu.Lock()
	res.Control = in.control
	if in.control == inabav1.BrowserControl_BROWSER_CONTROL_AGENT {
		res.AgentThread = in.agentThread
	}
	in.mu.Unlock()
	// Chrome lists the newest first.
	for i := len(pages) - 1; i >= 0; i-- {
		id := string(pages[i].TargetID)
		res.Pages = append(res.Pages, &inabav1.BrowserPage{Id: id, Url: pages[i].URL, Title: pages[i].Title, Devtools: in.toolsOf(id) != ""})
	}
	return res, nil
}

// pageTargets is the browser's tabs, newest first as Chrome lists them, read within cdpTimeout. Read
// as targets, not rod's pages: rod keeps each page it makes with the context it was made in, so one
// made under a bound would stop working once the bound passed.
func pageTargets(b *rod.Browser) ([]*proto.TargetTargetInfo, error) {
	res, err := proto.TargetGetTargets{}.Call(b.Timeout(cdpTimeout()))
	if err != nil {
		return nil, err
	}
	var out []*proto.TargetTargetInfo
	for _, t := range res.TargetInfos {
		if t.Type == proto.TargetTargetInfoTypePage {
			out = append(out, t)
		}
	}
	return out, nil
}

// pageFrom is rod's page for a tab, waited on for cdpTimeout. rod makes it with no bound, as it keeps
// it for as long as the tab lives (see pageTargets); one that never comes is left to finish or not.
func pageFrom(b *rod.Browser, id proto.TargetTargetID) (*rod.Page, error) {
	type found struct {
		p   *rod.Page
		err error
	}
	done := make(chan found, 1)
	go func() {
		p, err := b.PageFromTarget(id)
		done <- found{p, err}
	}()
	select {
	case f := <-done:
		return f.p, f.err
	case <-time.After(cdpTimeout()):
		return nil, errors.New("the browser did not answer")
	}
}

// sessionCookies is the file, in a profile, its session cookies are kept in while its browser is
// stopped: Chrome drops them on the way out, and with them most sites' logins.
const sessionCookies = "inaba-session-cookies.json"

// saveSessions keeps the browser's session cookies in its profile, to be put back when it starts again.
func (in *instance) saveSessions() {
	if in.profile == "" {
		return
	}
	cookies, err := in.browser.Timeout(cdpTimeout()).GetCookies()
	if err != nil {
		return
	}
	var keep []*proto.NetworkCookie
	for _, c := range cookies {
		if c.Session {
			keep = append(keep, c)
		}
	}
	b, err := json.Marshal(keep)
	if err == nil {
		_ = os.WriteFile(filepath.Join(in.profile, sessionCookies), b, 0o600)
	}
}

// restoreSessions puts back the session cookies saveSessions kept.
func (in *instance) restoreSessions() {
	b, err := os.ReadFile(filepath.Join(in.profile, sessionCookies))
	if err != nil {
		return
	}
	var kept []*proto.NetworkCookie
	if json.Unmarshal(b, &kept) != nil {
		return
	}
	params := proto.CookiesToParams(kept)
	for _, p := range params {
		p.Expires = 0 // still a session cookie
	}
	if err := in.browser.Timeout(cdpTimeout()).SetCookies(params); err != nil {
		slog.Warn("could not put a browser's session cookies back", "error", err)
	}
}

// clearStaleLock removes a profile's lock left by a browser that is gone, as after a
// crash: Chrome refuses a profile whose lock exists. A lock of a browser still running
// is left alone; that browser keeps the profile.
func clearStaleLock(profile string) {
	target, err := os.Readlink(filepath.Join(profile, "SingletonLock"))
	if err != nil {
		return
	}
	// The lock names its holder as host-pid.
	i := strings.LastIndex(target, "-")
	pid, err := strconv.Atoi(target[i+1:])
	if err == nil && pid > 0 && proc.Alive(pid) {
		return
	}
	for _, name := range []string{"SingletonLock", "SingletonCookie", "SingletonSocket"} {
		_ = os.Remove(filepath.Join(profile, name))
	}
}
