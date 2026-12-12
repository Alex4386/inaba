// Package server is inaba-server: sign-in, the host registry, and the relay that
// forwards API calls to hosts.
package server

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/hashicorp/yamux"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/time/rate"
	"google.golang.org/genproto/googleapis/api/annotations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/gen/openapi"
	"github.com/Alex4386/inaba/internal/geoip"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/selfupdate"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/tunnel"
	"github.com/Alex4386/inaba/internal/version"
	"github.com/Alex4386/inaba/internal/webui"
	"github.com/Alex4386/inaba/scripts"
)

const (
	sessionCookie = "inaba_session"
	sessionTTL    = 30 * 24 * time.Hour
	// slideAfter is how much of a sign-in's life goes by before using it gives it a whole one
	// again: a sign-in in use does not run out, and is written at most once a slideAfter.
	slideAfter = 24 * time.Hour
	// usedEvery is how often a token's last use is written: what a person sees of it, not worth a
	// write on every request.
	usedEvery = 5 * time.Minute
)

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("-"), bcrypt.DefaultCost)

type Config struct {
	// DataPath is the SQLite file holding users, hosts and tokens.
	DataPath string
	// PublicURL is how browsers reach the server, such as https://inaba.example.com.
	// It decides the OIDC redirect address and whether cookies are marked Secure.
	PublicURL string
	// ICEURLs are the STUN servers browsers and hosts use to connect directly.
	ICEURLs []string
	OIDC    OIDCConfig
	// TrustedProxies are the reverse proxies whose X-Forwarded-For and X-Real-IP headers
	// say who the client is. From any other peer those headers are ignored.
	TrustedProxies []netip.Prefix
	// FrameAncestors are the pages that may show the web UI in a frame, as CSP
	// frame-ancestors sources: 'self', 'none', or http(s) origins and host patterns such
	// as https://*.example.com. Empty means 'self'; ["*"] sends no frame header at all.
	FrameAncestors []string
	// NotifyPrivate lets notification channels post to addresses inside the server's
	// network: loopback, private, link-local and the like.
	NotifyPrivate bool
	// PushRelay forwards the apps' notifications to the push relay each device names (internal/pushrelay),
	// sealed to the device; off, the apps get none and cannot register for them.
	PushRelay bool
	// PushRelays, when set, are the only relays devices may name, by origin (scheme://host[:port]);
	// these may be plain http or inside the server's network, as a relay on the same LAN is. Empty,
	// any https relay outside the server's network is taken.
	PushRelays []string
	// MaxMind is the MaxMind account GeoIP may download with, from the configuration file; its
	// Edition is "" when there is none. Administrators choose it as a source but never see its key.
	MaxMind geoip.MaxMind
}

type Server struct {
	inabav1connect.UnimplementedAuthServiceHandler
	inabav1connect.UnimplementedHostServiceHandler
	inabav1connect.UnimplementedPresenceServiceHandler

	cfg   Config
	store *store.Store
	oidc  *oidcFlow

	mu    sync.Mutex
	links map[string]*link
	// ceremonies are open passkey prompts, by id.
	ceremonies map[string]*ceremony
	// present is where each signed-in browser was last, by user and client id.
	present map[string]*presence
	// seats is who drives each session, by host and thread id: a key of present (account and client id).
	seats map[string]string
	// seatSeq orders what hosts are told of seats (tellSeats).
	seatSeq uint64
	// logins are machines waiting to be approved as hosts, by user code.
	logins map[string]*hostLogin
	// appCodes are apps' single sign-ons waiting for ExchangeAppCode, by code.
	appCodes map[string]*appCode
	// onboardToken is non-empty while first-time setup is open.
	onboardToken string
	// geo is GeoIP, which locate asks: the place an address is in, such as "Seoul, South Korea", in
	// the first of langs it has a name in, "" when it does not know or GeoIP is off; local for an
	// address inside a network, which is not looked up.
	geo    *geo
	locate func(ip string, langs []string) (place string, local bool)

	// senders push to devices, by platform; vapidPublic is what browsers subscribe with.
	senders     map[string]push.Sender
	vapidPublic string
	// relayKey is the server's public key for push relays, base64url, when push.relay.enable is on.
	relayKey string
	// channels delivers to people's notification channels.
	channels *push.Channels
	// pushSlots bounds the pushes on their way at once.
	pushSlots chan struct{}
	// channelSlots bounds the channel deliveries on their way at once; deliveries tracks
	// them, so tests can wait for them.
	// shortcut: a delivery waiting for a slot is a goroutine, unbounded while questions bypass the alert limit; queue them if that is ever abused.
	channelSlots chan struct{}
	deliveries   sync.WaitGroup
	// alertLimits pace each host's alerts, by host id, under mu; kept here so a host that
	// reconnects does not start with a full budget again.
	alertLimits map[string]*rate.Limiter
	// activities are the Live Activities app devices follow threads with, by thread.
	activitiesMu sync.Mutex
	activities   map[activityKey][]*liveActivity
	// seenPhases are threads' last phases, for activities given after them (followActivity).
	seenPhases map[activityKey]seenPhase
	// activityLater are the threads whose activities wait to be told what the agent is doing (pushActivityLater).
	activityLater map[activityKey]*time.Timer
	// liveStamp is the last state's stamp (stamp).
	liveStamp int64
	// watchers are the open WatchNotifications calls, by account id, then by call.
	watchersMu sync.Mutex
	watchers   map[string]map[chan *inabav1.Notification]struct{}
	// watchLive are live states held for calls that fell behind (tellWatchersLive), the latest of each thread.
	watchLive map[chan *inabav1.Notification]map[activityKey]*inabav1.Notification
	// ipGuesses and accountGuesses pace password and one-time-code checks.
	ipGuesses, accountGuesses *attempts
	// registrations paces OAuth clients registering themselves, by address (oauth.go).
	registrations *attempts
	// totpSteps is the last time step whose code each user signed in with, by user id, under mu.
	// shortcut: in memory, so a restart lets a code seen just before it be used once more; store it if that matters.
	totpSteps map[string]int64
	// frameHeaders are the headers the web UI is served with to say who may frame it.
	frameHeaders map[string]string
	// calls are the signed-in requests under way, so ending a sign-in ends them too.
	callsMu sync.Mutex
	calls   map[*openCall]struct{}
	// reachActs paces what agents do through AgentLinkService.
	reachActs reachLimits
	// withdraws are the notifications pushed lately, and those taken back (withdraw.go).
	withdraws withdrawals
	// life ends as the server closes (Close), and bg are the goroutines that outlive the call that started
	// them, which Close waits for; closed, under mu, starts no more.
	life   context.Context
	stop   context.CancelFunc
	bg     sync.WaitGroup
	closed bool
	// askSlots bounds the hosts asked at once where a Live Activity's thread is, and asking is the threads
	// being asked, under activitiesMu (askPhase).
	askSlots chan struct{}
	asking   map[activityKey]bool
	// hostBack is closed as the first host connects (WakeApps).
	hostBack     chan struct{}
	hostBackOnce sync.Once
}

