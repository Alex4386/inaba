package hostrun

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
)

// Credentials are what signing a host in leaves for running it.
type Credentials struct {
	Server       string `json:"server"`
	HostID       string `json:"hostId"`
	HostName     string `json:"hostName"`
	RefreshToken string `json:"refreshToken"`
}

// CredentialsPath sits beside the database, so each database has its own sign-in.
func CredentialsPath(dataPath string) string {
	return filepath.Join(filepath.Dir(dataPath), "credentials.json")
}

func LoadCredentials(dataPath string) (*Credentials, error) {
	b, err := os.ReadFile(CredentialsPath(dataPath))
	if err != nil {
		return nil, err
	}
	var c Credentials
	return &c, json.Unmarshal(b, &c)
}

func SaveCredentials(dataPath string, c *Credentials) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	path := CredentialsPath(dataPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Written whole and readable only by its owner: the refresh token is the host's key.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// HostService is the server's API for hosts signing in.
func HostService(server string) inabav1connect.HostServiceClient {
	return inabav1connect.NewHostServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, strings.TrimSuffix(server, "/"))))
}

// accessTokens trades the saved refresh token for access tokens, a new one shortly
// before the last expires.
type accessTokens struct {
	creds   *Credentials
	token   string
	expires time.Time
}

func (a *accessTokens) get(ctx context.Context) (string, error) {
	if a.token != "" && time.Until(a.expires) > 5*time.Minute {
		return a.token, nil
	}
	res, err := HostService(a.creds.Server).RefreshHostToken(ctx, &inabav1.RefreshHostTokenRequest{RefreshToken: a.creds.RefreshToken})
	if err != nil {
		return "", err
	}
	a.token, a.expires = res.AccessToken, res.ExpiresAt.AsTime()
	return a.token, nil
}
