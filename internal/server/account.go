package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"net/url"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/types/known/timestamppb"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rpc"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/store"
)

// signedIn is the caller's account, or an error saying to sign in.
func signedIn(ctx context.Context) (*principal, error) {
	p := currentUser(ctx)
	if p == nil || p.user == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, "sign in first")
	}
	return p, nil
}

// checkPassword is rules.CheckPassword, for every way a password is set.
func checkPassword(password string) error {
	if err := rules.CheckPassword(password); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	return nil
}

func (s *Server) ChangePassword(ctx context.Context, req *inabav1.ChangePasswordRequest) (*inabav1.ChangePasswordResponse, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	if p.user.PasswordHash == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "this account signs in through its identity provider, which keeps its password")
	}
	// A stolen session must not get to guess the password freely.
	if err := s.allowGuess(ctx, totpKey(p.user)); err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(p.user.PasswordHash), []byte(req.CurrentPassword)) != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, "the current password is wrong")
	}
	s.guessed(totpKey(p.user))
	if err := checkPassword(req.NewPassword); err != nil {
		return nil, err
	}
	keep := ""
	if p.token != nil {
		keep = p.token.ID
	}
	ended, err := s.store.ChangePassword(p.user.ID, req.NewPassword, keep, req.GetSignOutApps())
	if err != nil {
		return nil, internal("could not save the password", err)
	}
	s.endSignIns("", ended...)
	return &inabav1.ChangePasswordResponse{}, nil
}

// totpOn refuses setting two-step sign-in up again over itself: replacing the secret would
// skip the current code that turning it off asks for.
func totpOn() error {
	return connect.NewError(connect.CodeFailedPrecondition, "two-step sign-in is on; turn it off with a code first")
}

func (s *Server) BeginTotp(ctx context.Context, _ *inabav1.BeginTotpRequest) (*inabav1.BeginTotpResponse, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	if p.user.TOTPSecret != "" {
		return nil, totpOn()
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "inaba", AccountName: p.user.Name})
	if err != nil {
		return nil, internal("could not make a secret", err)
	}
	if _, err := s.store.UpdateUser(p.user.ID, map[string]any{"totp_pending": key.Secret()}); err != nil {
		return nil, internal("could not save the secret", err)
	}
	img, err := key.Image(240, 240)
	if err != nil {
		return nil, internal("could not draw the code", err)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, internal("could not draw the code", err)
	}
	return &inabav1.BeginTotpResponse{Secret: key.Secret(), Url: key.URL(), QrCode: "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())}, nil
}

func (s *Server) EnableTotp(ctx context.Context, req *inabav1.EnableTotpRequest) (*inabav1.User, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	if p.user.TOTPSecret != "" {
		return nil, totpOn()
	}
	if p.user.TOTPPending == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "start setting up two-step sign-in first")
	}
	if err := s.allowGuess(ctx, totpKey(p.user)); err != nil {
		return nil, err
	}
	if !s.checkTotp(p.user.ID, p.user.TOTPPending, req.Code) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "that code does not match; check the app's clock and try the next one")
	}
	s.guessed(totpKey(p.user))
	u, err := s.store.UpdateUser(p.user.ID, map[string]any{"totp_secret": p.user.TOTPPending, "totp_pending": ""})
	if err != nil {
		return nil, internal("could not save the change", err)
	}
	return userMessage(u), nil
}

func (s *Server) DisableTotp(ctx context.Context, req *inabav1.DisableTotpRequest) (*inabav1.User, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	if p.user.TOTPSecret == "" {
		return userMessage(p.user), nil
	}
	// Turning it off takes what turning it on did: a code from the app.
	if err := s.allowGuess(ctx, totpKey(p.user)); err != nil {
		return nil, err
	}
	if !s.checkTotp(p.user.ID, p.user.TOTPSecret, req.Code) {
		return nil, connect.NewError(connect.CodePermissionDenied, "that code does not match")
	}
	s.guessed(totpKey(p.user))
	u, err := s.store.UpdateUser(p.user.ID, map[string]any{"totp_secret": ""})
	if err != nil {
		return nil, internal("could not save the change", err)
	}
	return userMessage(u), nil
}

