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
					Params rpcCommand `json:"params"`
				}
				if json.Unmarshal(body, &req) == nil && req.Params.Session != "" {
					r = r.WithContext(context.WithValue(r.Context(), rpcKey{}, req.Params))
				}
			}
			proxy.ServeHTTP(w, r)
		}))
	}()
	return nil
}

func (s *service) relayURL() string { return "http://" + s.relayListener.Addr().String() }

type rpcKey struct{}

type rpcCommand struct {
	Session string `json:"session"`
	Command string `json:"command"`
}

// touched notes where a thread's agent touched, from a line of the daemon's answer to its command.
func (s *service) touched(cmd rpcCommand, line []byte) {
	if !bytes.Contains(line, []byte(`"x":`)) {
		return
	}
	var ans struct {
		Response struct {
			Result struct {
				Data struct {
					X, Y                            *float64
					ReferenceWidth, ReferenceHeight float64
				} `json:"data"`
			} `json:"result"`
		} `json:"response"`
	}
	if json.Unmarshal(line, &ans) != nil {
		return
	}
	d := ans.Response.Result.Data
	if d.X == nil || d.Y == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.state.Sessions {
		if e.Agent && agentSession(e.ThreadId, e.DeviceId) == cmd.Session {
			seq := e.GetTouch().GetSeq() + 1
			s.update(func(*inabav1.DeviceState) {
				e.Touch = &inabav1.AgentTouch{X: *d.X, Y: *d.Y, Width: d.ReferenceWidth, Height: d.ReferenceHeight, Action: cmd.Command, Seq: seq}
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
