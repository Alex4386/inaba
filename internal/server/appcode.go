package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"time"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/store"
)

// An app's single sign-on, as RFC 8252 has a native app sign in: the app sends its browser to
// /auth/oidc/login?app=CHALLENGE, the callback hands it a code instead of a session, and the code
// with the verifier behind CHALLENGE makes it an API token. One that catches the code on its way
// to the app has no verifier, so it gets nothing.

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

func (s *Server) ExchangeAppCode(_ context.Context, req *inabav1.ExchangeAppCodeRequest) (*inabav1.CreateTokenResponse, error) {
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
	// As long as a web sign-in through the same provider lasts: single sign-on is asked again after it.
	t, secret, err := s.store.NewToken(store.KindAPI, c.user, name, sessionTTL)
	if err != nil {
		return nil, internal("could not save the token", err)
	}
	return &inabav1.CreateTokenResponse{Token: tokenMessage(t), Secret: secret}, nil
}