// link is a connected host.
type link struct {
	session *yamux.Session
	proxy   *httputil.ReverseProxy
}

// client calls the host's own services over the tunnel, as the server does; close it when done.
func (l *link) client() (*connect.Client, func()) {
	transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return l.session.Open() }}
	return connect.NewClient(connecthttp.NewTransport(&http.Client{Transport: transport}, "http://host")), transport.CloseIdleConnections
}

func New(ctx context.Context, cfg Config) (*Server, error) {
	frames, err := frameHeaders(cfg.FrameAncestors)
	if err != nil {
		return nil, err
	}
	st, err := store.Open(cfg.DataPath)
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg: cfg, store: st, links: map[string]*link{}, frameHeaders: frames,
		// A client gets ten tries at once, then five a minute. An account gets twice the
		// tries and refills twice as fast, so no single client can keep it locked.
		ipGuesses:      &attempts{every: 12 * time.Second, burst: 10},
		accountGuesses: &attempts{every: 6 * time.Second, burst: 20},
		// Ten an hour from an address: a person adds a connector now and then.
		registrations: &attempts{every: 6 * time.Minute, burst: 10},
		askSlots:      make(chan struct{}, askSlots),
		hostBack:      make(chan struct{}),
	}
	s.life, s.stop = context.WithCancel(context.Background())
	s.geo = newGeo(st, cfg.DataPath, cfg.MaxMind)
	s.locate = s.geo.locate
	if err := s.setUpPush(); err != nil {
		return nil, err
	}
	if cfg.OIDC.Issuer != "" {
		if s.oidc, err = newOIDCFlow(ctx, cfg); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// spawn runs f on a goroutine of its own that Close waits for, and says whether it did: not once the server closes.
func (s *Server) spawn(f func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.bg.Go(f)
	return true
}

// closeDeliveries is how long Close waits for channel deliveries on their way.
var closeDeliveries = 5 * time.Second

// Close lets the hosts go, waits for what the server runs in the background, and closes its store.
func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	links := slices.Collect(maps.Values(s.links))
	s.mu.Unlock()
	s.stop()
	for _, l := range links {
		_ = l.session.Close()
	}
	s.bg.Wait()
	// A channel's retries take up to 45 seconds and do not watch the server's life: they are given a few
	// seconds, so a stop is not held past what a container's stop allows (10 seconds by default).
	delivered := make(chan struct{})
	go func() { s.deliveries.Wait(); close(delivered) }()
	select {
	case <-delivered:
	case <-time.After(closeDeliveries):
	}
	return s.store.Close()
}

