package devices

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	pathpkg "path"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/Alex4386/inaba/internal/rpc"
)

// The hub's paths that are served, as Expo's own device panel uses them. Anything else, such
// as /vendor/*/exec, which runs commands on the host, is never passed on.
var (
	// Paths that answer GET and HEAD.
	readPaths = paths(
		`/api/devices`,
		`/vendor/serve-sim/api`,
		`/vendor/serve-sim/api/screenshot`,
		`/vendor/serve-sim/api/event-log(/events)?`,
		`/vendor/serve-sim/helper/[^/]+/(stream\.mjpeg|stream\.avcc|config|health|ax|foreground)`,
		`/vendor/serve-sim/helper/[^/]+/panel/(1|3)/stream\.avcc`,
		`/vendor/serve-sim/helper/[^/]+/webrtc/(offer|close)`,
		`/vendor/serve-sim/appstate`,
		`/vendor/serve-emu/api`,
		`/vendor/serve-emu/api/(devices|screenshot|stream-mode|stream-settings|accessibility|fold)`,
		`/vendor/serve-emu/health`,
	)
	// Paths that take other methods; one not among readPaths takes no GET.
	mutablePaths = paths(
		`/vendor/serve-sim/api/screenshot`,
		// WebRTC signalling opens and closes a view of the stream: reading.
		`/vendor/serve-sim/helper/[^/]+/webrtc/(offer|close)`,
		`/vendor/serve-emu/webrtc/(offer|close)`,
		`/vendor/serve-emu/api/(screenshot|stream-mode|stream-settings)`,
		`/vendor/serve-emu/api/fold`,
	)
	wsPaths = paths(
		`/api/devices/ws`,
		`/vendor/serve-sim/helper/ws`,
		`/vendor/serve-emu/ws`,
	)
	// Changing how a device streams or folds is using it, as its input is.
	operatePath     = regexp.MustCompile(`/api/(stream-(mode|settings)|fold)$`)
	screenshotPaths = []string{"/vendor/serve-sim/api/screenshot", "/vendor/serve-emu/api/screenshot"}
)

// Compressed streams would be held back to compress; the hub talks over loopback.
var hubTransport = &http.Transport{DisableCompression: true}

func paths(patterns ...string) []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, p := range patterns {
		out = append(out, regexp.MustCompile("^"+p+"$"))
	}
	return out
}

func matches(ps []*regexp.Regexp, path string) bool {
	return slices.ContainsFunc(ps, func(p *regexp.Regexp) bool { return p.MatchString(path) })
}

// serveHub serves the hub's streams and input to people, through inaba-server, which says who
// is calling. Reading needs only to reach the host; using a device needs what opening one does.
func (s *service) serveHub(w http.ResponseWriter, r *http.Request) {
	path := "/" + r.PathValue("rest")
	// A hub that resolves . and .. would otherwise reach paths the list does not name.
	if path != pathpkg.Clean(path) {
		http.NotFound(w, r)
		return
	}
	upgrade := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	// The session cookie rides along on a WebSocket from another origin of the same site, and
	// the server's cross-origin check skips GETs, so a socket is refused here unless it is inaba's.
	if upgrade && !sameOrigin(r) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	methodPaths := mutablePaths
	if read {
		methodPaths = readPaths
	}
	ws := matches(wsPaths, path)
	switch {
	case upgrade && !ws, !upgrade && !ws && !matches(readPaths, path) && !matches(mutablePaths, path):
		http.NotFound(w, r)
		return
	case !upgrade && !ws && !matches(methodPaths, path):
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	operates := (ws && path != "/api/devices/ws") || (!read && operatePath.MatchString(path))
	if operates && !slices.Contains(strings.Split(r.Header.Get(rpc.PermissionsHeader), ","), rpc.PermThreadsAnywhere) {
		http.Error(w, "an administrator has to allow your account to manage "+rpc.PermThreadsAnywhere, http.StatusForbidden)
		return
	}
	// A browser sees a refused upgrade only as a dropped socket, so it asks a socket's path
	// over plain HTTP to learn whether it may; that answer is all it gets.
	if ws && !upgrade {
		http.Error(w, "a WebSocket is served here", http.StatusUpgradeRequired)
		return
	}
	s.mu.Lock()
	h := s.hub
	s.mu.Unlock()
	if h == nil {
		http.Error(w, "the device hub is not running", http.StatusServiceUnavailable)
		return
	}
	// A screenshot of a device is taken here, as the agent's are.
	if device := r.URL.Query().Get("device"); device != "" && slices.Contains(screenshotPaths, path) {
		secure(w.Header())
		png, err := s.screenshot(r.Context(), device)
		if err != nil {
			http.Error(w, rpc.ErrorMessage(err), rpc.HTTPStatus(connect.CodeOf(err)))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
		return
	}
	// A device's socket is open while someone watches it, so a device they took is given back once none do.
	// shortcut: a person's input while an agent has the device is held back only by the panel, as the
	// socket also carries Android's picture; filter its messages here should that need enforcing.
	if device := r.URL.Query().Get("device"); upgrade && device != "" {
		s.view(device, 1)
		defer s.view(device, -1)
	}
	target, _ := url.Parse(h.origin)
	(&httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme, pr.Out.URL.Host = target.Scheme, target.Host
			pr.Out.URL.Path, pr.Out.URL.RawPath = path, ""
			pr.Out.Host = ""
			scrub(pr.Out.Header, target.String(), h.token)
		},
		Transport:     hubTransport,
		FlushInterval: -1,
		ModifyResponse: func(res *http.Response) error {
			// The hub's cookies and site clearing would land on inaba's origin.
			res.Header.Del("Set-Cookie")
			res.Header.Del("Clear-Site-Data")
			secure(res.Header)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			secure(w.Header())
			http.Error(w, "the device hub did not answer", http.StatusBadGateway)
		},
	}).ServeHTTP(w, r)
}

// sameOrigin reports whether a browser marks the request as from the page's own origin;
// callers that are not browsers send neither header.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin" || site == "none"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

// scrub takes the caller's credentials and inaba's own headers off a request to the hub,
// and gives it the hub's token. Origin, which the hub checks on changes, is the hub's.
func scrub(h http.Header, origin, token string) {
	for name := range h {
		lower := strings.ToLower(name)
		if lower == "cookie" || lower == "authorization" || lower == "dpop" || lower == "accept-encoding" ||
			strings.HasPrefix(lower, "x-forwarded-") || strings.HasPrefix(lower, "x-inaba-") {
			h.Del(name)
		}
	}
	if h.Get("Origin") != "" {
		h.Set("Origin", origin)
	}
	h.Set("Authorization", "Bearer "+token)
}

// secure marks what the hub answers as data, never a page on inaba's origin, and its streams
// as not to be stored or transformed.
func secure(h http.Header) {
	h.Set("Cache-Control", "no-store, no-transform")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
}
