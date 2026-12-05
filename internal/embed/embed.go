// Package embed is the host as a library: what cmd/libinaba exports to the program that
// carries it, in Go, so it is tested without cgo. Everything that crosses to that program
// is serialized messages of embed.proto and desktop.proto.
package embed

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/config"
	"github.com/Alex4386/inaba/internal/control"
	"github.com/Alex4386/inaba/internal/hostrun"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/version"
)

// Lib is one host carried by a program. Its methods may be called from any thread.
type Lib struct {
	// OnState, if set before Start, is called with a serialized EmbedStatus whenever it changes.
	OnState func([]byte)

	mu     sync.Mutex
	status *inabav1.EmbedStatus
	cancel context.CancelFunc
	// done is closed once the running host has stopped; nil when none runs.
	done chan struct{}
	// logins are the sign-ins under way, by device code.
	logins map[string]login
	// socket is the running host's control socket, which Call talks to.
	socket string
}

type login struct{ server, dataDir string }

func dataPath(dir string) string { return filepath.Join(dir, config.Host.DB) }

// defaultDataDir is what an empty data_dir means: the CLI's own folder, so the app and
// `inaba` share projects, threads and sign-in.
func defaultDataDir() string { return filepath.Dir(config.Host.DataPath()) }

func (l *Lib) set(change func(*inabav1.EmbedStatus)) {
	l.mu.Lock()
	if l.status == nil {
		l.status = &inabav1.EmbedStatus{}
	}
	change(l.status)
	l.status.Version, l.status.DefaultDataDir = version.String(), defaultDataDir()
	b, _ := proto.Marshal(l.status)
	notify := l.OnState
	l.mu.Unlock()
	if notify != nil {
		notify(b)
	}
}

// Status is the host's state now, as a serialized EmbedStatus.
func (l *Lib) Status() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := cmp.Or(l.status, &inabav1.EmbedStatus{})
	st.Version, st.DefaultDataDir = version.String(), defaultDataDir()
	b, _ := proto.Marshal(st)
	return b
}

