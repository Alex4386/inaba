package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/url"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/store"
)

// An app's sign-in, as RFC 8252 has a native app sign in: the app opens the web UI at
// /ui/?app=CHALLENGE in the system's browser, the person signs in there any way the server offers
// (password, passkey, single sign-on), CreateAppCode sends the browser back to the app with a code,
// and the code with the verifier behind CHALLENGE makes it the app's token (store.KindApp). One that catches the code
// on its way to the app has no verifier, so it gets nothing.

// appCallback is where an app's sign-in ends: fixed, so a challenge cannot send a code anywhere else.
const appCallback = "me.alex4386.inaba://auth-callback"

// appCodeTTL is how long a code waits for its app.
const appCodeTTL = 2 * time.Minute

type appCode struct {
	user      string
	challenge string
	expires   time.Time
}

// validChallenge is a base64url SHA-256, as PKCE's S256 sends it.
func validChallenge(c string) bool {
	b, err := base64.RawURLEncoding.DecodeString(c)
	return err == nil && len(b) == sha256.Size
}

// newAppCode keeps a code for the user's app, for appCodeTTL.
func (s *Server) newAppCode(user, challenge string) (string, error) {
	code := store.RandomPassword() + store.RandomPassword()
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.appCodes == nil {
		s.appCodes = map[string]*appCode{}
	}
	for k, c := range s.appCodes {
		if now.After(c.expires) {
			delete(s.appCodes, k)
		}
	}
	s.appCodes[code] = &appCode{user: user, challenge: challenge, expires: now.Add(appCodeTTL)}
	return code, nil
}

func (s *Server) CreateAppCode(ctx context.Context, req *inabav1.CreateAppCodeRequest) (*inabav1.CreateAppCodeResponse, error) {
	if !validChallenge(req.Challenge) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "challenge must be a base64url SHA-256")
	}
	code, err := s.newAppCode(currentUser(ctx).user.ID, req.Challenge)
	if err != nil {
		return nil, internal("could not keep the code", err)
	}
	return &inabav1.CreateAppCodeResponse{CallbackUrl: appCallback + "?code=" + url.QueryEscape(code)}, nil
}

func (s *Server) ExchangeAppCode(ctx context.Context, req *inabav1.ExchangeAppCodeRequest) (*inabav1.CreateTokenResponse, error) {
	s.mu.Lock()
	c := s.appCodes[req.Code]
	// Good once, right or wrong: a wrong verifier does not get to try again.
	delete(s.appCodes, req.Code)
	s.mu.Unlock()
	sum := sha256.Sum256([]byte(req.Verifier))
	if c == nil || time.Now().After(c.expires) ||
		subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(c.challenge)) != 1 {
		return nil, connect.NewError(connect.CodePermissionDenied, "this sign-in expired or is not this app's; sign in again")
	}
	name := req.Name
	if name == "" || len(name) > 100 {
		name = "app"
	}
	// As long as a web sign-in lasts: the person signs in again after it, as in the browser.
	t, secret, err := s.store.NewSignIn(store.KindApp, c.user, name, callerAddress(ctx), callerAgent(ctx), sessionTTL)
	if err != nil {
		return nil, internal("could not save the token", err)
	}
	return &inabav1.CreateTokenResponse{Token: tokenMessage(t), Secret: secret}, nil
}
