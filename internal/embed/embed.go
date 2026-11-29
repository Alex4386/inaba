// Package embed is the host as a library: what cmd/libinaba exports to the program that
// carries it, in Go, so it is tested without cgo. Everything that crosses to that program
// is serialized messages of embed.proto and desktop.proto.
package embed

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/config"
	"github.com/Alex4386/inaba/internal/hostrun"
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
}

type login struct{ server, dataDir string }

// lockPath is the machine's host lock; tests hold their own instead.
var lockPath = config.Host.LockPath

func dataPath(dir string) string { return filepath.Join(dir, "inaba.db") }

func (l *Lib) set(change func(*inabav1.EmbedStatus)) {
	l.mu.Lock()
	if l.status == nil {
		l.status = &inabav1.EmbedStatus{}
	}
	change(l.status)
	l.status.Version = version.String()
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
	st.Version = version.String()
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
	if cfg.Server != "" {
		if u, err := url.Parse(cfg.Server); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("server %q is not an http(s) URL", cfg.Server)
		}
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
		Lock:      lockPath(),
		Connected: func(up bool) { l.set(func(s *inabav1.EmbedStatus) { s.Connected = up }) },
	}
	l.mu.Lock()
	if l.done != nil {
		l.mu.Unlock()
		return errors.New("the host is running already")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	l.cancel, l.done = cancel, done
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
	if req.Server == "" || !filepath.IsAbs(req.DataDir) {
		return nil, errors.New("server and an absolute data_dir are required")
	}
	name := req.Name
	if name == "" {
		name, _ = os.Hostname()
	}
	start, err := hostrun.HostService(req.Server).StartHostLogin(ctx, &inabav1.StartHostLoginRequest{Name: name})
	if err != nil {
		return nil, fmt.Errorf("starting the sign-in at %s: %w", req.Server, err)
	}
	// Without a public URL configured, the server names the page by its path alone.
	link := start.VerificationUriComplete
	if base, err := url.Parse(req.Server); err == nil {
		if ref, err := url.Parse(link); err == nil {
			link = base.ResolveReference(ref).String()
		}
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
	res, err := hostrun.HostService(lg.server).PollHostLogin(ctx, &inabav1.PollHostLoginRequest{DeviceCode: deviceCode})
	// Asked too soon: still waiting.
	if connect.CodeOf(err) == connect.CodeResourceExhausted || err == nil && res.Pending {
		return proto.Marshal(&inabav1.EmbedLoginResult{Pending: true})
	}
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(lg.dataDir, 0o700); err != nil {
		return nil, err
	}
	c := &hostrun.Credentials{Server: lg.server, HostID: res.Host.Id, HostName: res.Host.Name, RefreshToken: res.RefreshToken}
	if err := hostrun.SaveCredentials(dataPath(lg.dataDir), c); err != nil {
		return nil, fmt.Errorf("saving the sign-in: %w", err)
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