// signIns are the caller's sign-ins of the kinds that still work, oldest first.
func (s *Server) signIns(ctx context.Context, kinds ...string) (*principal, []store.Token, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, nil, err
	}
	var tokens []store.Token
	for _, kind := range kinds {
		of, err := s.store.Tokens(kind, p.user.ID)
		if err != nil {
			return nil, nil, internal("could not read the sign-ins", err)
		}
		tokens = append(tokens, of...)
	}
	slices.SortStableFunc(tokens, func(a, b store.Token) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return p, slices.DeleteFunc(tokens, func(t store.Token) bool { return t.ExpiresAt != nil && t.ExpiresAt.Before(time.Now()) }), nil
}

// usedAt is when a sign-in was last used, nil for never.
func usedAt(t *store.Token) *timestamppb.Timestamp {
	if t.LastUsedAt == nil {
		return nil
	}
	return timestamppb.New(*t.LastUsedAt)
}

// place is where ip is, in the caller's language, or that it is inside a network.
func (s *Server) place(ctx context.Context, ip string) (location string, local bool) {
	if ip == "" {
		return "", false
	}
	return s.locate(ip, languages(ctx))
}

func expiresAt(t *store.Token) *timestamppb.Timestamp {
	if t.ExpiresAt == nil {
		return nil
	}
	return timestamppb.New(*t.ExpiresAt)
}

func (s *Server) ListSessions(ctx context.Context, _ *inabav1.ListSessionsRequest) (*inabav1.ListSessionsResponse, error) {
	p, tokens, err := s.signIns(ctx, store.KindSession)
	if err != nil {
		return nil, err
	}
	res := &inabav1.ListSessionsResponse{}
	for i := range tokens {
		t := &tokens[i]
		d := describe(cmp.Or(t.Agent, t.Name))
		m := &inabav1.LoginSession{
			Id: t.ID, UserAgent: t.Name, CreatedAt: timestamppb.New(t.CreatedAt), ExpiresAt: expiresAt(t), Current: p.token != nil && p.token.ID == t.ID,
			LastUsedAt: usedAt(t), LastIp: t.LastIP, CreatedIp: t.CreatedIP, Device: d.name, Os: d.os, AppVersion: d.appVersion, Model: d.model,
		}
		m.Location, m.LocalNetwork = s.place(ctx, t.LastIP)
		res.Sessions = append(res.Sessions, m)
	}
	res.LocationCredit = s.geo.credit()
	return res, nil
}

func (s *Server) ListApps(ctx context.Context, _ *inabav1.ListAppsRequest) (*inabav1.ListAppsResponse, error) {
	// An MCP client's OAuth grant is listed as an app is, and revoked the same way.
	p, tokens, err := s.signIns(ctx, store.KindApp, store.KindMCPGrant)
	if err != nil {
		return nil, err
	}
	res := &inabav1.ListAppsResponse{}
	for i := range tokens {
		t := &tokens[i]
		d := describe(t.Agent)
		m := &inabav1.SignedInApp{
			Id: t.ID, Name: t.Name, CreatedAt: timestamppb.New(t.CreatedAt), ExpiresAt: expiresAt(t), Current: p.token != nil && p.token.ID == t.ID,
			LastUsedAt: usedAt(t), LastIp: t.LastIP, CreatedIp: t.CreatedIP, Device: d.name, Os: d.os, AppVersion: d.appVersion, Model: d.model,
		}
		if t.Kind == store.KindMCPGrant {
			m.Scopes, m.ClientName, m.RedirectHost = t.ScopeList(), t.Name, t.Note
		}
		m.Location, m.LocalNetwork = s.place(ctx, t.LastIP)
		res.Apps = append(res.Apps, m)
	}
	res.LocationCredit = s.geo.credit()
	return res, nil
}