// OnboardingToken prepares first-time setup. On a server with no account it returns
// the token that lets the holder create the first one, through /onboarding#token=...;
// otherwise it returns "". The token lives only in this process.
func (s *Server) OnboardingToken() (string, error) {
	users, err := s.store.Users()
	if err != nil || len(users) > 0 {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onboardToken = store.RandomPassword() + store.RandomPassword()
	return s.onboardToken, nil
}

func (s *Server) Handler() (http.Handler, error) {
	rpcServer := connect.NewServer()
	inabav1connect.RegisterAuthServiceHandler(rpcServer, s)
	inabav1connect.RegisterHostServiceHandler(rpcServer, s)
	inabav1connect.RegisterPresenceServiceHandler(rpcServer, s)
	inabav1connect.RegisterAdminServiceHandler(rpcServer, admin{s})
	inabav1connect.RegisterNotificationServiceHandler(rpcServer, notifications{s: s})
	inabav1connect.RegisterAgentReachServiceHandler(rpcServer, agentReach{s})
	inabav1connect.RegisterAgentLinkServiceHandler(rpcServer, agentLink{s})
	// The REST mapping claims "/" on its mux, so the API gets a mux of its own.
	api := http.NewServeMux()
	if err := rpc.Mount(api, rpcServer); err != nil {
		return nil, err
	}
	ui := webui.Handler()
	mux := http.NewServeMux()
	mux.HandleFunc(tunnel.Path, s.serveTunnel)
	// A host's REST API sits beside the server's own, under the same version prefix:
	// /v1/hosts/{id}/threads is the host's /v1/threads.
	mux.HandleFunc("/v1/hosts/{id}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		s.serveHost(w, r, "/v1/"+r.PathValue("rest"))
	})
	// Connect procedures carry their version in their own name (inaba.v1.Service/Method).
	mux.HandleFunc("/hosts/{id}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.PathValue("rest"), "inaba.") {
			http.NotFound(w, r)
			return
		}
		s.serveHost(w, r, "/"+r.PathValue("rest"))
	})
	// Automations' webhooks, for callers without an account: the host checks the
	// automation's own secret, which the relay would otherwise drop with Authorization.
	mux.HandleFunc("POST /hooks/{id}/{automation}", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, rpc.MaxHookBody)
		r.Header.Del(rpc.HookTokenHeader)
		if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			r.Header.Set(rpc.HookTokenHeader, token)
		}
		s.serveHost(w, r, "/hooks/"+r.PathValue("automation"))
	})
	// Where an authorization server sends the browser back once someone signed a host in to one
	// of its MCP servers; no account either: the host checks the sign-in's state.
	mux.HandleFunc("GET /oauth/mcp/{id}/callback", func(w http.ResponseWriter, r *http.Request) {
		s.serveHost(w, r, "/oauth/mcp/callback")
	})
	// Each server is someone's own: nothing on it is for search engines.
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "User-agent: *\nDisallow: /\n")
	})
	// curl -fsSL <server>/install.sh | sh: open to anyone, as on GitHub, and it signs the machine in here,
	// at the address the script was fetched from when the server is not told its own.
	channel := selfupdate.ChannelOf(version.String())
	mux.HandleFunc("GET /install.sh", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		addr, guessed := s.address(r)
		_, _ = io.WriteString(w, installScript(addr, channel, guessed))
	})
	// irm <server>/install.ps1 | iex: the same for Windows.
	mux.HandleFunc("GET /install.ps1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		addr, guessed := s.address(r)
		_, _ = io.WriteString(w, installPowerShell(addr, channel, guessed))
	})
	mux.HandleFunc("GET /openapi.yaml", serveYAML(openapi.Document))
	mux.Handle("GET /docs", http.RedirectHandler("/ui/docs.html", http.StatusFound))
	if s.oidc != nil {
		mux.HandleFunc("GET /auth/oidc/login", s.oidc.login)
		mux.HandleFunc("GET /auth/oidc/callback", func(w http.ResponseWriter, r *http.Request) { s.oidc.callback(s, w, r) })
	}
	// MCP clients, while an administrator allows them (mcp.go).
	serveMCP, serveMeta := s.mcpHandlers()
	mux.HandleFunc("/mcp", serveMCP)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", serveMeta)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", serveMeta)
	// And their OAuth sign-in (oauth.go), on the same switch.
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.oauthRoute(openCORS(s.serveAuthServerMeta)))
	for _, method := range []string{"POST", "OPTIONS"} {
		mux.HandleFunc(method+" /oauth/register", s.oauthRoute(openCORS(s.serveRegister)))
		mux.HandleFunc(method+" /oauth/token", s.oauthRoute(openCORS(s.serveToken)))
	}
	// The consent page is never framed, whatever pages may frame the rest of the app: a frame lets
	// a page trick the click on Allow.
	mux.HandleFunc("GET /ui/oauth/authorize", s.oauthRoute(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		http.StripPrefix("/ui", ui).ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /v1/avatars/{id}", s.serveAvatar)
	mux.HandleFunc("PUT /v1/geoip/database", s.serveGeoIPUpload)
	// The host itself, which the pattern above would otherwise redirect to its trailing slash.
	mux.Handle("/v1/hosts/{id}", api)
	mux.Handle("/ui/", http.StripPrefix("/ui", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only the configured pages may frame the app, since a frame lets a page trick a click.
		for k, v := range s.frameHeaders {
			w.Header().Set(k, v)
		}
		ui.ServeHTTP(w, r)
	})))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case isAPI(r.URL.Path):
			api.ServeHTTP(w, r)
		case r.URL.Path == "/":
			http.Redirect(w, r, "/ui/", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})
	// Browsers send the session cookie with any request to this site, so a state-changing
	// request a browser marks as coming from another origin is refused. Callers that are
	// not browsers send neither Origin nor Sec-Fetch-Site and pass, as do safe methods
	// such as the tunnel's WebSocket GET and the OIDC callback.
	csrf := http.NewCrossOriginProtection()
	// Webhooks carry their own secret, not the session, so any origin may call them.
	csrf.AddInsecureBypassPattern("POST /hooks/{id}/{automation}")
	// /mcp reads no cookie, only a Bearer token, so there is no sign-in for another site to ride;
	// browser-based MCP clients call it from their own origin.
	csrf.AddInsecureBypassPattern("/mcp")
	// Nor do the OAuth endpoints MCP clients call from wherever they run: a client's secret or a
	// code with its verifier is their credential.
	csrf.AddInsecureBypassPattern("POST /oauth/register")
	csrf.AddInsecureBypassPattern("POST /oauth/token")
	if s.cfg.PublicURL != "" {
		// A proxy that rewrites Host would otherwise make the app's own origin look foreign.
		u, err := url.Parse(s.cfg.PublicURL)
		if err != nil {
			return nil, fmt.Errorf("public URL: %w", err)
		}
		if err := csrf.AddTrustedOrigin(u.Scheme + "://" + u.Host); err != nil {
			return nil, fmt.Errorf("public URL: %w", err)
		}
	}
	return s.withClientIP(csrf.Handler(s.authenticate(mux))), nil
}

// frameSource is a CSP host-source: an optional http(s) scheme, a host that may start
// with "*.", and an optional port.
var frameSource = regexp.MustCompile(`^(https?://)?(\*\.)?[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*(:([0-9]{1,5}|\*))?$`)

// frameHeaders checks the frame-ancestors sources and returns the headers that carry them.
func frameHeaders(sources []string) (map[string]string, error) {
	if len(sources) == 0 {
		sources = []string{"'self'"}
	}
	if len(sources) == 1 && sources[0] == "*" {
		return nil, nil
	}
	for _, v := range sources {
		alone := v == "'none'" || v == "*"
		if (alone && len(sources) > 1) || !(alone || v == "'self'" || frameSource.MatchString(v)) {
			return nil, fmt.Errorf("frame ancestor %q: use 'self', 'none', * alone, or an http(s) origin such as https://*.example.com", v)
		}
	}
	h := map[string]string{"Content-Security-Policy": "frame-ancestors " + strings.Join(sources, " ")}
	// Old browsers know only X-Frame-Options, which cannot name other sites; it is sent
	// for the default alone, so it never contradicts the policy.
	if len(sources) == 1 && sources[0] == "'self'" {
		h["X-Frame-Options"] = "SAMEORIGIN"
	}
	return h, nil
}

