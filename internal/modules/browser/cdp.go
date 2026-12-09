package browser

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// hostOf is the host:port of a DevTools address such as ws://127.0.0.1:9222/devtools/browser/x.
func hostOf(controlURL string) string {
	u, err := url.Parse(controlURL)
	if err != nil {
		return ""
	}
	return u.Host
}

// controlUser is what the proxy's /control answers while a person has the browser; nothing otherwise.
const controlUser = "user"

// proxy serves each thread's browser to the agent's Playwright, at
// /{token}/{thread}/: DevTools' discovery document, which it starts the browser for,
// the DevTools WebSocket behind it, and who has the browser.
func (s *service) proxy() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/{token}/{thread}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(s.token)) != 1 {
			http.NotFound(w, r)
			return
		}
		thread, rest := r.PathValue("thread"), "/"+r.PathValue("rest")
		// Who has the thread's browser, for the agent's tools to ask before they act (RunGate): one not
		// running is no one's, and asking starts none.
		if rest == "/control" {
			if in := s.running(thread); in != nil && in.controlNow() == inabav1.BrowserControl_BROWSER_CONTROL_USER {
				_, _ = io.WriteString(w, controlUser)
			}
			return
		}
		in, err := s.open(r.Context(), thread)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		switch {
		case strings.HasPrefix(rest, "/json/version"):
			s.version(w, r, in, thread)
		case strings.HasPrefix(rest, "/devtools/"):
			// The connection counts as use for as long as it is open.
			in.touch(1)
			defer in.touch(-1)
			s.relay(w, r, in, thread, rest)
		default:
			http.NotFound(w, r)
		}
	})
	return mux
}

// takenWait is how long an agent's command waits for a person who has the browser. A person who had it
// a moment is waited out; one who keeps it has the agent's tool fail, which RunGate gives its reason,
// rather than hang, and what was left of the tool does not run whenever the browser is given back, on
// a page that may be another by then. Playwright MCP connects again for its next tool.
var takenWait = 5 * time.Second