func (s *Server) ListSignInAddresses(ctx context.Context, req *inabav1.ListSignInAddressesRequest) (*inabav1.ListSignInAddressesResponse, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	// Only a browser's or an app's sign-in of one's own (an MCP client's grant is one); anything else is not there.
	t, err := s.store.Token(req.Id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, internal("could not read the sign-in", err)
	}
	if t == nil || t.Owner != p.user.ID || !slices.Contains([]string{store.KindSession, store.KindApp, store.KindMCPGrant}, t.Kind) || (t.ExpiresAt != nil && t.ExpiresAt.Before(time.Now())) {
		return nil, connect.NewError(connect.CodeNotFound, "no sign-in "+req.Id)
	}
	ips, err := s.store.TokenIPs(t.ID)
	if err != nil {
		return nil, internal("could not read the sign-in's addresses", err)
	}
	res := &inabav1.ListSignInAddressesResponse{LocationCredit: s.geo.credit()}
	for _, ip := range ips {
		a := &inabav1.SignInAddress{Ip: ip.IP, FirstSeen: timestamppb.New(ip.FirstSeen), LastSeen: timestamppb.New(ip.LastSeen)}
		a.Location, a.LocalNetwork = s.place(ctx, ip.IP)
		res.Addresses = append(res.Addresses, a)
	}
	return res, nil
}

// revokeSignIn ends one of the caller's sign-ins of the kinds; another kind's is not found.
func (s *Server) revokeSignIn(ctx context.Context, id string, kinds ...string) error {
	p, tokens, err := s.signIns(ctx, kinds...)
	if err != nil {
		return err
	}
	for _, t := range tokens {
		if t.ID == id {
			return s.deleteToken(t.ID, p.user.ID)
		}
	}
	return connect.NewError(connect.CodeNotFound, "no sign-in "+id)
}

func (s *Server) RevokeSession(ctx context.Context, req *inabav1.RevokeSessionRequest) (*inabav1.RevokeSessionResponse, error) {
	return &inabav1.RevokeSessionResponse{}, s.revokeSignIn(ctx, req.Id, store.KindSession)
}

func (s *Server) RevokeApp(ctx context.Context, req *inabav1.RevokeAppRequest) (*inabav1.RevokeAppResponse, error) {
	return &inabav1.RevokeAppResponse{}, s.revokeSignIn(ctx, req.Id, store.KindApp, store.KindMCPGrant)
}

// Passkeys.

// ceremonyTTL is how long a passkey prompt may stay open between begin and finish.
const ceremonyTTL = 5 * time.Minute

// shortcut: open passkey prompts live in this process's memory; a restart between begin and finish asks again.
type ceremony struct {
	data    webauthn.SessionData
	userID  string // empty for signing in
	origin  string
	expires time.Time
}

// waUser is an account as the WebAuthn library sees it.
type waUser struct {
	u     *store.User
	creds []webauthn.Credential
}

func (w waUser) WebAuthnID() []byte                         { return []byte(w.u.ID) }
func (w waUser) WebAuthnName() string                       { return w.u.Name }
func (w waUser) WebAuthnDisplayName() string                { return displayName(w.u) }
func (w waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

func displayName(u *store.User) string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Name
}

func (s *Server) loadWAUser(u *store.User) (waUser, error) {
	keys, err := s.store.Passkeys(u.ID)
	if err != nil {
		return waUser{}, err
	}
	w := waUser{u: u}
	for _, k := range keys {
		var c webauthn.Credential
		if json.Unmarshal(k.Credential, &c) == nil {
			w.creds = append(w.creds, c)
		}
	}
	return w, nil
}

// relyingParty is WebAuthn set up for where the request came from: the public URL
// when the server has one, otherwise the page's own origin.
func (s *Server) relyingParty(ctx context.Context) (*webauthn.WebAuthn, string, error) {
	origin := strings.TrimSuffix(s.cfg.PublicURL, "/")
	if origin == "" {
		if info, ok := connect.CallInfoForServerContext(ctx); ok {
			origin = info.RequestHeader().Get("Origin")
		}
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return nil, "", connect.NewError(connect.CodeFailedPrecondition, "passkeys need a browser page, which says where it is")
	}
	wa, err := webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: "inaba", RPOrigins: []string{origin}})
	if err != nil {
		return nil, "", internal("could not set up passkeys", err)
	}
	return wa, origin, nil
}

// maxCeremonies bounds the prompts callers without an account can make the server hold.
const maxCeremonies = 1000

