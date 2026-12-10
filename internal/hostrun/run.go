// Package hostrun runs a host: what `inaba connect` does, for the CLI and for a program
// that carries the host as a library.
package hostrun

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/config"
	"github.com/Alex4386/inaba/internal/control"
	"github.com/Alex4386/inaba/internal/host"
	"github.com/Alex4386/inaba/internal/hostconfig"
	"github.com/Alex4386/inaba/internal/modules"
	"github.com/Alex4386/inaba/internal/modules/browser"
	"github.com/Alex4386/inaba/internal/provider/acp"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/tunnel"
	"github.com/Alex4386/inaba/pkg/module"
)

// ErrRestart is what Run returns once the host has stopped because a restart was asked
// for. The CLI starts its process again; a program carrying the host does what suits it.
var ErrRestart = errors.New("the host stopped to be started again")

// ErrNotSignedIn is Run's error when it has neither a token nor a saved sign-in.
var ErrNotSignedIn = errors.New("this machine is not signed in: run inaba login --server URL first")

// ErrSignedOut is Run's error once the server refuses the host's sign-in for good: it stops
// rather than knock forever. Run wraps it with the command that signs it in again.
var ErrSignedOut = errors.New("this host was removed from the server or its sign-in was revoked")

// ServerURL is server as Options.Server takes it, from the address given (rules.ServerURL); empty
// stays empty, for the saved sign-in's. The CLI and the app read it with this before they run, so
// both take the same values, and the same as yoke.
func ServerURL(server string) (string, error) {
	if server == "" {
		return "", nil
	}
	return rules.ServerURL(server)
}

// Options are what a host runs with. Run reads no flags, environment or settings of its own.
type Options struct {
	// Server is the inaba-server's URL; empty uses the saved sign-in's.
	Server string
	// Token is a static host secret; empty uses the saved sign-in beside the database.
	Token string
	// Listen also serves the API with every permission and no sign-in, on loopback only.
	Listen string
	// DataPath is the SQLite file; its folder also holds worktrees and the sign-in.
	DataPath string
	// SocketPath is the control socket the other commands talk to.
	SocketPath string
	// SettingsFiles are the settings files providers are read from, lowest first, and
	// UserFile the one the web UI's host settings write to.
	SettingsFiles []string
	UserFile      string
	// MCPBridge is the command that serves an HTTP MCP server on stdio, to which the URL is
	// added: the inaba CLI's own `mcp-bridge`. Empty leaves agents that only start MCP
	// servers as commands without the host's tools. The same CLI's `browser-mcp` runs the
	// agents' browser tools (browser.Gate).
	MCPBridge []string
	// Connected, if set, is told when the link to the server comes up and goes down.
	Connected func(bool)
}

// Run starts the host and returns once ctx ends, with nil, or a restart was asked for, with
// ErrRestart; by then its agents, modules, socket and listeners are closed.
func Run(ctx context.Context, o Options) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Agents that cannot reach HTTP MCP servers get them through the CLI.
	if len(o.MCPBridge) > 0 {
		acp.MCPBridge = o.MCPBridge
		// The same CLI runs the agents' browser tools, to answer for a browser a person has taken.
		browser.Gate = []string{o.MCPBridge[0], browser.GateCommand}
	}
	serverURL := o.Server
	// A static token connects as it is; otherwise the sign-in from `inaba login` buys access tokens.
	var tokens tokenSource = staticToken(o.Token)
	var hostID string
	if o.Token == "" && (serverURL != "" || o.Listen == "") {
		creds, err := LoadCredentials(o.DataPath)
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotSignedIn
		}
		if err != nil {
			return fmt.Errorf("sign-in %s: %w", CredentialsPath(o.DataPath), err)
		}
		serverURL = cmp.Or(serverURL, creds.Server)
		tokens = &accessTokens{creds: creds}
		hostID = creds.HostID
	}
	// First, before the database or any module is touched: a second host on the same data
	// would otherwise start modules that clear what the running one's are using. The lock is
	// the data folder's, so hosts on other data (another user's, a test's) run side by side.
	if err := os.MkdirAll(filepath.Dir(o.DataPath), 0o700); err != nil {
		return err
	}
	release, err := lock(LockPath(o.DataPath), o.DataPath)
	if err != nil {
		return err
	}
	defer release()
	if err := config.PrepareSocket(o.SocketPath); err != nil {
		return err
	}
	socket, err := control.Listen(o.SocketPath)
	if err != nil {
		return err
	}
	defer os.Remove(o.SocketPath)
	defer socket.Close()
	h := host.New()
	providers := &hostconfig.Service{Files: o.SettingsFiles, Path: o.UserFile, Host: h}
	if err := providers.Apply(); err != nil {
		return err
	}
	if err := h.OpenData(o.DataPath); err != nil {
		return fmt.Errorf("database %s: %w", o.DataPath, err)
	}
	// The process may go on after Run, so everything opened from here is closed on every way out.
	defer h.Close()
	handler, err := h.Handler()
	if err != nil {
		return err
	}
	if err := h.AddService(func(s *connect.Server) { inabav1connect.RegisterProviderConfigServiceHandler(s, providers) }); err != nil {
		return err
	}
	// A host on a static token does not know its id at the server.
	if serverURL != "" && hostID != "" {
		h.SetServer(module.Server{URL: strings.TrimSuffix(serverURL, "/"), HostID: hostID, Client: &http.Client{Transport: asHost{tokens}}})
	}
	mods, err := modules.Start(h, modules.Builtin)
	if err != nil {
		return fmt.Errorf("modules: %w", err)
	}
	defer mods.Close()
	go func() {
		// Closed on purpose only as the host stops.
		if err := control.ServeHandler(socket, h.ControlHandler()); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Error("control socket stopped", "error", err)
		}
	}()

	if o.Listen != "" {
		open, err := localOnly(o.Listen, handler)
		if err != nil {
			return err
		}
		slog.Warn("serving the API without authentication", "address", o.Listen)
		local := &http.Server{Addr: o.Listen, Handler: open}
		defer local.Close()
		go func() {
			if err := local.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("local listener stopped", "error", err)
			}
		}()
	}
	signedOut := make(chan error, 1)
	if serverURL != "" {
		go func() {
			if errors.Is(keepConnected(ctx, serverURL, tokens, handler, o.Connected), ErrSignedOut) {
				signedOut <- fmt.Errorf("%w: run inaba login --server %s to sign it in again", ErrSignedOut, serverURL)
			}
		}()
	}
	// Now that agents can be started with their tools, turns a restart cut short go on.
	h.ResumeTurns()
	select {
	case <-ctx.Done():
		return nil
	case <-h.Restarts():
		return ErrRestart
	case err := <-signedOut:
		return err
	}
}

