package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/store"
)

// inaba's OAuth 2.1 authorization server, for MCP clients such as claude.ai's connectors: one
// registers itself (RFC 7591), sends the person's browser to the consent page (/ui/oauth/authorize,
// GetAuthorization and Authorize), and trades the code with its PKCE verifier for a grant
// (store.KindMCPGrant), whose refresh token gives it hour-long access tokens for /mcp
// (store.KindMCPAccess). The access token's audience is /mcp alone: no other path takes its kind,
// and it is never passed on to a host. Like /mcp, all of it answers 404 while MCP connections are
// off, and while the public URL is not an https origin, which the well-known addresses need.

const (
	// oauthCodeTTL is how long a code waits for its client.
	oauthCodeTTL = time.Minute
	// mcpAccessTTL is an access token's life; mcpGrantTTL a grant's from its last refresh.
	mcpAccessTTL = time.Hour
	mcpGrantTTL  = sessionTTL
	// refreshGrace is how long a replaced refresh token is refused without revoking its grant: a
	// client that refreshes twice at once is not a thief.
	refreshGrace = 10 * time.Second
	// idleClientTTL is how long a client no one gave a grant to is kept.
	idleClientTTL = 24 * time.Hour
	// maxRedirects is the most redirect URIs a client registers.
	maxRedirects = 10
	// maxOAuthBody bounds what /oauth/register and /oauth/token read.
	maxOAuthBody = 64 << 10
)

var (
	grantTypes  = []string{"authorization_code", "refresh_token"}
	authMethods = []string{"none", "client_secret_post", "client_secret_basic"}
	// deniedSchemes run or read something in the browser rather than hand a code to an app.
	deniedSchemes = []string{"javascript", "data", "file", "vbscript", "blob", "about"}
	// appScheme is Inaba Yoke's, which only its own sign-in sends codes to.
	appScheme, _, _ = strings.Cut(appCallback, ":")
)

// oauthRoute answers 404 unless OAuth for MCP clients is offered: switched on, on an https origin.
func (s *Server) oauthRoute(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.mcpOAuth() == "" {
			http.NotFound(w, r)
			return
		}
		if s.mcpServing(w, r) {
			h(w, r)
		}
	}
}

// openCORS lets any page call an endpoint that reads no cookie, as browser-based MCP clients do.
func openCORS(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "WWW-Authenticate, Mcp-Session-Id")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Protocol-Version, Mcp-Session-Id")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// oauthError answers as RFC 6749 §5.2 and RFC 7591 §3.2.2 have errors.
func oauthError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}

// serveAuthServerMeta is RFC 8414's metadata.
func (s *Server) serveAuthServerMeta(w http.ResponseWriter, _ *http.Request) {
	base := s.mcpOAuth()
	writeJSON(w, http.StatusOK, struct {
		*oauthex.AuthServerMeta
		// inaba signs nothing, so there are no keys to point at; go-sdk's field would send "".
		JWKSURI string `json:"jwks_uri,omitempty"`
	}{AuthServerMeta: &oauthex.AuthServerMeta{
		Issuer:                                     base,
		AuthorizationEndpoint:                      base + "/ui/oauth/authorize",
		TokenEndpoint:                              base + "/oauth/token",
		RegistrationEndpoint:                       base + "/oauth/register",
		ScopesSupported:                            mcpScopes,
		ResponseTypesSupported:                     []string{"code"},
		GrantTypesSupported:                        grantTypes,
		TokenEndpointAuthMethodsSupported:          authMethods,
		CodeChallengeMethodsSupported:              []string{"S256"},
		AuthorizationResponseIssParameterSupported: true,
	}})
}

// loopback is an http redirect to an app on the person's own device (RFC 8252 §7.3), whose port
// the app picks each time. localhost is taken as clients use it (Claude Code, MCP Inspector).
func loopback(u *url.URL) bool {
	h := u.Hostname()
	return u.Scheme == "http" && (h == "127.0.0.1" || h == "::1" || h == "localhost")
}