// Paths that work without signing in. Everything else under an API prefix needs it;
// the web UI's own files do not, since the sign-in page is one of them.
var public = withREST(
	inabav1connect.AuthServiceGetConfigProcedure, inabav1connect.AuthServiceLoginProcedure, inabav1connect.AuthServiceOnboardProcedure,
	// An app finishing single sign-on holds a code and its verifier, not yet a token.
	inabav1connect.AuthServiceExchangeAppCodeProcedure, inabav1connect.AuthServiceStartAppLoginProcedure, inabav1connect.AuthServicePollAppLoginProcedure,
	// A machine signing in as a host has no account; it holds a device code or a refresh token.
	inabav1connect.HostServiceStartHostLoginProcedure, inabav1connect.HostServicePollHostLoginProcedure, inabav1connect.HostServiceRefreshHostTokenProcedure,
	// Signing in with a passkey starts without an account.
	inabav1connect.AuthServiceBeginPasskeyLoginProcedure, inabav1connect.AuthServiceFinishPasskeyLoginProcedure,
)

// withREST adds each Connect procedure's REST path, read from its google.api.http option, so a
// path changed in the proto moves the REST route and its way past sign-in together.
func withREST(procedures ...string) []string {
	paths := slices.Clone(procedures)
	for _, p := range procedures {
		d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(strings.ReplaceAll(strings.TrimPrefix(p, "/"), "/", ".")))
		if err != nil {
			panic(fmt.Sprintf("public procedure %s: %v", p, err))
		}
		rule, _ := proto.GetExtension(d.(protoreflect.MethodDescriptor).Options(), annotations.E_Http).(*annotations.HttpRule)
		path := cmp.Or(rule.GetGet(), rule.GetPost(), rule.GetPut(), rule.GetPatch(), rule.GetDelete())
		// public matches whole paths, so a templated one could never match.
		if path == "" || strings.Contains(path, "{") {
			panic(fmt.Sprintf("public procedure %s has no fixed REST path", p))
		}
		paths = append(paths, path)
	}
	return paths
}

// isAPI reports whether a path belongs to the server's own API, REST or Connect.
func isAPI(path string) bool {
	return strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/inaba.v1.")
}

type ctxKey struct{}

type trustedKey struct{}

// trust marks every call on a server as coming from the local control socket, whose
// caller is an administrator by virtue of having opened it.
func trust(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		return next(context.WithValue(ctx, trustedKey{}, true), spec, stream)
	}
}

// require fails unless the caller may do what the permission covers. A call that is
// neither from a signed-in account nor from the control socket is refused.
func require(ctx context.Context, permission string) error {
	if ctx.Value(trustedKey{}) != nil {
		return nil
	}
	if p := currentUser(ctx); p != nil && p.user.Can(permission) {
		return nil
	}
	return connect.NewError(connect.CodePermissionDenied, "an administrator has to allow your account to manage "+permission)
}

func isAdmin(ctx context.Context) bool {
	p := currentUser(ctx)
	return p != nil && p.user != nil && p.user.Admin
}

func requireAdmin(ctx context.Context) error {
	if ctx.Value(trustedKey{}) != nil {
		return nil
	}
	if p := currentUser(ctx); p != nil && p.user.Admin {
		return nil
	}
	return connect.NewError(connect.CodePermissionDenied, "only an administrator can manage accounts")
}

type principal struct {
	user  *store.User
	token *store.Token
}

func currentUser(ctx context.Context) *principal {
	p, _ := ctx.Value(ctxKey{}).(*principal)
	return p
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !(isAPI(p) || strings.HasPrefix(p, "/hosts/")) || slices.Contains(public, p) {
			next.ServeHTTP(w, r)
			return
		}
		secret, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		// Hosts call the agent link with their own token, which stands for the host and is taken only here.
		if strings.HasPrefix(p, "/"+inabav1connect.AgentLinkServiceName+"/") {
			t, err := s.store.LookupToken(secret)
			if !bearer || err != nil || (t.Kind != store.KindHost && t.Kind != store.KindHostAccess) {
				writeError(w, http.StatusUnauthorized, "unauthenticated", "a host calls this with its own token")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), hostKey{}, t.Owner)))
			return
		}
		if !bearer {
			if c, err := r.Cookie(sessionCookie); err == nil {
				secret = c.Value
			}
		}
		t, err := s.store.LookupToken(secret)
		var u *store.User
		// A host's tokens stand for the host, never for a user.
		if err == nil && (t.Kind == store.KindSession || t.Kind == store.KindAPI || t.Kind == store.KindApp) {
			u, err = s.store.User(t.Owner)
		}
		// A token or user that is not there reads as not signed in. A store that could not say (closing as the
		// server stops, or busy) does not: an app signs itself out at "unauthenticated", and its sign-in is still good.
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusServiceUnavailable, "unavailable", "could not check the sign-in; try again")
			return
		}
		if u == nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "sign in, or send an API token as a Bearer token")
			return
		}
		// The browser drops its cookie at the age it was given, so it gets the new one.
		if s.touch(r, t) && !bearer {
			http.SetCookie(w, s.sessionCookie(secret))
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer s.track(ctx, t, cancel)()
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, ctxKey{}, &principal{user: u, token: t})))
	})
}

// touch records a token's use and slides a sign-in on, reporting whether it slid.
func (s *Server) touch(r *http.Request, t *store.Token) (extended bool) {
	// Only sign-ins expire (a browser's, an app's); a token made in settings does not, and stays so.
	// An MCP client's access token keeps its hour: its grant slides at each refresh instead.
	if t.ExpiresAt != nil && t.Kind != store.KindMCPAccess && time.Until(*t.ExpiresAt) < sessionTTL-slideAfter {
		if expires, err := s.store.ExtendToken(t.ID, sessionTTL); err != nil {
			slog.Warn("could not extend a sign-in", "error", err)
		} else {
			t.ExpiresAt, extended = &expires, true
		}
	}
	// A new address is written at once, for the sign-in's history; the same one at most every usedEvery.
	if ip, now := callerAddress(r.Context()), time.Now(); t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= usedEvery || ip != t.LastIP {
		if err := s.store.UsedToken(t.ID, ip, cutAgent(r.UserAgent()), now); err != nil {
			slog.Warn("could not record a sign-in's use", "error", err)
		}
	}
	return extended
}