func (s *Server) keepCeremony(c *ceremony) (string, error) {
	id := store.RandomPassword() + store.RandomPassword()
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ceremonies == nil {
		s.ceremonies = map[string]*ceremony{}
	}
	for k, v := range s.ceremonies {
		if now.After(v.expires) {
			delete(s.ceremonies, k)
		}
	}
	if len(s.ceremonies) >= maxCeremonies {
		return "", connect.NewError(connect.CodeResourceExhausted, "too many passkey prompts are open; try again in a few minutes")
	}
	c.expires = now.Add(ceremonyTTL)
	s.ceremonies[id] = c
	return id, nil
}

// takeCeremony returns an open prompt once; a second finish finds none.
func (s *Server) takeCeremony(id, origin string) (*ceremony, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.ceremonies[id]
	delete(s.ceremonies, id)
	if c == nil || time.Now().After(c.expires) || c.origin != origin {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "that passkey prompt expired; try again")
	}
	return c, nil
}

func passkeyMessage(k *store.Passkey) *inabav1.Passkey {
	m := &inabav1.Passkey{Id: k.ID, Name: k.Name, CreatedAt: timestamppb.New(k.CreatedAt)}
	if k.LastUsedAt != nil {
		m.LastUsedAt = timestamppb.New(*k.LastUsedAt)
	}
	return m
}

func (s *Server) ListPasskeys(ctx context.Context, _ *inabav1.ListPasskeysRequest) (*inabav1.ListPasskeysResponse, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := s.store.Passkeys(p.user.ID)
	if err != nil {
		return nil, internal("could not read the passkeys", err)
	}
	res := &inabav1.ListPasskeysResponse{}
	for i := range keys {
		res.Passkeys = append(res.Passkeys, passkeyMessage(&keys[i]))
	}
	return res, nil
}

func (s *Server) BeginPasskeyRegistration(ctx context.Context, _ *inabav1.BeginPasskeyRequest) (*inabav1.BeginPasskeyResponse, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	wa, origin, err := s.relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	user, err := s.loadWAUser(p.user)
	if err != nil {
		return nil, internal("could not read the passkeys", err)
	}
	// A discoverable key, so it can sign in with no name typed; none the account already has.
	var exclude []protocol.CredentialDescriptor
	for _, c := range user.creds {
		exclude = append(exclude, c.Descriptor())
	}
	options, data, err := wa.BeginRegistration(user, webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired), webauthn.WithExclusions(exclude))
	if err != nil {
		return nil, internal("could not start the passkey", err)
	}
	b, err := json.Marshal(options.Response)
	if err != nil {
		return nil, internal("could not start the passkey", err)
	}
	id, err := s.keepCeremony(&ceremony{data: *data, userID: p.user.ID, origin: origin})
	if err != nil {
		return nil, err
	}
	return &inabav1.BeginPasskeyResponse{CeremonyId: id, OptionsJson: string(b)}, nil
}

func (s *Server) FinishPasskeyRegistration(ctx context.Context, req *inabav1.FinishPasskeyRegistrationRequest) (*inabav1.Passkey, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	wa, origin, err := s.relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.takeCeremony(req.CeremonyId, origin)
	if err != nil {
		return nil, err
	}
	if c.userID != p.user.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "that passkey prompt was someone else's")
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(strings.NewReader(req.CredentialJson))
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the browser's answer could not be read: "+err.Error())
	}
	user, err := s.loadWAUser(p.user)
	if err != nil {
		return nil, internal("could not read the passkeys", err)
	}
	cred, err := wa.CreateCredential(user, c.data, parsed)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the passkey did not check out: "+err.Error())
	}
	raw, _ := json.Marshal(cred)
	name := strings.TrimSpace(req.Name)
	if name == "" || rpc.LongName(name) {
		name = "Passkey"
	}
	k := &store.Passkey{ID: base64.RawURLEncoding.EncodeToString(cred.ID), UserID: p.user.ID, Name: name, Credential: raw}
	if err := s.store.SavePasskey(k); err != nil {
		return nil, internal("could not save the passkey", err)
	}
	return passkeyMessage(k), nil
}

func (s *Server) DeletePasskey(ctx context.Context, req *inabav1.DeletePasskeyRequest) (*inabav1.DeletePasskeyResponse, error) {
	p, err := signedIn(ctx)
	if err != nil {
		return nil, err
	}
	err = s.store.DeletePasskey(p.user.ID, req.Id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, "no passkey "+req.Id)
	}
	if err != nil {
		return nil, internal("could not remove the passkey", err)
	}
	return &inabav1.DeletePasskeyResponse{}, nil
}