// checkRedirect refuses a redirect URI a code must never go to: one with a fragment, a scheme that
// runs something in the browser, plain http off the device, or inaba's own apps' scheme, so no
// client catches a code meant for Inaba Yoke.
func checkRedirect(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || strings.Contains(raw, "#") {
		return errors.New("a redirect URI must be an absolute URI with no fragment")
	}
	scheme := strings.ToLower(u.Scheme)
	switch {
	case slices.Contains(deniedSchemes, scheme), scheme == appScheme:
		return errors.New("a redirect URI cannot use " + scheme + ":")
	case scheme == "https" && u.Host == "":
		return errors.New("an https redirect URI needs a host")
	case scheme == "http" && !loopback(u):
		return errors.New("plain http is only for 127.0.0.1, [::1] or localhost; use https")
	}
	return nil
}

// registered reports whether a client registered a redirect URI: exactly, or for a loopback one
// with only its port different.
func registered(c *store.OAuthClient, raw string) bool {
	if slices.Contains(c.RedirectURIs, raw) {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || !loopback(u) || strings.Contains(raw, "#") {
		return false
	}
	for _, r := range c.RedirectURIs {
		if v, err := url.Parse(r); err == nil && loopback(v) && v.Hostname() == u.Hostname() && v.User.String() == u.User.String() &&
			v.EscapedPath() == u.EscapedPath() && v.RawQuery == u.RawQuery {
			return true
		}
	}
	return false
}

// redirectHost is where a redirect sends the browser, as the person reads it: the site's host, or
// "" for an app on their own device (loopback or an app's scheme).
func redirectHost(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Scheme == "https" {
		return u.Host
	}
	return ""
}

// clientName is what a client calls itself, made safe to show: no control or formatting
// characters (a right-to-left override would turn a name around), spaces folded, 100 characters.
func clientName(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, name)), " ")
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	return cmp.Or(name, "MCP client")
}

// resourceKey is a resource URI (RFC 8707) to compare: scheme and host in lower case, no default
// port, no trailing slash.
func resourceKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" {
		return ""
	}
	scheme, host := strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	host = strings.TrimSuffix(host, map[string]string{"https": ":443", "http": ":80"}[scheme])
	return scheme + "://" + host + strings.TrimSuffix(u.EscapedPath(), "/") + "?" + u.RawQuery
}

// ourResource reports whether a resource a client asked for is /mcp.
func (s *Server) ourResource(base, raw string) bool {
	return resourceKey(raw) == resourceKey(base+"/mcp")
}

func (s *Server) serveRegister(w http.ResponseWriter, r *http.Request) {
	ip := callerAddress(r.Context())
	if !s.registrations.allow(ip) {
		oauthError(w, http.StatusTooManyRequests, "invalid_request", "too many registrations from this address; try again later")
		return
	}
	var m oauthex.ClientRegistrationMetadata
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxOAuthBody)).Decode(&m); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "send the client's metadata as JSON")
		return
	}
	method := cmp.Or(m.TokenEndpointAuthMethod, "client_secret_basic")
	if !slices.Contains(authMethods, method) {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "token_endpoint_auth_method is one of "+strings.Join(authMethods, ", "))
		return
	}
	for _, g := range m.GrantTypes {
		if !slices.Contains(grantTypes, g) {
			oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "grant_types are authorization_code and refresh_token")
			return
		}
	}
	for _, t := range m.ResponseTypes {
		if t != "code" {
			oauthError(w, http.StatusBadRequest, "invalid_client_metadata", `response_types is "code"`)
			return
		}
	}
	if len(m.RedirectURIs) == 0 || len(m.RedirectURIs) > maxRedirects {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "register between 1 and 10 redirect URIs")
		return
	}
	for _, u := range m.RedirectURIs {
		if err := checkRedirect(u); err != nil {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", err.Error())
			return
		}
	}
	// Anyone may register, so those no one gave a grant to do not pile up.
	if err := s.store.DeleteIdleOAuthClients(time.Now().Add(-idleClientTTL)); err != nil {
		slog.Warn("could not remove idle OAuth clients", "error", err)
	}
	c, secret, err := s.store.AddOAuthClient(clientName(m.ClientName), m.RedirectURIs, method, ip)
	if err != nil {
		slog.Warn("could not register an OAuth client", "error", err)
		oauthError(w, http.StatusInternalServerError, "server_error", "could not register the client; try again")
		return
	}
	slog.Info("oauth client registered", "client", c.ID, "name", c.Name, "ip", ip)
	writeJSON(w, http.StatusCreated, &oauthex.ClientRegistrationResponse{
		ClientRegistrationMetadata: oauthex.ClientRegistrationMetadata{
			RedirectURIs: c.RedirectURIs, TokenEndpointAuthMethod: method, GrantTypes: grantTypes, ResponseTypes: []string{"code"}, ClientName: c.Name,
		},
		ClientID: c.ID, ClientSecret: secret, ClientIDIssuedAt: c.CreatedAt,
	})
}