// writeError answers in the JSON shape Connect clients read errors from.
// unreachableHeader marks a relayed call the host never got, as when it restarts, apart from
// one it answered with an error of its own: the web waits for the host rather than show it.
const unreachableHeader = "Inaba-Host"

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message})
}

// startSession signs a user in from the browser named by agent and returns the cookie.
func (s *Server) startSession(ctx context.Context, u *store.User, agent string) (*http.Cookie, error) {
	agent = cutAgent(agent)
	_, secret, err := s.store.NewSignIn(store.KindSession, u.ID, agent, callerAddress(ctx), agent, sessionTTL)
	if err != nil {
		return nil, err
	}
	return s.sessionCookie(secret), nil
}

// sessionCookie carries a browser's sign-in for as long as it lasts.
func (s *Server) sessionCookie(secret string) *http.Cookie {
	return &http.Cookie{
		Name: sessionCookie, Value: secret, Path: "/", MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.cfg.PublicURL, "https://"),
	}
}

func (s *Server) GetConfig(context.Context, *inabav1.GetConfigRequest) (*inabav1.GetConfigResponse, error) {
	s.mu.Lock()
	onboarding := s.onboardToken != ""
	s.mu.Unlock()
	if onboarding {
		// An account made from the CLI in the meantime ends setup too.
		users, err := s.store.Users()
		onboarding = err == nil && len(users) == 0
	}
	mcpOn, err := s.mcpOn()
	if err != nil {
		slog.Warn("could not read whether MCP connections are on", "error", err)
	}
	return &inabav1.GetConfigResponse{
		OidcEnabled: s.oidc != nil, OidcName: s.cfg.OIDC.Name, IceUrls: s.cfg.ICEURLs, NeedsOnboarding: onboarding,
		Version: version.String(), McpEnabled: mcpOn,
	}, nil
}

func (s *Server) Onboard(ctx context.Context, req *inabav1.OnboardRequest) (*inabav1.User, error) {
	if req.Username == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "choose a username")
	}
	if err := checkPassword(req.Password); err != nil {
		return nil, err
	}
	// Held across the whole check-and-create, so two requests cannot both be first.
	s.mu.Lock()
	defer s.mu.Unlock()
	users, err := s.store.Users()
	if err != nil {
		return nil, internal("could not check the accounts", err)
	}
	if s.onboardToken == "" || len(users) > 0 || subtle.ConstantTimeCompare([]byte(req.Token), []byte(s.onboardToken)) != 1 {
		return nil, connect.NewError(connect.CodePermissionDenied, "this setup link is not valid any more; sign in, or restart the server for a new link")
	}
	u, err := s.store.AddLocalUser(req.Username, req.Password, true, nil)
	if err != nil {
		return nil, internal("could not save the account", err)
	}
	s.onboardToken = ""
	cookie, err := s.startSession(ctx, u, "")
	if err != nil {
		return nil, internal("could not save the session", err)
	}
	if info, ok := connect.CallInfoForServerContext(ctx); ok {
		info.ResponseHeader().Add("Set-Cookie", cookie.String())
	}
	return userMessage(u), nil
}

func (s *Server) Login(ctx context.Context, req *inabav1.LoginRequest) (*inabav1.User, error) {
	// One check covers both steps, so each guess at the password or the code costs one try.
	if err := s.allowGuess(ctx, req.Username); err != nil {
		return nil, err
	}
	u, err := s.store.LocalUser(req.Username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, internal("could not check the account", err)
	}
	// Compare against a dummy hash for unknown names, so timing does not reveal them.
	hash := dummyHash
	if u != nil {
		hash = []byte(u.PasswordHash)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(req.Password)) != nil || u == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "wrong username or password")
	}
	// The second step, for an account that has it: asked for only once the password is right.
	if u.TOTPSecret != "" {
		if req.TotpCode == "" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "enter the code from your authenticator app")
		}
		if !s.checkTotp(u.ID, u.TOTPSecret, req.TotpCode) {
			return nil, connect.NewError(connect.CodeUnauthenticated, "that code does not match")
		}
	}
	s.guessed(req.Username)
	return s.signIn(ctx, u)
}

// internal is an error the caller cannot fix; the cause stays in the server.
func internal(message string, cause error) error {
	return connect.NewError(connect.CodeInternal, message).WithCause(cause)
}

func (s *Server) Logout(ctx context.Context, _ *inabav1.LogoutRequest) (*inabav1.LogoutResponse, error) {
	p := currentUser(ctx)
	if p.token.Kind == store.KindSession {
		if err := s.deleteToken(p.token.ID, p.user.ID); err != nil {
			return nil, err
		}
	}
	if info, ok := connect.CallInfoForServerContext(ctx); ok {
		info.ResponseHeader().Add("Set-Cookie", (&http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1}).String())
	}
	return &inabav1.LogoutResponse{}, nil
}

func (s *Server) WhoAmI(ctx context.Context, _ *inabav1.WhoAmIRequest) (*inabav1.User, error) {
	return userMessage(currentUser(ctx).user), nil
}

func tokenMessage(t *store.Token) *inabav1.Token {
	return &inabav1.Token{Id: t.ID, Name: t.Name, CreatedAt: timestamppb.New(t.CreatedAt), Scopes: t.ScopeList()}
}

func (s *Server) CreateToken(ctx context.Context, req *inabav1.CreateTokenRequest) (*inabav1.CreateTokenResponse, error) {
	return s.newToken(currentUser(ctx).user.ID, req.Name, req.Scopes)
}