// Start runs the host with a serialized EmbedConfig, returning once it is under way. What
// stops it later is told through OnState.
func (l *Lib) Start(config_ []byte) error {
	cfg := &inabav1.EmbedConfig{}
	if err := proto.Unmarshal(config_, cfg); err != nil {
		return fmt.Errorf("the configuration is not an EmbedConfig: %w", err)
	}
	cfg.DataDir = cmp.Or(cfg.DataDir, defaultDataDir())
	if !filepath.IsAbs(cfg.DataDir) {
		return errors.New("data_dir must be an absolute path")
	}
	for _, kv := range cfg.Environment {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || name == "" {
			return fmt.Errorf("environment %q is not NAME=value", kv)
		}
		os.Setenv(name, value)
	}
	var err error
	if cfg.Server, err = hostrun.ServerURL(cfg.Server); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	data := dataPath(cfg.DataDir)
	// The CLI's settings by default, so the app and `inaba` agree on the agents they offer.
	files, user := cfg.SettingsFiles, ""
	if len(files) == 0 {
		var err error
		if files, err = config.Host.Files(""); err != nil {
			return err
		}
		if user, err = config.Host.UserFile(); err != nil {
			return err
		}
	} else {
		user = files[len(files)-1]
	}
	o := hostrun.Options{
		Server: cfg.Server, Token: cfg.Token, Listen: cfg.Listen,
		DataPath: data, SocketPath: config.SocketPath(data),
		SettingsFiles: files, UserFile: user,
		MCPBridge: cfg.McpBridge,
		Connected: func(up bool) { l.set(func(s *inabav1.EmbedStatus) { s.Connected = up }) },
	}
	// One the CLI runs already holds the lock: control that one instead.
	if control.Dial(o.SocketPath) != nil {
		return l.attach(o.SocketPath, data, config_)
	}
	l.mu.Lock()
	if l.done != nil {
		l.mu.Unlock()
		return errors.New("the host is running already")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	l.cancel, l.done, l.socket = cancel, done, o.SocketPath
	l.mu.Unlock()

	creds, _ := hostrun.LoadCredentials(data)
	l.set(func(s *inabav1.EmbedStatus) {
		*s = inabav1.EmbedStatus{State: inabav1.EmbedState_EMBED_STATE_STARTING, Server: cfg.Server}
		if creds != nil && cfg.Token == "" {
			s.Server, s.HostName = cmp.Or(cfg.Server, creds.Server), creds.HostName
		}
	})
	go func() {
		// Run answers at once when it cannot start; one that is still going shortly after is running.
		started := time.AfterFunc(startGrace, func() {
			l.set(func(s *inabav1.EmbedStatus) {
				if s.State == inabav1.EmbedState_EMBED_STATE_STARTING {
					s.State = inabav1.EmbedState_EMBED_STATE_RUNNING
				}
			})
		})
		err := hostrun.Run(ctx, o)
		started.Stop()
		cancel()
		l.mu.Lock()
		l.cancel, l.done = nil, nil
		l.mu.Unlock()
		l.set(func(s *inabav1.EmbedStatus) {
			s.Connected = false
			switch {
			case errors.Is(err, hostrun.ErrRestart):
				s.State = inabav1.EmbedState_EMBED_STATE_RESTART
			case errors.Is(err, hostrun.ErrSignedOut):
				// Stopped as one never signed in is, so the app asks to sign in again.
				server := s.Server
				if u, err := url.Parse(server); err == nil && u.Host != "" {
					server = u.Host
				}
				s.State, s.SignedOut = inabav1.EmbedState_EMBED_STATE_FAILED, true
				s.Error = "This Mac was removed from " + server + " or its sign-in was revoked."
			case err != nil:
				s.State, s.Error, s.SignedOut = inabav1.EmbedState_EMBED_STATE_FAILED, err.Error(), errors.Is(err, hostrun.ErrNotSignedIn)
				if s.SignedOut {
					s.Error = "this host is not signed in"
				}
			default:
				s.State = inabav1.EmbedState_EMBED_STATE_STOPPED
			}
		})
		close(done)
	}()
	return nil
}

// Call makes one of the running host's RPCs over its control socket, trusted, as its own CLI does: the
// program that carries it sets the host up with it. procedure is "/inaba.v1.Service/Method"; request and
// the answer are the messages, serialized.
func (l *Lib) Call(ctx context.Context, procedure string, request []byte) ([]byte, error) {
	if !strings.HasPrefix(procedure, "/inaba.v1.") {
		return nil, fmt.Errorf("%q is not an inaba RPC", procedure)
	}
	l.mu.Lock()
	socket, running := l.socket, l.done != nil
	l.mu.Unlock()
	if !running {
		return nil, errors.New("the host is not running")
	}
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}}
	// Its connection is let go with it: kept idle in a transport no one uses again, each call left one open,
	// both its ends in this process, until opening a file failed for want of descriptors.
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://inaba"+procedure, bytes.NewReader(request))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/proto")
	req.Header.Set("Connect-Protocol-Version", "1")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		// A Connect error is JSON with what went wrong.
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &e)
		return nil, errors.New(cmp.Or(e.Message, res.Status))
	}
	return body, nil
}