// authorization checks an authorization request as the consent page has it, and answers its
// client, what to send the browser back with (the issuer), and the scopes asked for, threads.read
// when none. Every error is the page's to show: none goes back to the client, as a redirect to a
// URI anyone may register would make inaba an open redirector.
func (s *Server) authorization(q *inabav1.AuthorizationQuery) (c *store.OAuthClient, base string, asked []string, err error) {
	on, err := s.mcpOn()
	if err != nil {
		return nil, "", nil, internal("could not read the settings", err)
	}
	if base = s.mcpOAuth(); !on || base == "" {
		return nil, "", nil, connect.NewError(connect.CodeFailedPrecondition, "MCP connections are off on this server")
	}
	invalid := func(why string) error { return connect.NewError(connect.CodeInvalidArgument, why) }
	c, err = s.store.OAuthClient(q.ClientId)
	if errors.Is(err, store.ErrNotFound) {
		return nil, "", nil, invalid("this app is not registered here; start signing in from the app again")
	}
	if err != nil {
		return nil, "", nil, internal("could not read the app", err)
	}
	switch {
	case !registered(c, q.RedirectUri):
		return nil, "", nil, invalid("this app did not register the address it asks to go back to")
	case q.ResponseType != "code":
		return nil, "", nil, invalid(`the app must ask for response_type "code"`)
	case q.CodeChallengeMethod != "S256" || !validChallenge(q.CodeChallenge):
		return nil, "", nil, invalid("the app must send an S256 code_challenge (PKCE)")
	case q.Resource != "" && !s.ourResource(base, q.Resource):
		return nil, "", nil, invalid("the app asks for another resource than this server's MCP endpoint")
	}
	for _, sc := range strings.Fields(q.Scope) {
		// offline_access is how some clients ask for a refresh token, which every grant has.
		if sc == "offline_access" {
			continue
		}
		if !slices.Contains(mcpScopes, sc) {
			return nil, "", nil, invalid("the app asks for a scope this server does not have: " + sc)
		}
		asked = append(asked, sc)
	}
	if slices.Contains(asked, scopeAct) {
		return c, base, []string{scopeRead, scopeAct}, nil
	}
	return c, base, []string{scopeRead}, nil
}

func (s *Server) GetAuthorization(ctx context.Context, q *inabav1.AuthorizationQuery) (*inabav1.Authorization, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	c, _, asked, err := s.authorization(q)
	if err != nil {
		return nil, err
	}
	grants, err := s.store.Tokens(store.KindMCPGrant, p.user.ID)
	if err != nil {
		return nil, internal("could not read the grants", err)
	}
	return &inabav1.Authorization{
		ClientName: c.Name, RedirectHost: redirectHost(q.RedirectUri), Scopes: asked,
		FirstTime: !slices.ContainsFunc(grants, func(t store.Token) bool { return t.ClientID == c.ID }),
	}, nil
}

func (s *Server) Authorize(ctx context.Context, req *inabav1.AuthorizeRequest) (*inabav1.AuthorizeResponse, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	q := req.GetQuery()
	if q == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "send the app's request")
	}
	c, base, _, err := s.authorization(q)
	if err != nil {
		return nil, err
	}
	back := url.Values{"iss": {base}}
	if q.State != "" {
		back.Set("state", q.State)
	}
	if req.Deny {
		back.Set("error", "access_denied")
	} else {
		if len(req.Scopes) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "allow at least one thing, or deny")
		}
		scopes, err := s.tokenScopes(req.Scopes)
		if err != nil {
			return nil, err
		}
		back.Set("code", s.keepCode(&appCode{
			user: p.user.ID, challenge: q.CodeChallenge, client: c.ID, redirect: q.RedirectUri, scopes: scopes, resource: q.Resource,
		}, oauthCodeTTL))
	}
	u, _ := url.Parse(q.RedirectUri)
	query := u.Query()
	for k, v := range back {
		query[k] = v
	}
	u.RawQuery = query.Encode()
	return &inabav1.AuthorizeResponse{RedirectUrl: u.String()}, nil
}