// madeTokens are the tokens people made, for the whole API and for MCP clients, of owner or of
// everyone for "", oldest first.
func (s *Server) madeTokens(owner string) ([]store.Token, error) {
	tokens, err := s.store.Tokens(store.KindAPI, owner)
	if err != nil {
		return nil, err
	}
	scoped, err := s.store.Tokens(store.KindMCP, owner)
	tokens = append(tokens, scoped...)
	slices.SortStableFunc(tokens, func(a, b store.Token) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return tokens, err
}

func (s *Server) ListTokens(ctx context.Context, _ *inabav1.ListTokensRequest) (*inabav1.ListTokensResponse, error) {
	tokens, err := s.madeTokens(currentUser(ctx).user.ID)
	if err != nil {
		return nil, internal("could not read the tokens", err)
	}
	res := &inabav1.ListTokensResponse{}
	for i := range tokens {
		res.Tokens = append(res.Tokens, tokenMessage(&tokens[i]))
	}
	return res, nil
}

func (s *Server) RevokeToken(ctx context.Context, req *inabav1.RevokeTokenRequest) (*inabav1.RevokeTokenResponse, error) {
	return &inabav1.RevokeTokenResponse{}, s.deleteToken(req.Id, currentUser(ctx).user.ID)
}

// deleteToken removes a token of the given owner.
func (s *Server) deleteToken(id, owner string) error {
	ended, err := s.store.DeleteToken(id, owner)
	if errors.Is(err, store.ErrNotFound) {
		return connect.NewError(connect.CodeNotFound, "no token "+id)
	}
	if err != nil {
		return internal("could not save the change", err)
	}
	s.endSignIns("", ended...)
	return nil
}

// Every signed-in user can reach every shared host; a personal host only its owner.

func (s *Server) hostMessage(h *store.Host) *inabav1.Host {
	s.mu.Lock()
	_, online := s.links[h.ID]
	s.mu.Unlock()
	m := &inabav1.Host{Id: h.ID, Name: h.Name, Online: online, CreatedAt: timestamppb.New(h.CreatedAt), Shared: h.Owner == "", Os: h.OS, Arch: h.Arch, Icon: h.Icon, Image: h.Image, OwnerTakesSeats: h.OwnerTakesSeats}
	if h.LastSeen != nil {
		m.LastSeen = timestamppb.New(*h.LastSeen)
	}
	if len(h.System) > 0 {
		system := &inabav1.SystemInfo{}
		if proto.Unmarshal(h.System, system) == nil {
			m.System = system
		}
	}
	return m
}

var validPlatform = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

// userID is the signed-in caller's id, "" for the control socket or a caller without an account.
func userID(ctx context.Context) string {
	if p := currentUser(ctx); p != nil && p.user != nil {
		return p.user.ID
	}
	return ""
}

func (s *Server) CreateHost(ctx context.Context, req *inabav1.CreateHostRequest) (*inabav1.CreateHostResponse, error) {
	owner := ""
	if req.Shared {
		if err := require(ctx, store.PermSharedHosts); err != nil {
			return nil, err
		}
	} else if owner = userID(ctx); owner == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a personal host belongs to an account; register a shared one here instead")
	}
	name, err := hostName(req.Name)
	if err != nil {
		return nil, err
	}
	h, secret, err := s.store.AddHost(name, owner)
	if err != nil {
		return nil, internal("could not save the host", err)
	}
	return &inabav1.CreateHostResponse{Host: s.hostMessage(h), Secret: secret}, nil
}

func (s *Server) ListHosts(ctx context.Context, req *inabav1.ListHostsRequest) (*inabav1.ListHostsResponse, error) {
	if req.GetAll() {
		if err := requireAdmin(ctx); err != nil {
			return nil, err
		}
	}
	hosts, err := s.store.HostsFor(userID(ctx))
	if ctx.Value(trustedKey{}) != nil || req.GetAll() {
		// The control socket answers to whoever runs the server, who sees every host; so does the admin panel.
		hosts, err = s.store.Hosts()
	}
	if err != nil {
		return nil, internal("could not read the hosts", err)
	}
	res := &inabav1.ListHostsResponse{}
	for i := range hosts {
		res.Hosts = append(res.Hosts, s.hostFor(ctx, &hosts[i]))
	}
	return res, nil
}

// reachable returns a host the caller may reach; one they cannot is answered as missing, so its
// id gives nothing away.
func (s *Server) reachable(ctx context.Context, id string) (*store.Host, error) {
	h, err := s.store.Host(id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && s.placeOf(ctx, h) == "") {
		return nil, connect.NewError(connect.CodeNotFound, "no host "+id)
	}
	if err != nil {
		return nil, internal("could not read the host", err)
	}
	return h, nil
}

// manageable returns a host whose look the caller may change: anyone who may change its settings.
func (s *Server) manageable(ctx context.Context, id string) (*store.Host, error) {
	h, err := s.reachable(ctx, id)
	if err != nil {
		return nil, err
	}
	if p := s.placeOf(ctx, h); p != placeOwner && p != placeAdmin && !slices.Contains(s.hostGrants(ctx, h, currentUser(ctx).user), store.PermHostSettings) {
		return nil, connect.NewError(connect.CodePermissionDenied, "you may not change this host's settings")
	}
	return h, nil
}

// removable returns a host the caller may rename or remove: their own, any as an administrator,
// or a shared one with the shared-hosts permission. A member or manager of someone's host works
// in it but does not get to take it away from its owner.
func (s *Server) removable(ctx context.Context, id string) (*store.Host, error) {
	h, err := s.reachable(ctx, id)
	if err != nil {
		return nil, err
	}
	if p := s.placeOf(ctx, h); p == placeOwner || p == placeAdmin {
		return h, nil
	}
	if h.Owner == "" {
		if err := require(ctx, store.PermSharedHosts); err != nil {
			return nil, err
		}
		return h, nil
	}
	return nil, connect.NewError(connect.CodePermissionDenied, "only the host's owner renames or removes it")
}

var validIcon = regexp.MustCompile(`^[a-z0-9-]{0,32}$`)

const maxHostImage = 256 << 10

// hostName is a host's name as typed, trimmed, or why it cannot be one. Registering a
// host, approving its sign-in and renaming it all hold to it.
func hostName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || rpc.LongName(name) {
		return "", connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("a name is 1 to %d characters", rpc.MaxName))
	}
	return name, nil
}