// relay carries the agent's DevTools connection to the browser a message at a time, so each
// command it sends takes the browser for it, or waits while a person has it, up to takenWait. What
// the browser sends back goes straight through.
func (s *service) relay(w http.ResponseWriter, r *http.Request, in *instance, thread, path string) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	up, _, err := websocket.Dial(ctx, "ws://"+in.debug+path, nil)
	if err != nil {
		http.Error(w, "the browser did not answer", http.StatusBadGateway)
		return
	}
	defer up.CloseNow()
	// The path's token is what keeps others out; the agent's Playwright sends no Origin to check.
	down, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer down.CloseNow()
	// Screenshots and page contents come whole in one message.
	up.SetReadLimit(-1)
	down.SetReadLimit(-1)
	defer in.agentDone(thread)
	// Which page each of the agent's DevTools sessions is on, so its mouse is shown on the right one.
	var pagesMu sync.Mutex
	pageOf := map[string]string{}
	// Commands of the relay's own on the agent's connection, by id, answered here and not passed on to it.
	own := map[int64]chan struct{}{}
	// Counting down from the largest id the browser takes, far from the agent's own, which count up from 1.
	var ownID int64 = math.MaxInt32
	// Takes a viewport the agent set off its page, waiting until the browser has.
	unset := func(session string) func() {
		return func() {
			pagesMu.Lock()
			ownID--
			id, done := ownID, make(chan struct{})
			own[id] = done
			pagesMu.Unlock()
			cmd, _ := json.Marshal(map[string]any{"id": id, "method": "Emulation.clearDeviceMetricsOverride", "sessionId": session})
			if up.Write(ctx, websocket.MessageText, cmd) != nil {
				return
			}
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			case <-ctx.Done():
			}
		}
	}
	defer func() {
		pagesMu.Lock()
		defer pagesMu.Unlock()
		for session, page := range pageOf {
			in.emulating(page, session, nil)
		}
	}()
	go func() {
		defer cancel()
		for {
			typ, data, err := up.Read(ctx)
			if err != nil {
				return
			}
			// An answer to the relay's own command stays here.
			if bytes.HasPrefix(data, []byte(`{"id":`)) {
				var reply struct {
					ID int64 `json:"id"`
				}
				pagesMu.Lock()
				done, ours := (chan struct{})(nil), false
				if len(own) > 0 && json.Unmarshal(data, &reply) == nil {
					done, ours = own[reply.ID]
					delete(own, reply.ID)
				}
				pagesMu.Unlock()
				if ours {
					close(done)
					continue
				}
			}
			// Only the rare message that attaches a session is read; the rest, screenshots among them, pass as they are.
			if bytes.Contains(data, []byte(`"Target.attachedToTarget"`)) {
				var ev struct {
					Params struct {
						SessionID  string `json:"sessionId"`
						TargetInfo struct {
							TargetID string `json:"targetId"`
						} `json:"targetInfo"`
					} `json:"params"`
				}
				if json.Unmarshal(data, &ev) == nil && ev.Params.SessionID != "" {
					pagesMu.Lock()
					pageOf[ev.Params.SessionID] = ev.Params.TargetInfo.TargetID
					pagesMu.Unlock()
				}
			}
			if down.Write(ctx, typ, data) != nil {
				return
			}
		}
	}()
	// The agent's commands that act on a page wait, in order, while a person has the browser, apart from the rest:
	// waiting in line with them, Playwright's bookkeeping for a tab or process that appeared (which Chrome holds
	// paused until it comes) held that tab still, frozen for the person too, until the agent had it back.
	type command struct {
		typ          websocket.MessageType
		data         []byte
		method, page string
		kind         string
		x, y         float64
		passive      bool
	}
	acting := make(chan command, 256)
	// pending counts the acting commands not yet sent on: from when one is queued until it has gone.
	var pending atomic.Int32
	go func() {
		for {
			var c command
			select {
			case c = <-acting:
			case <-ctx.Done():
				return
			}
			if !c.passive {
				// No longer than takenWait: the agent's connection is then dropped, and what waited with it.
				wait, done := context.WithTimeout(ctx, takenWait)
				err := in.agentActs(wait, thread)
				done()
				if err != nil {
					cancel()
					return
				}
			}
			// Its mouse, shown where it goes; only once it may act, so a waiting click is not shown early.
			if c.method == "Input.dispatchMouseEvent" && c.page != "" {
				in.agentMouse(c.page, c.kind, c.x, c.y)
			}
			err := up.Write(ctx, c.typ, c.data)
			if !c.passive {
				pending.Add(-1)
			}
			if err != nil {
				cancel()
				return
			}
		}
	}()
	for {
		typ, data, err := down.Read(ctx)
		if err != nil {
			return
		}
		// Only a command that does something to a page is the agent using the browser; Playwright's own
		// bookkeeping, as it attaches to a tab or frame someone opened, goes straight through, at any time.
		var msg struct {
			Method    string `json:"method"`
			SessionID string `json:"sessionId"`
			Params    struct {
				Type string  `json:"type"`
				X    float64 `json:"x"`
				Y    float64 `json:"y"`
			} `json:"params"`
		}
		_ = json.Unmarshal(data, &msg)
		// A viewport of its own for a page, in place of the window's: noted, for a person sizing the window to take off.
		switch msg.Method {
		case "Emulation.setDeviceMetricsOverride", "Emulation.clearDeviceMetricsOverride":
			pagesMu.Lock()
			page := pageOf[msg.SessionID]
			pagesMu.Unlock()
			if page != "" {
				var clear func()
				if msg.Method == "Emulation.setDeviceMetricsOverride" {
					clear = unset(msg.SessionID)
				}
				in.emulating(page, msg.SessionID, clear)
			}
		}
		quiet := passive(msg.Method)
		// In order with the rest, unless the rest waits: then past it.
		if quiet && pending.Load() > 0 {
			if up.Write(ctx, typ, data) != nil {
				return
			}
			continue
		}
		pagesMu.Lock()
		page := pageOf[msg.SessionID]
		pagesMu.Unlock()
		if !quiet {
			pending.Add(1)
		}
		select {
		case acting <- command{typ: typ, data: data, method: msg.Method, page: page, kind: msg.Params.Type, x: msg.Params.X, y: msg.Params.Y, passive: quiet}:
		case <-ctx.Done():
			return
		}
	}
}

// passive is whether a DevTools command only sets up or reads a session, rather than acting on a page:
// what Playwright sends by itself for every target that appears, which Chrome holds paused until it does.
func passive(method string) bool {
	domain, name, _ := strings.Cut(method, ".")
	switch {
	case name == "enable" || name == "disable":
		return true
	case domain == "Target":
		return name != "createTarget" && name != "closeTarget" && name != "activateTarget"
	case domain == "Network", domain == "Emulation", domain == "Fetch", domain == "Log", domain == "Browser" && name == "getVersion":
		return true
	}
	switch method {
	case "Runtime.runIfWaitingForDebugger", "Runtime.addBinding", "Page.getFrameTree", "Page.setLifecycleEventsEnabled",
		"Page.addScriptToEvaluateOnNewDocument", "Page.createIsolatedWorld", "Page.setInterceptFileChooserDialog", "":
		return true
	}
	return false
}

// version answers DevTools' discovery request with the browser's own answer, its
// WebSocket address changed to come through this proxy.
func (s *service) version(w http.ResponseWriter, r *http.Request, in *instance, thread string) {
	res, err := http.Get("http://" + in.debug + "/json/version")
	if err != nil {
		http.Error(w, "the browser did not answer", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	var doc map[string]any
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&doc); err != nil {
		http.Error(w, "the browser answered oddly", http.StatusBadGateway)
		return
	}
	if ws, ok := doc["webSocketDebuggerUrl"].(string); ok {
		if u, err := url.Parse(ws); err == nil {
			doc["webSocketDebuggerUrl"] = "ws://" + r.Host + "/" + s.token + "/" + thread + u.Path
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(doc)
}
