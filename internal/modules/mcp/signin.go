package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/version"
)

// The host signs in to an address server as the MCP authorization spec has it, once for every
// thread on it, and its agents reach the server through a proxy of the host's on loopback, which
// signs their calls: they never see the token.

// signInRow is the host's sign-in to one server, as JSON: apart from the server's row, so the
// server's own data never carries a token.
type signInRow struct {
	ID   string `gorm:"primaryKey"`
	Data []byte
}

func (signInRow) TableName() string { return "mcp_sign_ins" }

// signIn is the client the host signed in as, and what it got.
type signIn struct {
	Config oauth2.Config
	Token  *oauth2.Token
}

// signInTimeout is how long a sign-in waits for the browser to come back.
const signInTimeout = 10 * time.Minute

// callbackPath is where inaba-server passes /oauth/mcp/{host_id}/callback to on the host, and
// where the host's loopback takes the browser back (loopbackRedirect).
const callbackPath = "/oauth/mcp/callback"

// errNoSignIn is a browser's return no sign-in waits for: its state is unknown, run out or used.
var errNoSignIn = errors.New("this sign-in has run out or was used already: start it again")

// pending is a sign-in waiting for the browser, by its state.
type pending struct {
	server string
	// The callback's query.
	query chan url.Values
	// How the sign-in ended.
	done chan error
}

// oauthClient reaches MCP and authorization servers. Its own transport, with a dialer, opts out
// of the SDK's guard against private addresses: a host's servers are often on its own network.
var oauthClient = &http.Client{Timeout: 30 * time.Second, Transport: http.DefaultTransport.(*http.Transport).Clone()}

func (s *service) loadSignIns() error {
	if err := s.db.AutoMigrate(&signInRow{}); err != nil {
		return err
	}
	var rows []signInRow
	if err := s.db.Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		g := &signIn{}
		if err := json.Unmarshal(r.Data, g); err != nil {
			return err
		}
		s.signIns[r.ID] = g
	}
	return nil
}

// keepSignIn stores the server's sign-in, or forgets it for nil; the caller holds s.mu.
func (s *service) keepSignIn(id string, g *signIn) {
	if g == nil {
		delete(s.signIns, id)
	} else {
		s.signIns[id] = g
	}
	if s.db == nil {
		return
	}
	var err error
	if g == nil {
		err = s.db.Delete(&signInRow{ID: id}).Error
	} else {
		data, _ := json.Marshal(g)
		err = s.db.Save(&signInRow{ID: id, Data: data}).Error
	}
	if err != nil {
		slog.Error("could not save a sign-in to an MCP server", "server", id, "error", err.Error())
	}
}

// setSignIn sets what the server's sign-in is; the caller holds s.mu.
func (s *service) setSignIn(id string, state inabav1.McpSignIn) {
	if m := s.servers[id]; m != nil && m.SignIn != state {
		m.SignIn = state
		s.save(m)
	}
}