func (s *Server) BeginPasskeyLogin(ctx context.Context, _ *inabav1.BeginPasskeyRequest) (*inabav1.BeginPasskeyResponse, error) {
	// Anyone may open a prompt, so each client's share of the open ones is paced.
	if err := s.allowClient(ctx); err != nil {
		return nil, err
	}
	wa, origin, err := s.relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	options, data, err := wa.BeginDiscoverableLogin()
	if err != nil {
		return nil, internal("could not start signing in", err)
	}
	b, err := json.Marshal(options.Response)
	if err != nil {
		return nil, internal("could not start signing in", err)
	}
	id, err := s.keepCeremony(&ceremony{data: *data, origin: origin})
	if err != nil {
		return nil, err
	}
	return &inabav1.BeginPasskeyResponse{CeremonyId: id, OptionsJson: string(b)}, nil
}

func (s *Server) FinishPasskeyLogin(ctx context.Context, req *inabav1.FinishPasskeyLoginRequest) (*inabav1.User, error) {
	wa, origin, err := s.relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.takeCeremony(req.CeremonyId, origin)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(strings.NewReader(req.CredentialJson))
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the browser's answer could not be read: "+err.Error())
	}
	refused := connect.NewError(connect.CodeUnauthenticated, "that passkey does not sign in to any account here")
	found, cred, err := wa.ValidatePasskeyLogin(func(_, userHandle []byte) (webauthn.User, error) {
		u, err := s.store.User(string(userHandle))
		if err != nil {
			return nil, err
		}
		return s.loadWAUser(u)
	}, c.data, parsed)
	if err != nil {
		return nil, refused
	}
	u := found.(waUser).u
	// The sign counter moves with each use; keeping it lets a cloned key be noticed.
	if k, err := s.store.Passkey(base64.RawURLEncoding.EncodeToString(cred.ID)); err == nil && k.UserID == u.ID {
		k.Credential, _ = json.Marshal(cred)
		now := time.Now()
		k.LastUsedAt = &now
		_ = s.store.SavePasskey(k)
	}
	return s.signIn(ctx, u)
}

// signIn starts a browser session for the account and answers with it.
func (s *Server) signIn(ctx context.Context, u *store.User) (*inabav1.User, error) {
	agent := ""
	if info, ok := connect.CallInfoForServerContext(ctx); ok {
		agent = info.RequestHeader().Get("User-Agent")
	}
	cookie, err := s.startSession(ctx, u, agent)
	if err != nil {
		return nil, internal("could not save the session", err)
	}
	if info, ok := connect.CallInfoForServerContext(ctx); ok {
		info.ResponseHeader().Add("Set-Cookie", cookie.String())
	}
	return userMessage(u), nil
}

// totpKey is the budget a signed-in account's own password and TOTP changes draw on. It is keyed by the
// account's id, not its name: names are not unique (an OIDC account takes whatever name the
// IdP gives), so a success here must never reset the budget a password sign-in to another
// account of the same name uses.
func totpKey(u *store.User) string { return "id:" + u.ID }

// checkTotp reports whether code is one of secret's codes for now and newer than any the user
// was let in with before, so a code seen over a shoulder or in a log is spent once used. The one
// check behind signing in and turning two-step sign-in on and off.
func (s *Server) checkTotp(userID, secret, code string) bool {
	code = strings.TrimSpace(code)
	now := time.Now()
	// totp.Validate's own window, one step either side, tried a step at a time to learn which matched.
	for d := -1; d <= 1; d++ {
		at := now.Add(time.Duration(d) * totpPeriod * time.Second)
		if ok, _ := totp.ValidateCustom(code, secret, at, totp.ValidateOpts{Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}); !ok {
			continue
		}
		step := at.Unix() / totpPeriod
		s.mu.Lock()
		defer s.mu.Unlock()
		if step <= s.totpSteps[userID] {
			return false
		}
		if s.totpSteps == nil {
			s.totpSteps = map[string]int64{}
		}
		s.totpSteps[userID] = step
		return true
	}
	return false
}

// totpPeriod is the seconds each code lasts, as authenticator apps and totp.Generate make them.
const totpPeriod = 30
