package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Alex4386/inaba/internal/testdir"
)

func TestOAuthClientsAndGrants(t *testing.T) {
	s, err := Open(filepath.Join(testdir.New(t), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	public, secret, err := s.AddOAuthClient("Claude", []string{"http://127.0.0.1/cb"}, "none", "1.2.3.4")
	if err != nil || secret != "" || public.SecretHash != nil {
		t.Fatalf("a public client: %v %q %v", public, secret, err)
	}
	private, secret, _ := s.AddOAuthClient("GPT", []string{"https://a.example/cb"}, "client_secret_basic", "")
	if got, _ := s.OAuthClient(private.ID); !got.CheckClientSecret(secret) || got.CheckClientSecret("x") || got.RedirectURIs[0] != "https://a.example/cb" {
		t.Fatalf("a confidential client: %v", got)
	}
	grant, refresh, access, err := s.NewMCPGrant("ann", public, []string{"threads.read"}, "", "1.2.3.4", "ua", time.Hour, time.Minute)
	if err != nil || grant.Kind != KindMCPGrant || grant.ClientID != public.ID {
		t.Fatal(grant, err)
	}
	if a, _ := s.LookupToken(access); a.Kind != KindMCPAccess || a.GrantID != grant.ID || a.Scopes != "threads.read" {
		t.Fatalf("access: %v", a)
	}
	// Another client's refresh token is not this one's.
	if _, _, _, _, err := s.RefreshMCPGrant(refresh, private.ID, time.Hour, time.Minute, time.Second); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another client refreshed: %v", err)
	}

	// Clients no one granted anything go after a while; one with a grant stays.
	if err := s.DeleteIdleOAuthClients(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OAuthClient(private.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("an idle client was kept")
	}
	if _, err := s.OAuthClient(public.ID); err != nil {
		t.Fatal("a client with a grant went")
	}

	// A refresh ends the access token before it, so a client refreshing in a loop holds only one.
	_, _, next, ended, err := s.RefreshMCPGrant(refresh, public.ID, time.Hour, time.Minute, time.Second)
	if err != nil || len(ended) != 1 {
		t.Fatalf("refresh: %v %v", ended, err)
	}
	if _, err := s.LookupToken(access); !errors.Is(err, ErrNotFound) {
		t.Fatal("an access token outlived a refresh")
	}
	access = next

	// An empty id is no token, not every token with no grant.
	if _, err := s.DeleteToken("", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an empty id: %v", err)
	}
	if _, err := s.LookupToken(access); err != nil {
		t.Fatal("an empty id revoked a token")
	}

	// Revoking the grant takes its access tokens.
	ended, err = s.DeleteToken(grant.ID, "ann")
	if err != nil || len(ended) != 2 {
		t.Fatalf("revoke: %v %v", ended, err)
	}
	if _, err := s.LookupToken(access); !errors.Is(err, ErrNotFound) {
		t.Fatal("an access token outlived its grant")
	}
}