// tokenClient is the client calling the token endpoint, signed in as it registered: a public client
// by its id alone, and refused if it sends a secret it was never given; another by its secret, in
// the form or as HTTP Basic.
func (s *Server) tokenClient(r *http.Request) (*store.OAuthClient, error) {
	id, secret, basic := r.BasicAuth()
	if basic {
		// RFC 6749 §2.3.1 form-encodes them first.
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
		if f := r.PostForm.Get("client_id"); f != "" && f != id {
			return nil, store.ErrNotFound
		}
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	c, err := s.store.OAuthClient(id)
	if err != nil {
		return nil, err
	}
	if c.AuthMethod == "none" && secret == "" || c.AuthMethod != "none" && c.CheckClientSecret(secret) {
		return c, nil
	}
	return nil, store.ErrNotFound
}

func (s *Server) serveToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, maxOAuthBody)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "send the request form-encoded")
		return
	}
	form := r.PostForm
	c, err := s.tokenClient(r)
	if errors.Is(err, store.ErrNotFound) {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "this client is not registered here, or did not sign in as it registered")
		return
	}
	if err != nil {
		slog.Warn("could not read an OAuth client", "error", err)
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "try again")
		return
	}
	base := s.mcpOAuth()
	if res := form.Get("resource"); res != "" && !s.ourResource(base, res) {
		oauthError(w, http.StatusBadRequest, "invalid_target", "this server's only resource is its MCP endpoint, "+base+"/mcp")
		return
	}
	ip, agent := callerAddress(r.Context()), cutAgent(r.UserAgent())
	var grant *store.Token
	var refresh, access string
	switch form.Get("grant_type") {
	case "authorization_code":
		code := s.takeCode(form.Get("code"))
		res := form.Get("resource")
		verifier := form.Get("code_verifier")
		// RFC 7636 4.1: a verifier is 43 to 128 characters; a code bound to a resource is redeemed only for it.
		if code == nil || code.client != c.ID || code.redirect != form.Get("redirect_uri") || len(verifier) < 43 || len(verifier) > 128 || !verifies(verifier, code.challenge) ||
			code.resource != "" && resourceKey(res) != resourceKey(code.resource) {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "this code expired, was used, or is not this client's; sign in again")
			return
		}
		grant, refresh, access, err = s.store.NewMCPGrant(code.user, c, code.scopes, redirectHost(code.redirect), ip, agent, mcpGrantTTL, mcpAccessTTL)
		if err == nil {
			slog.Info("mcp grant", "user", code.user, "client", c.ID, "grant", grant.ID, "scopes", grant.Scopes)
		}
	case "refresh_token":
		var ended []string
		grant, refresh, access, ended, err = s.store.RefreshMCPGrant(form.Get("refresh_token"), c.ID, mcpGrantTTL, mcpAccessTTL, refreshGrace)
		if err == nil {
			s.endSignIns("", ended...) // the access tokens this refresh replaced
		}
		if errors.Is(err, store.ErrReused) {
			// Someone else may hold a copy: the grant ends, and the person grants it again.
			slog.Warn("mcp refresh token used again; grant revoked", "client", c.ID, "tokens", ended, "ip", ip)
			s.endSignIns("", ended...)
		}
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrReused) {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "this refresh token is not good; sign in again")
			return
		}
		if err == nil {
			if err := s.store.UsedToken(grant.ID, ip, agent, time.Now()); err != nil {
				slog.Warn("could not record a grant's use", "error", err)
			}
		}
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "grant_type is authorization_code or refresh_token")
		return
	}
	if err != nil {
		slog.Warn("could not save an MCP grant", "error", err)
		oauthError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "try again")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": access, "token_type": "Bearer", "expires_in": int(mcpAccessTTL / time.Second),
		"refresh_token": refresh, "scope": strings.Join(grant.ScopeList(), " "),
	})
}
