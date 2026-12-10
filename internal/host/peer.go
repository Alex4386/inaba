package host

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pion/webrtc/v4"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/datachan"
	"github.com/Alex4386/inaba/internal/rpc"
)

// The data channel limits, as datachan keeps them for both ends.
const (
	maxChannelMessage  = datachan.MaxMessage
	maxChannelBuffered = datachan.MaxBuffered
)

// channelConn is a data channel as a byte stream.
type channelConn = datachan.Conn

var newChannelConn = datachan.NewConn

// peers answers WebRTC offers. A browser opens one data channel per API call and
// speaks plain HTTP on it, so a direct connection serves the very same handler the
// relay does.
type peers struct {
	inabav1connect.UnimplementedPeerServiceHandler
	handler http.Handler
	api     *webrtc.API
	// open are the connections, with the sign-in each was made for, so one that ends ends them.
	mu   sync.Mutex
	open map[*openPeer]struct{}
}

type openPeer struct {
	user, token string
	close       func()
	// expiry closes it as its sign-in runs out; under peers.mu.
	expiry *time.Timer
}

// end closes the connections of user's (all of them, when user is set) and of the tokens named.
func (p *peers) end(user string, tokens []string) {
	var ending []*openPeer
	p.mu.Lock()
	for o := range p.open {
		if (user != "" && o.user == user) || (o.token != "" && slices.Contains(tokens, o.token)) {
			ending = append(ending, o)
		}
	}
	p.mu.Unlock()
	// Closed outside the lock: closing unregisters.
	for _, o := range ending {
		o.close()
	}
}

func newPeers(handler http.Handler) *peers {
	var se webrtc.SettingEngine
	se.DetachDataChannels()
	return &peers{handler: handler, api: webrtc.NewAPI(webrtc.WithSettingEngine(se))}
}

func (p *peers) Connect(ctx context.Context, req *inabav1.ConnectRequest) (*inabav1.ConnectResponse, error) {
	var cfg webrtc.Configuration
	for _, u := range req.IceUrls {
		// STUN only: a TURN relay would carry traffic the server relay already can.
		if !strings.HasPrefix(u, "stun:") && !strings.HasPrefix(u, "stuns:") {
			return nil, connect.NewError(connect.CodeInvalidArgument, "only stun: URLs are accepted")
		}
		cfg.ICEServers = append(cfg.ICEServers, webrtc.ICEServer{URLs: []string{u}})
	}
	pc, err := p.api.NewPeerConnection(cfg)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "could not create the connection").WithCause(err)
	}
	// The offer came through the server, which vouched for the caller and their permissions.
	// Requests on this connection skip the server, so they are held to the same ones.
	// shortcut: a permission change reaches a direct connection only when it reconnects.
	var permissions, user, token, expires string
	if info, ok := connect.CallInfoForServerContext(ctx); ok {
		permissions = info.RequestHeader().Get(rpc.PermissionsHeader)
		user = info.RequestHeader().Get(rpc.UserHeader)
		token, expires = info.RequestHeader().Get(rpc.TokenHeader), info.RequestHeader().Get(rpc.TokenExpiresHeader)
	}
	conns := newChanListener()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The alert stream is inaba-server's own line to the host, refused to browsers here as on the relay.
		if strings.Contains(r.URL.Path, inabav1connect.AlertServiceName) {
			http.NotFound(w, r)
			return
		}
		r.Header.Set(rpc.PermissionsHeader, permissions)
		r.Header.Set(rpc.UserHeader, user)
		// Only inaba-server says a message comes from another thread's agent, and not over a direct connection.
		r.Header.Del(rpc.AgentFromHeader)
		// So a connection opened over this one ends with the same sign-in.
		r.Header.Set(rpc.TokenHeader, token)
		r.Header.Set(rpc.TokenExpiresHeader, expires)
		p.handler.ServeHTTP(w, r)
	})}
	go server.Serve(conns)
	o := &openPeer{user: user, token: token}
	closeAll := func() {
		p.mu.Lock()
		delete(p.open, o)
		if o.expiry != nil {
			o.expiry.Stop()
		}
		p.mu.Unlock()
		_ = pc.Close()
		_ = server.Close()
	}
	o.close = closeAll
	p.mu.Lock()
	if p.open == nil {
		p.open = map[*openPeer]struct{}{}
	}
	p.open[o] = struct{}{}
	// It ends as its sign-in runs out, as the server's calls do. One the person went on using has
	// slid on by then; the browser connects again, with the new expiry.
	if at, err := time.Parse(time.RFC3339, expires); err == nil {
		o.expiry = time.AfterFunc(time.Until(at), closeAll)
	}
	p.mu.Unlock()
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateFailed || s == webrtc.PeerConnectionStateClosed {
			// Not in the callback: a Close here would wait for the callback, as one ending it
			// from outside (an ended sign-in) is waiting in its own Close.
			go closeAll()
		}
	})
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnOpen(func() {
			raw, err := dc.DetachWithDeadline()
			if err != nil {
				return
			}
			if dc.Label() == socketLabel {
				go bridgeSocket(raw, conns.conns)
				return
			}
			select {
			case conns.conns <- newChannelConn(raw):
			default:
				raw.Close()
			}
		})
	})

	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: req.OfferSdp}); err != nil {
		closeAll()
		return nil, connect.NewError(connect.CodeInvalidArgument, "the offer is not valid SDP")
	}
	answer, err := pc.CreateAnswer(nil)
	if err == nil {
		gathered := webrtc.GatheringCompletePromise(pc)
		if err = pc.SetLocalDescription(answer); err == nil {
			select {
			case <-gathered:
			case <-ctx.Done():
				err = ctx.Err()
			}
		}
	}
	if err != nil {
		closeAll()
		return nil, connect.NewError(connect.CodeInternal, "could not answer the offer").WithCause(err)
	}
	// An offer nobody follows up on must not hold a connection open forever.
	time.AfterFunc(30*time.Second, func() {
		if pc.ConnectionState() != webrtc.PeerConnectionStateConnected {
			closeAll()
		}
	})
	return &inabav1.ConnectResponse{AnswerSdp: pc.LocalDescription().SDP}, nil
}

// chanListener hands data channels to an http.Server as connections. Closing it lets the
// server's Serve return, which the server's Close waits for.
type chanListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newChanListener() *chanListener {
	return &chanListener{conns: make(chan net.Conn, 16), done: make(chan struct{})}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *chanListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}
func (l *chanListener) Addr() net.Addr { return datachan.Addr{} }