// localOnly wraps handler for Listen, which grants every permission with no sign-in:
// it must listen on loopback only, answer only requests addressed to a loopback name
// (so a web page cannot reach it through DNS rebinding), and refuse cross-origin
// browser requests (so a web page cannot call it from the visitor's browser).
func localOnly(listen string, handler http.Handler) (http.Handler, error) {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return nil, fmt.Errorf("--listen %q: %w", listen, err)
	}
	if !isLoopback(host) {
		return nil, fmt.Errorf("--listen %q: the unauthenticated API listens on loopback only, such as 127.0.0.1:8081", listen)
	}
	open := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = strings.Trim(r.Host, "[]")
		}
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			http.Error(w, "this API answers only localhost", http.StatusForbidden)
			return
		}
		// With no server to say who is calling, local development gets every permission.
		r.Header.Set(rpc.PermissionsHeader, strings.Join(append(slices.Clone(rpc.HostPermissions), rpc.PermRestart), ","))
		r.Header.Set(rpc.UserHeader, "")
		r.Header.Del(rpc.AgentFromHeader)
		handler.ServeHTTP(w, r)
	})
	return http.NewCrossOriginProtection().Handler(open), nil
}

// isLoopback reports whether host is localhost or a loopback IP address.
func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// A host that cannot reach the server tries again after retryMin, then twice as long each time up
// to retryMax.
const (
	retryMin = 3 * time.Second
	retryMax = time.Minute
)

// retryWait is how long to wait at a step of the backoff, and the next step. Up to a quarter is
// taken off at random, so hosts a server restart dropped together do not all knock at once.
func retryWait(step time.Duration) (wait, next time.Duration) {
	return step - rand.N(step/4), min(2*step, retryMax)
}

// keepConnected keeps the host attached to the server, reconnecting when the link drops,
// until ctx ends, with nil, or the server refuses the host's sign-in for good, with ErrSignedOut.
func keepConnected(ctx context.Context, serverURL string, tokens tokenSource, handler http.Handler, connected func(bool)) error {
	step := retryMin
	for ctx.Err() == nil {
		var l net.Listener
		token, err := tokens.get(ctx)
		if err == nil {
			l, err = tunnel.Dial(ctx, serverURL, token)
		}
		// A refused access token is bought again on the next try, where a refused sign-in says so;
		// a static token cannot be renewed.
		if errors.Is(err, tunnel.ErrUnauthorized) && !tokens.forget() {
			err = ErrSignedOut
		}
		if errors.Is(err, ErrSignedOut) {
			return err
		}
		if err == nil {
			// A good connection starts the waits over.
			step = retryMin
			slog.Info("connected to the server", "server", serverURL)
			if connected != nil {
				connected(true)
			}
			// The link is let go as the host stops, which a process that goes on would otherwise keep.
			stop := context.AfterFunc(ctx, func() { l.Close() })
			err = http.Serve(l, handler)
			stop()
			l.Close()
			if connected != nil {
				connected(false)
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		var wait time.Duration
		wait, step = retryWait(step)
		if errors.Is(err, tunnel.ErrInUse) {
			// Not a dropped link: it stays refused until the other machine lets go.
			wait = time.Minute
		}
		slog.Warn("not connected to the server; retrying", "error", err, "in", wait)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
	return nil
}
