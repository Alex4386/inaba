package store

import (
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ErrReused is a refresh token presented again after it was replaced: someone else may hold a copy,
// and the grant is revoked.
var ErrReused = errors.New("a replaced refresh token was used")

// OAuthClient is an MCP client that registered itself (RFC 7591), to ask people for grants.
type OAuthClient struct {
	ID string `gorm:"primaryKey"`
	// Name is what the client calls itself, cleaned of control characters; its own claim.
	Name         string
	RedirectURIs []string `gorm:"column:redirect_uris;serializer:json"`
	// AuthMethod is how it signs in at the token endpoint: none (a public client, PKCE alone),
	// client_secret_post or client_secret_basic, with SecretHash.
	AuthMethod string
	SecretHash *string
	CreatedAt  time.Time
	CreatedIP  string
	LastUsedAt *time.Time
}

func (OAuthClient) TableName() string { return "oauth_clients" }

// AddOAuthClient registers a client; for one that is not public it answers its secret, which is not kept.
func (s *Store) AddOAuthClient(name string, redirects []string, method, ip string) (*OAuthClient, string, error) {
	c := &OAuthClient{ID: newID() + newID(), Name: name, RedirectURIs: redirects, AuthMethod: method, CreatedIP: ip}
	var secret string
	if method != "none" {
		secret = newSecret("client")
		hash := hashSecret(secret)
		c.SecretHash = &hash
	}
	return c, secret, s.db.Create(c).Error
}

func (s *Store) OAuthClient(id string) (*OAuthClient, error) {
	return first[OAuthClient](s.db.Where("id = ?", id))
}

// CheckClientSecret reports whether secret is the client's.
func (c *OAuthClient) CheckClientSecret(secret string) bool {
	return c.SecretHash != nil && secret != "" && subtle.ConstantTimeCompare([]byte(hashSecret(secret)), []byte(*c.SecretHash)) == 1
}

// DeleteIdleOAuthClients removes the clients registered before a time that no one gave a grant to.
func (s *Store) DeleteIdleOAuthClients(before time.Time) error {
	granted := s.db.Model(&Token{}).Select("client_id").Where("kind = ?", KindMCPGrant)
	return s.db.Where("created_at < ? AND id NOT IN (?)", before, granted).Delete(&OAuthClient{}).Error
}

// NewMCPGrant stores a person's grant to a client, for ttl from its last refresh, with an access token
// for accessTTL; note is what the grant's list shows of where the client sends the browser back.
func (s *Store) NewMCPGrant(owner string, client *OAuthClient, scopes []string, note, ip, agent string, ttl, accessTTL time.Duration) (grant *Token, refresh, access string, err error) {
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if grant, refresh, err = newToken(tx, KindMCPGrant, owner, client.Name, ip, agent, ttl); err != nil {
			return err
		}
		grant.Scopes, grant.ClientID, grant.Note = strings.Join(scopes, ","), client.ID, note
		if err := tx.Model(grant).Updates(map[string]any{"scopes": grant.Scopes, "client_id": client.ID, "note": note}).Error; err != nil {
			return err
		}
		if ip != "" {
			if err := tx.Create(&TokenIP{TokenID: grant.ID, IP: ip, FirstSeen: grant.CreatedAt, LastSeen: grant.CreatedAt}).Error; err != nil {
				return err
			}
		}
		access, err = newAccess(tx, grant, accessTTL)
		return err
	})
	return grant, refresh, access, err
}

// newAccess makes a grant an access token, with its scopes.
func newAccess(tx *gorm.DB, grant *Token, ttl time.Duration) (string, error) {
	t, secret, err := newToken(tx, KindMCPAccess, grant.Owner, grant.Name, "", "", ttl)
	if err != nil {
		return "", err
	}
	return secret, tx.Model(t).Updates(map[string]any{"scopes": grant.Scopes, "client_id": grant.ClientID, "grant_id": grant.ID}).Error
}

// RefreshMCPGrant trades a client's refresh token for a new one and a new access token, sliding the
// grant on by ttl. A refresh token replaced within grace (a client refreshing twice at once) is
// ErrNotFound and leaves the grant be; one replaced before that is ErrReused, and the grant goes,
// with ended its ids and its access tokens', for what has to end with them. A refresh that works
// ends the grant's earlier access tokens, answered in ended.
func (s *Store) RefreshMCPGrant(refresh, clientID string, ttl, accessTTL, grace time.Duration) (grant *Token, next, access string, ended []string, err error) {
	if refresh == "" {
		return nil, "", "", nil, ErrNotFound
	}
	hash, now, reused := hashSecret(refresh), time.Now(), false
	err = s.db.Transaction(func(tx *gorm.DB) error {
		grant, err = first[Token](tx.Where("hash = ? AND kind = ? AND client_id = ? AND expires_at > ?", hash, KindMCPGrant, clientID, now))
		if errors.Is(err, ErrNotFound) {
			old, err := first[Token](tx.Where("prev_hash = ? AND kind = ? AND client_id = ?", hash, KindMCPGrant, clientID))
			if err != nil {
				return err
			}
			// LastUsedAt is when it was last refreshed, which alone writes it.
			if old.LastUsedAt != nil && now.Sub(*old.LastUsedAt) < grace {
				return ErrNotFound
			}
			reused = true
			ended, err = deleteTokens(tx, "id = ? OR grant_id = ?", old.ID, old.ID)
			return err
		}
		if err != nil {
			return err
		}
		next = newSecret(KindMCPGrant)
		expires := now.Add(ttl)
		if err := tx.Model(grant).Updates(map[string]any{"hash": hashSecret(next), "prev_hash": hash, "expires_at": expires, "last_used_at": now}).Error; err != nil {
			return err
		}
		grant.ExpiresAt, grant.LastUsedAt = &expires, &now
		// The earlier access tokens end, so refreshing in a loop keeps one live, not one per refresh.
		if ended, err = deleteTokens(tx, "grant_id = ? AND kind = ?", grant.ID, KindMCPAccess); err != nil {
			return err
		}
		access, err = newAccess(tx, grant, accessTTL)
		return err
	})
	if err == nil && reused {
		return nil, "", "", ended, ErrReused
	}
	if err != nil {
		return nil, "", "", nil, err
	}
	return grant, next, access, ended, nil
}
