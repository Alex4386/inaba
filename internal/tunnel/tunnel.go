// Package tunnel carries HTTP from inaba-server to a host over a connection the host
// opened, so hosts need no reachable address. It is yamux streams over one WebSocket:
// the server opens a stream per HTTP connection and the host serves HTTP on them.
package tunnel

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
)

const Path = "/tunnel"

// PlatformHeader tells the server what the host runs on, as GOOS/GOARCH, so the web
// UI can tell machines apart.
const PlatformHeader = "X-Inaba-Platform"

// ErrInUse is the server's refusal of a host that is connected already, from another machine
// signed in as the same host.
var ErrInUse = errors.New("this host is already connected from another machine: stop inaba there, or sign this machine in as a host of its own")

// ErrUnauthorized is the server's refusal of the host's token: expired, or the host was
// removed or its sign-in revoked.
var ErrUnauthorized = errors.New("the server does not take this host's token")

// Dial connects a host to the server. Serve HTTP on the returned listener.
func Dial(ctx context.Context, serverURL, token string) (net.Listener, error) {
	url := "ws" + strings.TrimPrefix(strings.TrimSuffix(serverURL, "/"), "http") + Path
	c, res, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + token}, PlatformHeader: {runtime.GOOS + "/" + runtime.GOARCH}},
	})
	if res != nil && res.StatusCode == http.StatusConflict {
		return nil, ErrInUse
	}
	if res != nil && res.StatusCode == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	return yamux.Server(netConn(c), config())
}

// Accept upgrades a host's request. Open streams on the returned session to reach it.
// The caller's handler must not return while the session is in use.
func Accept(w http.ResponseWriter, r *http.Request) (*yamux.Session, error) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil, err
	}
	return yamux.Client(netConn(c), config())
}

func config() *yamux.Config {
	c := yamux.DefaultConfig()
	// Both binaries log connects and disconnects themselves.
	c.LogOutput = io.Discard
	return c
}

func netConn(c *websocket.Conn) net.Conn {
	// yamux frames its own messages; the default 32 KiB cap would cut large responses.
	c.SetReadLimit(-1)
	return websocket.NetConn(context.Background(), c, websocket.MessageBinary)
}
