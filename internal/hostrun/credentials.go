package hostrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// BeginLogin starts signing a host called name in at server, and answers with the
// page to open beside the start: the CLI and the app both show the same link.
func BeginLogin(ctx context.Context, server, name string) (*inabav1.StartHostLoginResponse, string, error) {
	start, err := HostService(server).StartHostLogin(ctx, &inabav1.StartHostLoginRequest{Name: name})
	if err != nil {
		return nil, "", fmt.Errorf("starting the sign-in at %s: %w", server, err)
	}
	// Without a public URL configured, the server names the page by its path alone.
	link := start.VerificationUriComplete
	if base, err := url.Parse(server); err == nil {
		if ref, err := url.Parse(link); err == nil {
			link = base.ResolveReference(ref).String()
		}
	}
	return start, link, nil
}

// ErrSlowDown is PollLogin asked too soon: still pending, and the next ask should wait longer.
var ErrSlowDown = errors.New("the sign-in was polled too soon")

// PollLogin asks once whether the sign-in begun at server with deviceCode was approved,
// and saves an approved one beside dataPath. A Pending answer is still waiting.
func PollLogin(ctx context.Context, server, deviceCode, dataPath string) (*inabav1.PollHostLoginResponse, error) {
	res, err := HostService(server).PollHostLogin(ctx, &inabav1.PollHostLoginRequest{DeviceCode: deviceCode})
	if connect.CodeOf(err) == connect.CodeResourceExhausted {
		return nil, ErrSlowDown
	}
	if err != nil || res.Pending {
		return res, err
	}
	c := &Credentials{Server: server, HostID: res.Host.Id, HostName: res.Host.Name, RefreshToken: res.RefreshToken}
	if err := SaveCredentials(dataPath, c); err != nil {
		return nil, fmt.Errorf("saving the sign-in: %w", err)
	}
	return res, nil
}

// accessTokens trades the saved refresh token for access tokens, a new one shortly
// before the last expires.
type accessTokens struct {
	// mu keeps the link and the host's own calls to the server (asHost) from buying two at once.
	mu      sync.Mutex
	creds   *Credentials
	token   string
	expires time.Time
}

func (a *accessTokens) get(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && time.Until(a.expires) > 5*time.Minute {
		return a.token, nil
	}
	res, err := HostService(a.creds.Server).RefreshHostToken(ctx, &inabav1.RefreshHostTokenRequest{RefreshToken: a.creds.RefreshToken})
	if connect.CodeOf(err) == connect.CodeUnauthenticated {
		return "", ErrSignedOut
	}
	if err != nil {
		return "", err
	}
	a.token, a.expires = res.AccessToken, res.ExpiresAt.AsTime()
	return a.token, nil
}

// forget drops the access token the server refused, so the next get buys another.
func (a *accessTokens) forget() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.token = ""
	return true
}

// staticToken is a host secret given as it is, which nothing can renew.
type staticToken string

func (t staticToken) get(context.Context) (string, error) { return string(t), nil }
func (staticToken) forget() bool                          { return false }

// asHost sends a request to the server with the host's own token, for the calls a host makes there itself.
type asHost struct{ tokens tokenSource }

func (a asHost) RoundTrip(r *http.Request) (*http.Response, error) {
	token, err := a.tokens.get(r.Context())
	if err != nil {
		return nil, err
	}
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+token)
	return http.DefaultTransport.RoundTrip(r)
}

// tokenSource is what a host connects with: a static token, or access tokens bought with its sign-in.
type tokenSource interface {
	get(context.Context) (string, error)
	// forget drops a token the server refused, answering whether another can be had.
	forget() bool
}