func (s *Server) UpdateHost(ctx context.Context, req *inabav1.UpdateHostRequest) (*inabav1.Host, error) {
	changes := map[string]any{}
	if req.Name != nil {
		name, err := hostName(*req.Name)
		if err != nil {
			return nil, err
		}
		changes["name"] = name
	}
	if req.Icon != nil {
		if !validIcon.MatchString(*req.Icon) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "an icon is named in lowercase letters, digits and -")
		}
		changes["icon"] = *req.Icon
	}
	if req.Image != nil {
		// Only a picture, and a small one: it is shown to everyone the host is shown to.
		if *req.Image != "" {
			if _, _, err := rpc.Picture("a picture", *req.Image, maxHostImage, false); err != nil {
				return nil, err
			}
		}
		changes["image"] = *req.Image
	}
	find := s.manageable
	if req.Name != nil || req.Restricted != nil || req.OwnerTakesSeats != nil {
		find = s.removable
	}
	h, err := find(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	if req.Restricted != nil {
		if !isAdmin(ctx) && ctx.Value(trustedKey{}) == nil {
			return nil, connect.NewError(connect.CodePermissionDenied, "only an administrator keeps a shared host to its members")
		}
		if h.Owner != "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "a personal host is kept to its members already")
		}
		changes["restricted"] = *req.Restricted
	}
	if req.OwnerTakesSeats != nil {
		// A shared host has no owner to let in; removable already keeps it to the owner and administrators.
		if h.Owner == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, "only a personal host has an owner to take seats")
		}
		changes["owner_takes_seats"] = *req.OwnerTakesSeats
	}
	if len(changes) > 0 {
		if err := s.store.UpdateHost(h.ID, changes); err != nil {
			return nil, internal("could not save the change", err)
		}
		if h, err = s.store.Host(h.ID); err != nil {
			return nil, internal("could not read the host", err)
		}
		// Its Live Activities show its name.
		if req.Name != nil {
			go s.liveHostRenamed(h.ID)
		}
	}
	return s.hostMessage(h), nil
}

func (s *Server) DeleteHost(ctx context.Context, req *inabav1.DeleteHostRequest) (*inabav1.DeleteHostResponse, error) {
	if _, err := s.removable(ctx, req.Id); err != nil {
		return nil, err
	}
	err := s.store.DeleteHost(req.Id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, "no host "+req.Id)
	}
	if err != nil {
		return nil, internal("could not save the change", err)
	}
	s.dropLink(req.Id)
	return &inabav1.DeleteHostResponse{}, nil
}

// dropLink closes the link of a host that was removed, which its tunnel would otherwise keep.
func (s *Server) dropLink(hostID string) {
	s.mu.Lock()
	l := s.links[hostID]
	delete(s.links, hostID)
	s.mu.Unlock()
	if l != nil {
		_ = l.session.Close()
	}
}

// serveTunnel is where a host connects. It holds the connection until it drops.
func (s *Server) serveTunnel(w http.ResponseWriter, r *http.Request) {
	secret, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	t, err := s.store.LookupToken(secret)
	if err != nil || (t.Kind != store.KindHost && t.Kind != store.KindHostAccess) {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "unknown host secret")
		return
	}
	hostID := t.Owner
	host, err := s.store.Host(hostID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "unknown host")
		return
	}
	// What the host runs on, kept for the web UI's icons; anything odd is left out.
	if os, arch, ok := strings.Cut(r.Header.Get(tunnel.PlatformHeader), "/"); ok && validPlatform.MatchString(os) && validPlatform.MatchString(arch) {
		host.OS, host.Arch = os, arch
		if err := s.store.SetHostPlatform(hostID, os, arch); err != nil {
			slog.Warn("could not record the host's platform", "host", hostID, "error", err)
		}
	}
	// One link a host: while the one it has answers, another machine signed in as the same host
	// is refused, so the two do not take the host from each other in turn. One that no longer
	// answers is replaced, as for a host back from a dropped network before its old link is seen gone.
	if s.answers(hostID) {
		writeError(w, http.StatusConflict, "already_connected", tunnel.ErrInUse.Error())
		return
	}
	session, err := tunnel.Accept(w, r)
	if err != nil {
		return
	}
	l := &link{session: session, proxy: &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme, pr.Out.URL.Host = "http", "host"
			// serveHost already set the path the host should see on the incoming request.
			pr.Out.URL.Path, pr.Out.URL.RawPath = pr.In.URL.Path, ""
			// The host trusts the server's check; the user's credentials stay here.
			pr.Out.Header.Del("Cookie")
			pr.Out.Header.Del("Authorization")
			// Only the server's own calls for agents (AgentLinkService) say a message comes from one.
			pr.Out.Header.Del(rpc.AgentFromHeader)
			// The host enforces these. Set, never passed through, so a caller cannot claim more.
			// A webhook call has no account behind it, and so no permissions.
			var granted []string
			var user, token, expires string
			if p := currentUser(pr.In.Context()); p != nil && p.user != nil {
				user = p.user.ID
				// A direct connection made with this call skips the server: it is told when the sign-in ends.
				if p.token != nil {
					token = p.token.ID
					if p.token.ExpiresAt != nil {
						expires = p.token.ExpiresAt.UTC().Format(time.RFC3339)
					}
				}
				// As the host stands now, not as it was when it connected: roles and restrictions change.
				if h, err := s.store.Host(hostID); err == nil {
					granted = s.grantsOn(pr.In.Context(), h, p.user)
				}
			}
			pr.Out.Header.Set(rpc.PermissionsHeader, strings.Join(granted, ","))
			pr.Out.Header.Set(rpc.UserHeader, user)
			pr.Out.Header.Set(rpc.TokenHeader, token)
			pr.Out.Header.Set(rpc.TokenExpiresHeader, expires)
		},
		Transport: &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) { return session.Open() },
		},
		// The host's answer is served from the app's own origin, where the session cookie lives:
		// it may set no cookies and never run as a page, whatever type it claims.
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("Set-Cookie")
			res.Header.Del("Clear-Site-Data")
			res.Header.Set("X-Content-Type-Options", "nosniff")
			res.Header.Set("Content-Security-Policy", "sandbox; default-src 'none'")
			return nil
		},
		// Streams must reach the client as they are produced.
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			w.Header().Set(unreachableHeader, "unreachable")
			writeError(w, http.StatusBadGateway, "unavailable", "the host did not answer")
		},
	}}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = session.Close()
		return
	}
	// Until it has recorded the host leaving, which Close waits for.
	s.bg.Add(1)
	defer s.bg.Done()
	old := s.links[hostID]
	s.links[hostID] = l
	// A host that restarted knows no seats; one back after this server restarted holds ones it no longer has.
	s.tellSeats(hostID)
	s.mu.Unlock()
	if old != nil {
		_ = old.session.Close()
	}
	slog.Info("host connected", "host", hostID)
	s.hostBackOnce.Do(func() { close(s.hostBack) })
	s.spawn(func() { s.recordSystem(hostID, l) })
	s.spawn(func() { s.watchAlerts(hostID, l) })
	<-session.CloseChan()
	if err := s.store.SawHost(hostID, nil); err != nil {
		slog.Warn("could not record when the host left", "host", hostID, "error", err)
	}
	s.mu.Lock()
	if s.links[hostID] == l {
		delete(s.links, hostID)
	}
	s.mu.Unlock()
	slog.Info("host disconnected", "host", hostID)
}