// attach controls a host that runs already, through its control socket, until Stop lets it go. One that goes
// is taken over: the host runs here, as Start would have run it. An app that restarts by opening itself again
// starts while the old one still runs; it attaches to that, then runs the host once the old one has quit.
func (l *Lib) attach(socket, data string, config_ []byte) error {
	l.mu.Lock()
	if l.done != nil {
		l.mu.Unlock()
		return errors.New("the host is running already")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	l.cancel, l.done, l.socket = cancel, done, socket
	l.mu.Unlock()
	creds, _ := hostrun.LoadCredentials(data)
	l.set(func(s *inabav1.EmbedStatus) {
		*s = inabav1.EmbedStatus{State: inabav1.EmbedState_EMBED_STATE_RUNNING, Attached: true}
		if creds != nil {
			s.Server, s.HostName = creds.Server, creds.HostName
		}
	})
	go func() {
		t := time.NewTicker(attachCheck)
		defer t.Stop()
		gone := false
	watch:
		for {
			select {
			case <-ctx.Done():
				break watch
			case <-t.C:
				if control.Dial(socket) == nil {
					gone = true
					break watch
				}
			}
		}
		cancel()
		l.mu.Lock()
		l.cancel, l.done = nil, nil
		l.mu.Unlock()
		l.set(func(s *inabav1.EmbedStatus) { s.State, s.Attached = inabav1.EmbedState_EMBED_STATE_STOPPED, false })
		close(done)
		if gone {
			if err := l.Start(config_); err != nil {
				l.set(func(s *inabav1.EmbedStatus) { s.State, s.Error = inabav1.EmbedState_EMBED_STATE_FAILED, err.Error() })
			}
		}
	}()
	return nil
}

// attachCheck is how often an attached host is looked for: one gone is taken over.
var attachCheck = 2 * time.Second

// startGrace is how long a host runs before it is said to be running.
var startGrace = 300 * time.Millisecond

// Stop stops the host and waits until it has; one not running is left alone.
func (l *Lib) Stop() {
	l.mu.Lock()
	cancel, done := l.cancel, l.done
	l.mu.Unlock()
	if done == nil {
		return
	}
	cancel()
	<-done
}

// LoginBegin starts signing this machine in, with a serialized EmbedLoginRequest, and
// answers a serialized EmbedLogin: the page to open and the code it shows.
func (l *Lib) LoginBegin(ctx context.Context, request []byte) ([]byte, error) {
	req := &inabav1.EmbedLoginRequest{}
	if err := proto.Unmarshal(request, req); err != nil {
		return nil, fmt.Errorf("the request is not an EmbedLoginRequest: %w", err)
	}
	req.DataDir = cmp.Or(req.DataDir, defaultDataDir())
	if req.Server == "" || !filepath.IsAbs(req.DataDir) {
		return nil, errors.New("server and an absolute data_dir are required")
	}
	var err error
	if req.Server, err = rules.ServerURL(req.Server); err != nil {
		return nil, err
	}
	name := req.Name
	if name == "" {
		name, _ = os.Hostname()
	}
	start, link, err := hostrun.BeginLogin(ctx, req.Server, name)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	if l.logins == nil {
		l.logins = map[string]login{}
	}
	l.logins[start.DeviceCode] = login{server: req.Server, dataDir: req.DataDir}
	l.mu.Unlock()
	return proto.Marshal(&inabav1.EmbedLogin{
		VerificationUri: link, UserCode: start.UserCode, DeviceCode: start.DeviceCode,
		IntervalSeconds: uint32(max(start.IntervalSeconds, 1)), ExpiresAt: start.ExpiresAt.AsTime().Unix(),
	})
}

// LoginPoll asks once whether the sign-in begun with the device code was approved, and
// answers a serialized EmbedLoginResult; an approved one is saved for Start.
func (l *Lib) LoginPoll(ctx context.Context, deviceCode string) ([]byte, error) {
	l.mu.Lock()
	lg, ok := l.logins[deviceCode]
	l.mu.Unlock()
	if !ok {
		return nil, errors.New("no sign-in under way with that code; begin one first")
	}
	res, err := hostrun.PollLogin(ctx, lg.server, deviceCode, dataPath(lg.dataDir))
	// Asked too soon: still waiting.
	if errors.Is(err, hostrun.ErrSlowDown) || err == nil && res.Pending {
		return proto.Marshal(&inabav1.EmbedLoginResult{Pending: true})
	}
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	delete(l.logins, deviceCode)
	l.mu.Unlock()
	return proto.Marshal(&inabav1.EmbedLoginResult{HostName: res.Host.Name, Shared: res.Host.Shared})
}

// LogTo sends the process's log, from here on, to sink as serialized EmbedLog lines
// instead of standard error.
func LogTo(sink func([]byte)) {
	slog.SetDefault(slog.New(logHandler{sink: sink}))
}

// logHandler is a slog handler that serializes each record.
type logHandler struct {
	sink  func([]byte)
	attrs []slog.Attr
	group string
}

func (h logHandler) Enabled(_ context.Context, level slog.Level) bool { return level >= slog.LevelInfo }

func (h logHandler) Handle(_ context.Context, r slog.Record) error {
	line := &inabav1.EmbedLog{Level: r.Level.String(), Message: r.Message, TimeUnixMs: r.Time.UnixMilli(), Attrs: map[string]string{}}
	add := func(a slog.Attr) bool {
		line.Attrs[h.group+a.Key] = a.Value.Resolve().String()
		return true
	}
	// These carry their group already.
	for _, a := range h.attrs {
		line.Attrs[a.Key] = a.Value.Resolve().String()
	}
	r.Attrs(add)
	b, err := proto.Marshal(line)
	if err == nil {
		h.sink(b)
	}
	return err
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	for _, a := range attrs {
		h.attrs = append(h.attrs[:len(h.attrs):len(h.attrs)], slog.Attr{Key: h.group + a.Key, Value: a.Value})
	}
	return h
}

func (h logHandler) WithGroup(name string) slog.Handler {
	h.group += name + "."
	return h
}
