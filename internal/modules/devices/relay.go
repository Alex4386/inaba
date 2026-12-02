package devices

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// Threads' agent-device commands reach its daemon through this relay, so the panel can show
// where the agent touches: the daemon's answer to a tap says where it landed, on any platform.
// The daemon still checks each command's token; the relay only listens on loopback.

// maxLine is the longest answer line read for a touch; a longer one, a snapshot, passes unread.
const maxLine = 64 << 10

// startRelay opens the relay, for the agent-device settings to name in the daemon's place.
func (s *service) startRelay() error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	s.relayListener = l
	proxy := &httputil.ReverseProxy{
		// Answers stream progress before their result.
		FlushInterval: -1,
		Rewrite: func(r *httputil.ProxyRequest) {
			if f, ok := s.readDaemon(); ok {
				u, _ := url.Parse(f.url())
				r.SetURL(u)
			}
		},
		ModifyResponse: func(res *http.Response) error {
			if cmd, ok := res.Request.Context().Value(rpcKey{}).(rpcCommand); ok {
				res.Body = &lineWatcher{ReadCloser: res.Body, line: func(b []byte) { s.touched(cmd, b) }}
			}
			return nil
		},
	}
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/rpc" {
				body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
				if err != nil {
					http.Error(w, "could not read the command", http.StatusBadRequest)
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(body))
				var req struct {
					ID     json.RawMessage `json:"id"`
					Method string          `json:"method"`
					Params rpcCommand      `json:"params"`
				}
				if json.Unmarshal(body, &req) == nil && req.Params.Session != "" {
					r = r.WithContext(context.WithValue(r.Context(), rpcKey{}, req.Params))
					if req.Method == "agent_device.command" && !passive[req.Params.Command] && !s.agentMay(r.Context(), req.Params.Session) {
						taken(w, req.ID)
						return
					}
				}
			}
			proxy.ServeHTTP(w, r)
		}))
	}()
	return nil
}

// callBudget is how long an agent's command waits for a device a person has taken before it
// answers that nothing was done, as the desktop's input does.
var callBudget = 45 * time.Second

// passive is agent-device's commands that only read, which go on while a person has the device.
// shortcut: named by hand from agent-device's command list, any other waits; read the daemon's own
// list of state-changing commands should it come to export one.
var passive = map[string]bool{
	"apps": true, "appstate": true, "artifacts": true, "audio": true, "audit": true, "capabilities": true,
	"devices": true, "diff": true, "doctor": true, "events": true, "get": true, "is": true, "logs": true,
	"network": true, "perf": true, "record": true, "screenshot": true, "session": true, "snapshot": true,
	"trace": true, "wait": true,
}

// agentMay is a thread's agent acting on the device its session drives: it takes the device, or
// waits up to callBudget while a person has it, and says whether it may go on. Commands of
// sessions that are not an agent's pass.
func (s *service) agentMay(ctx context.Context, session string) bool {
	s.mu.Lock()
	var thread, device string
	for _, e := range s.state.Sessions {
		if e.Agent && agentSession(e.ThreadId, e.DeviceId) == session {
			thread, device = e.ThreadId, e.DeviceId
		}
	}
	s.mu.Unlock()
	if thread == "" {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, callBudget)
	defer cancel()
	return s.agentActs(ctx, thread, device) == nil
}

// taken answers a command that waited out its budget on a device a person has, in the daemon's
// own error shape, whose message and hint agent-device prints for the agent to read.
func taken(w http.ResponseWriter, id json.RawMessage) {
	const message = "The user has taken the device and has not given it back yet. Nothing was done."
	const hint = "Run the command again to keep waiting, or tell the user you are waiting."
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInternalServerError)
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{
		"code": -32000, "message": message, "data": map[string]any{"code": "COMMAND_FAILED", "message": message, "hint": hint}}})
}

func (s *service) relayURL() string { return "http://" + s.relayListener.Addr().String() }

type rpcKey struct{}

type rpcCommand struct {
	Session string `json:"session"`
	Command string `json:"command"`
}

// rpcAnswer is the daemon's answer to a command, as far as a touch needs.
type rpcAnswer struct {
	Result struct {
		Data struct {
			X, Y                            *float64
			ReferenceWidth, ReferenceHeight float64
		} `json:"data"`
	} `json:"result"`
}

// touched notes where a thread's agent touched, from a line of the daemon's answer to its command.
func (s *service) touched(cmd rpcCommand, line []byte) {
	if !bytes.Contains(line, []byte(`"x":`)) {
		return
	}
	// A streamed answer wraps the JSON-RPC answer in a response; a plain one is the answer itself.
	var ans struct {
		rpcAnswer
		Response *rpcAnswer `json:"response"`
	}
	if json.Unmarshal(line, &ans) != nil {
		return
	}
	d := ans.Result.Data
	if ans.Response != nil {
		d = ans.Response.Result.Data
	}
	if d.X == nil || d.Y == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.state.Sessions {
		if e.Agent && agentSession(e.ThreadId, e.DeviceId) == cmd.Session {
			was := e.GetTouch()
			w, h := d.ReferenceWidth, d.ReferenceHeight
			// A tap at a point says no size; on iOS, where points are not the picture's pixels,
			// the size of the last tap that did say is the one to read it by.
			if w == 0 && was.GetWidth() > 0 {
				w, h = was.Width, was.Height
			}
			s.update(func(*inabav1.DeviceState) {
				e.Touch = &inabav1.AgentTouch{X: *d.X, Y: *d.Y, Width: w, Height: h, Action: cmd.Command, Seq: was.GetSeq() + 1}
			})
			return
		}
	}
}

// lineWatcher passes a body on as it is, handing each whole line of it to line as it goes.
type lineWatcher struct {
	io.ReadCloser
	buf  []byte
	over bool
	line func([]byte)
}

func (w *lineWatcher) Read(p []byte) (int, error) {
	n, err := w.ReadCloser.Read(p)
	for _, c := range p[:n] {
		if c == '\n' {
			if !w.over {
				w.line(w.buf)
			}
			w.buf, w.over = w.buf[:0], false
			continue
		}
		if len(w.buf) < maxLine {
			w.buf = append(w.buf, c)
		} else {
			w.over = true
		}
	}
	if err == io.EOF && len(w.buf) > 0 && !w.over {
		w.line(w.buf)
		w.buf = w.buf[:0]
	}
	return n, err
}