// ask sends the server an MCP initialize, as an agent would first, with its headers: a server
// that wants a sign-in answers 401.
func ask(ctx context.Context, address string, headers map[string]string) (*http.Request, *http.Response, error) {
	body := `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"inaba","version":` + fmt.Sprintf("%q", version.String()) + `}}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := oauthClient.Do(req)
	return req, res, err
}

// probe finds out whether an address server asks for a sign-in, unless the host has one.
func (s *service) probe(id string) {
	s.mu.Lock()
	m := s.servers[id]
	if m == nil || m.Url == "" || s.probing[id] {
		s.mu.Unlock()
		return
	}
	s.probing[id] = true
	address, headers := m.Url, maps.Clone(m.Headers)
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, res, err := ask(ctx, address, headers)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.probing, id)
	if err != nil {
		return
	}
	_ = res.Body.Close()
	if m := s.servers[id]; m == nil || m.Url != address || s.signIns[id] != nil {
		return
	}
	state := inabav1.McpSignIn_MCP_SIGN_IN_NOT_NEEDED
	if res.StatusCode == http.StatusUnauthorized {
		state = inabav1.McpSignIn_MCP_SIGN_IN_SIGNED_OUT
	}
	s.setSignIn(id, state)
}

func (s *service) BeginMcpServerSignIn(ctx context.Context, req *inabav1.BeginMcpServerSignInRequest) (*inabav1.BeginMcpServerSignInResponse, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	u, redirect, _, err := s.beginSignIn(ctx, req.Id, req.RedirectUri)
	if err != nil {
		return nil, err
	}
	return &inabav1.BeginMcpServerSignInResponse{AuthorizationUrl: u, RedirectUri: redirect}, nil
}

func (s *service) CompleteMcpServerSignIn(ctx context.Context, req *inabav1.CompleteMcpServerSignInRequest) (*inabav1.CompleteMcpServerSignInResponse, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	// complete takes an empty id for any server's sign-in, as the loopback's callback does.
	if req.Id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "which MCP server's sign-in: the id is empty")
	}
	q, err := callbackQuery(req.CallbackUrl)
	if err != nil || q.Get("state") == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "paste the whole address the browser ended at, with its ?code=…&state=…")
	}
	if _, err := s.complete(ctx, req.Id, q); errors.Is(err, errNoSignIn) {
		return nil, connect.NewError(connect.CodeNotFound, err.Error())
	} else if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	return &inabav1.CompleteMcpServerSignInResponse{}, nil
}

// loopbackRedirect is the host's own callback on loopback, on the proxy's listener, for a server
// with local_sign_in: its authorization server allows no other redirect for a client that
// registers itself (Atlassian's, unless its admin lists inaba's domain), and the host's browsers
// reach it. 127.0.0.1, not localhost, which a browser may try at ::1 first.
func (s *service) loopbackRedirect() string {
	return "http://" + s.listener.Addr().String() + callbackPath
}

// beginSignIn starts signing in to the server, and answers the authorization URL to open, where the
// browser comes back to, and what the sign-in ends with once it does or it runs out (signInTimeout).
// A server with local_sign_in and no client id comes back to the host's loopback; the rest to
// redirect, inaba-server's callback for this host, which a client id was registered with.
func (s *service) beginSignIn(ctx context.Context, id, redirect string) (authorizationURL, redirectURI string, ended <-chan error, err error) {
	s.mu.Lock()
	m := s.servers[id]
	if m != nil {
		m = cloneServer(m)
	}
	s.mu.Unlock()
	if m == nil {
		return "", "", nil, connect.NewError(connect.CodeNotFound, "no MCP server "+id)
	}
	if m.Url == "" {
		return "", "", nil, connect.NewError(connect.CodeFailedPrecondition, "only an MCP server at an address signs in")
	}
	redirectURI = redirect
	if m.LocalSignIn && m.OauthClientId == "" {
		redirectURI = s.loopbackRedirect()
	} else if u, err := url.Parse(redirect); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", nil, connect.NewError(connect.CodeInvalidArgument, "the redirect URI must be http or https")
	}
	askCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	first, res, err := ask(askCtx, m.Url, m.Headers)
	if err != nil {
		return "", "", nil, connect.NewError(connect.CodeUnavailable, "could not reach "+m.Name+": "+err.Error())
	}
	if res.StatusCode != http.StatusUnauthorized {
		_ = res.Body.Close()
		s.mu.Lock()
		if s.signIns[m.Id] == nil {
			s.setSignIn(m.Id, inabav1.McpSignIn_MCP_SIGN_IN_NOT_NEEDED)
		}
		s.mu.Unlock()
		return "", "", nil, connect.NewError(connect.CodeFailedPrecondition, m.Name+" does not ask for a sign-in")
	}

	p := &pending{server: m.Id, query: make(chan url.Values, 1), done: make(chan error, 1)}
	opened := make(chan string, 1)
	cfg := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL:           redirectURI,
		RequestRefreshToken:   true,
		AcceptUnadvertisedIss: true,
		Client:                oauthClient,
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs:            []string{redirectURI},
			ClientName:              "inaba",
			GrantTypes:              []string{"authorization_code", "refresh_token"},
			ResponseTypes:           []string{"code"},
			TokenEndpointAuthMethod: "none",
		}},
		AuthorizationCodeFetcher: func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			u, err := url.Parse(args.URL)
			if err != nil {
				return nil, err
			}
			state := u.Query().Get("state")
			s.mu.Lock()
			s.pending[state] = p
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				delete(s.pending, state)
				s.mu.Unlock()
			}()
			opened <- args.URL
			select {
			case q := <-p.query:
				if e := q.Get("error"); e != "" {
					return nil, errors.New(strings.TrimSpace(e + ": " + q.Get("error_description")))
				}
				return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
		NewTokenSource: func(ctx context.Context, c *oauth2.Config, t *oauth2.Token) (oauth2.TokenSource, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			// Not for an address changed while the browser was out: this token was issued for the old one.
			if cur := s.servers[m.Id]; cur == nil || cur.Url != m.Url {
				return nil, errors.New("the server's address changed meanwhile")
			}
			s.keepSignIn(m.Id, &signIn{Config: *c, Token: t})
			s.setSignIn(m.Id, inabav1.McpSignIn_MCP_SIGN_IN_SIGNED_IN)
			return c.TokenSource(ctx, t), nil
		},
	}
	if m.OauthClientId != "" {
		cfg.PreregisteredClient = &oauthex.ClientCredentials{ClientID: m.OauthClientId}
		if m.OauthClientSecret != "" {
			cfg.PreregisteredClient.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: m.OauthClientSecret}
		}
	}
	handler, err := auth.NewAuthorizationCodeHandler(cfg)
	if err != nil {
		_ = res.Body.Close()
		return "", "", nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	failed, done := make(chan error, 1), make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), signInTimeout)
		defer cancel()
		err := handler.Authorize(ctx, first, res)
		p.done <- err
		failed <- err
		done <- err
	}()
	select {
	case u := <-opened:
		return u, redirectURI, done, nil
	case err := <-failed:
		if err == nil {
			err = errors.New("the server did not say how to sign in")
		}
		msg := "could not start signing in to " + m.Name + ": " + err.Error()
		if m.OauthClientId == "" && (strings.Contains(err.Error(), "no configured client registration methods") || strings.Contains(err.Error(), "failed to register client")) {
			msg = m.Name + " does not register clients itself: set the OAuth client id it gave you"
		}
		return "", "", nil, connect.NewError(connect.CodeFailedPrecondition, msg)
	case <-ctx.Done():
		// The discovery goes on, and a link it gives is never opened.
		return "", "", nil, connect.NewError(connect.CodeDeadlineExceeded, "the server took too long to say how to sign in")
	}
}

func (s *service) SignOutMcpServer(ctx context.Context, req *inabav1.SignOutMcpServerRequest) (*inabav1.SignOutMcpServerResponse, error) {
	if err := rpc.May(ctx, rpc.PermHostSettings); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.servers[req.Id] == nil {
		return nil, connect.NewError(connect.CodeNotFound, "no MCP server "+req.Id)
	}
	if s.signIns[req.Id] != nil {
		s.keepSignIn(req.Id, nil)
		s.setSignIn(req.Id, inabav1.McpSignIn_MCP_SIGN_IN_SIGNED_OUT)
	}
	return &inabav1.SignOutMcpServerResponse{}, nil
}

var page = template.Must(template.New("").Parse(`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>inaba</title><body style="font: 16px system-ui, sans-serif; margin: 4em 2em; text-align: center">{{.}}`))

// serveCallback is where the browser comes back from the authorization server, on the host's
// loopback or through inaba-server, with no account: the state, which only the sign-in it started
// knows, is what admits it, once.
// callbackQuery is the query of an address pasted from a browser's address bar, read without parsing it as a URL:
// Safari on iPhone copies it without its http://, which url.Parse refuses ("127.0.0.1:port/…" reads as a scheme), and
// a long one can come wrapped, with spaces or line breaks in it.
func callbackQuery(pasted string) (url.Values, error) {
	raw := strings.Join(strings.Fields(pasted), "")
	if i := strings.IndexByte(raw, '?'); i >= 0 {
		raw = raw[i+1:]
	}
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw = raw[:i]
	}
	return url.ParseQuery(raw)
}

func (s *service) serveCallback(w http.ResponseWriter, r *http.Request) {
	name, err := s.complete(r.Context(), "", r.URL.Query())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, errNoSignIn):
		w.WriteHeader(http.StatusBadRequest)
		_ = page.Execute(w, "This sign-in has run out or was used already. Start it again.")
	case r.Context().Err() != nil:
	case err != nil:
		w.WriteHeader(http.StatusBadRequest)
		_ = page.Execute(w, "Could not sign in to "+name+": "+err.Error())
	default:
		_ = page.Execute(w, "Signed in to "+name+". You can close this window.")
	}
}

// complete hands a browser's return to the sign-in its state started, of server id unless id is
// empty, once, and answers the server's name and how the sign-in ended.
func (s *service) complete(ctx context.Context, id string, q url.Values) (name string, err error) {
	s.mu.Lock()
	p := s.pending[q.Get("state")]
	if p != nil && id != "" && p.server != id {
		p = nil
	}
	if p != nil {
		delete(s.pending, q.Get("state"))
		if m := s.servers[p.server]; m != nil {
			name = m.Name
		}
	}
	s.mu.Unlock()
	if p == nil {
		return "", errNoSignIn
	}
	p.query <- q
	select {
	case err = <-p.done:
		return name, err
	case <-ctx.Done():
		return name, ctx.Err()
	}
}

// startProxy opens the loopback proxy signed-in servers are given to agents at, which is also where
// sign-ins come back to (loopbackRedirect).
func (s *service) startProxy() error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("could not open the MCP sign-in proxy: %w", err)
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	s.listener, s.secret = l, hex.EncodeToString(b)
	mux := http.NewServeMux()
	mux.HandleFunc("/{secret}/{id}", s.serveProxy)
	mux.HandleFunc("GET "+callbackPath, s.serveCallback)
	go func() { _ = http.Serve(l, mux) }()
	return nil
}

func (s *service) stopProxy() {
	if s.listener != nil {
		_ = s.listener.Close()
	}
}

// proxyURL is where an agent reaches the server through the host; the secret in its path keeps
// other local users out.
func (s *service) proxyURL(id string) string {
	return "http://" + s.listener.Addr().String() + "/" + s.secret + "/" + id
}

func (s *service) serveProxy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	m := s.servers[id]
	s.mu.Unlock()
	if subtle.ConstantTimeCompare([]byte(r.PathValue("secret")), []byte(s.secret)) != 1 || m == nil || m.Url == "" {
		http.NotFound(w, r)
		return
	}
	target, err := url.Parse(m.Url)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	(&httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL, pr.Out.Host = target, ""
			pr.Out.Header.Del("Authorization")
		},
		Transport: signer{s, id},
		// Streamable HTTP answers with server-sent events, which must reach the agent as they come.
		FlushInterval: -1,
	}).ServeHTTP(w, r)
}

// signer sends an agent's call to the server with the host's token; a call refused with it is
// sent once more with a refreshed one, and refused again, the sign-in is marked expired.
type signer struct {
	s  *service
	id string
}

func (t signer) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		var err error
		if body, err = io.ReadAll(req.Body); err != nil {
			return nil, err
		}
		_ = req.Body.Close()
	}
	send := func(token string) (*http.Response, error) {
		out := req.Clone(req.Context())
		out.Body = io.NopCloser(bytes.NewReader(body))
		out.Header.Set("Authorization", "Bearer "+token)
		return http.DefaultTransport.RoundTrip(out)
	}
	token, err := t.s.token(req.Context(), t.id, "")
	if err != nil {
		if refused(err) {
			t.expired()
		}
		return nil, err
	}
	res, err := send(token)
	if err != nil || res.StatusCode != http.StatusUnauthorized {
		return res, err
	}
	if token, err = t.s.token(req.Context(), t.id, token); err == nil {
		_ = res.Body.Close()
		if res, err = send(token); err != nil || res.StatusCode != http.StatusUnauthorized {
			return res, err
		}
		t.expired()
	} else if refused(err) {
		t.expired()
	}
	// The agent's own client would start a sign-in of its own, which the proxy throws away: the host signs in.
	res.Header.Del("WWW-Authenticate")
	return res, nil
}

// refused says whether a refresh was turned down for good, not just failed for now (an outage, a rate limit).
func refused(err error) bool {
	re, ok := errors.AsType[*oauth2.RetrieveError](err)
	if !ok {
		return false
	}
	switch re.ErrorCode {
	case "invalid_grant", "invalid_client", "unauthorized_client":
		return true
	}
	return re.Response != nil && (re.Response.StatusCode == http.StatusBadRequest || re.Response.StatusCode == http.StatusUnauthorized)
}

func (t signer) expired() {
	t.s.mu.Lock()
	defer t.s.mu.Unlock()
	if t.s.signIns[t.id] != nil {
		t.s.setSignIn(t.id, inabav1.McpSignIn_MCP_SIGN_IN_EXPIRED)
	}
}

// token is the server's access token, refreshed when it has run out or is stale, the one a call
// was just refused with. A refreshed token is kept.
func (s *service) token(ctx context.Context, id, stale string) (string, error) {
	// One refresh at a time, so a refresh token that changes on use is not spent twice.
	lock, _ := s.refreshing.LoadOrStore(id, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	s.mu.Lock()
	g := s.signIns[id]
	s.mu.Unlock()
	if g == nil || g.Token == nil {
		return "", errors.New("not signed in")
	}
	t := g.Token
	if stale != "" && t.AccessToken == stale {
		t = &oauth2.Token{RefreshToken: t.RefreshToken}
	}
	// shortcut: the refresh leaves out RFC 8707's resource, which x/oauth2 cannot add; servers seen so far do without it.
	fresh, err := g.Config.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, oauthClient), t).Token()
	if err != nil {
		return "", err
	}
	if fresh.AccessToken != g.Token.AccessToken {
		s.mu.Lock()
		if s.signIns[id] == g {
			s.keepSignIn(id, &signIn{Config: g.Config, Token: fresh})
			s.setSignIn(id, inabav1.McpSignIn_MCP_SIGN_IN_SIGNED_IN)
		}
		s.mu.Unlock()
	}
	return fresh.AccessToken, nil
}