// pingTimeout is how long a host's link gets to answer before another may take its place.
const pingTimeout = 3 * time.Second

// answers reports whether the host's link, if it has one, still answers.
func (s *Server) answers(hostID string) bool {
	s.mu.Lock()
	l := s.links[hostID]
	s.mu.Unlock()
	if l == nil {
		return false
	}
	done := make(chan error, 1)
	go func() { _, err := l.session.Ping(); done <- err }()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(pingTimeout):
		return false
	}
}

// serveHost forwards a request to the host named in its path, as hostPath on the host.
func (s *Server) serveHost(w http.ResponseWriter, r *http.Request, hostPath string) {
	// The alert stream is the server's own line to the host; a browser has no business on it.
	if strings.Contains(hostPath, inabav1connect.AlertServiceName) {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	l := s.links[r.PathValue("id")]
	s.mu.Unlock()
	// Someone else's personal host, or one that cannot be looked up, is answered as missing.
	// A webhook call, which has no account, is let through: the host checks the automation's own secret.
	// So is an MCP sign-in's callback, which the host checks by its state.
	h, err := s.store.Host(r.PathValue("id"))
	if !strings.HasPrefix(hostPath, "/hooks/") && hostPath != "/oauth/mcp/callback" && (err != nil || s.placeOf(r.Context(), h) == "") {
		writeError(w, http.StatusNotFound, "not_found", "no host "+r.PathValue("id"))
		return
	}
	if l == nil {
		w.Header().Set(unreachableHeader, "unreachable")
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the host is not connected")
		return
	}
	r = r.Clone(r.Context())
	r.URL.Path, r.URL.RawPath = hostPath, ""
	l.proxy.ServeHTTP(w, r)
}

// address is the server's address: its public URL, or else the one r reached it at, its scheme and host as a
// trusted proxy says them in X-Forwarded-Proto and X-Forwarded-Host. "" for a host that is not a plain name.
// guessed says the http in it is a guess: plain http, with no trusted proxy saying how the request came, as
// when a proxy in front ends TLS without being trusted, so the script tries https itself.
func (s *Server) address(r *http.Request) (addr string, guessed bool) {
	if s.cfg.PublicURL != "" {
		return s.link(""), false
	}
	scheme, host := "http", r.Host
	guessed = r.TLS == nil
	if r.TLS != nil {
		scheme = "https"
	}
	if s.trusted(parseIP(r.RemoteAddr)) {
		if p := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); p == "http" || p == "https" {
			scheme, guessed = p, false
		}
		if h := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); h != "" {
			host = h
		}
	}
	if !requestHost.MatchString(host) {
		return "", false
	}
	return scheme + "://" + host, guessed
}

// requestHost is a host as a Host header has it: a name or an IPv4 address, or a bracketed IPv6 one, and a port.
var requestHost = regexp.MustCompile(`^([A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(:[0-9]{1,5})?$`)

// installScript is scripts/install.sh with the server's address as the one it signs in to by
// default, single-quoted for the shell, and a prerelease server's channel as the default, so its
// hosts get a build that speaks to it while only prereleases exist.
func installScript(server, channel string, guessedHTTP bool) string {
	quoted := "'" + strings.ReplaceAll(server, "'", `'\''`) + "'"
	script := strings.Replace(scripts.Install, "\ndefault_server=''\n", "\ndefault_server="+quoted+"\n", 1)
	if guessedHTTP {
		script = strings.Replace(script, "\nguessed_http=''\n", "\nguessed_http=1\n", 1)
	}
	if channel == selfupdate.PreRelease {
		script = strings.Replace(script, "\nchannel=${INABA_CHANNEL:-release}\n", "\nchannel=${INABA_CHANNEL:-pre-release}\n", 1)
	}
	return script
}

// installPowerShell is scripts/install.ps1 filled in as installScript fills install.sh. In a
// PowerShell single-quoted string a quote is doubled, and the curly single quotes count as quotes too.
func installPowerShell(server, channel string, guessedHTTP bool) string {
	quoted := "'" + strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b").Replace(server) + "'"
	script := strings.Replace(scripts.InstallPS, "\n$defaultServer = ''\n", "\n$defaultServer = "+quoted+"\n", 1)
	if guessedHTTP {
		script = strings.Replace(script, "\n$guessedHttp = ''\n", "\n$guessedHttp = '1'\n", 1)
	}
	if channel == selfupdate.PreRelease {
		script = strings.Replace(script, "\n$defaultChannel = 'release'\n", "\n$defaultChannel = 'pre-release'\n", 1)
	}
	return script
}

func serveYAML(doc []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(doc)
	}
}
