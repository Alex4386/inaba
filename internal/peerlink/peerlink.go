// Package peerlink is how Inaba Yoke reaches hosts, as the web UI's HostLink does (web/src/api.ts): a
// proxy on the loopback address that the app sends every call to a host to. It carries a call over a
// direct WebRTC connection to the host when one is up, and through the server's relay otherwise, so the
// app's own calls never change. A host's link is made from the first call that signs in to it, and
// made again a while after it drops.
package peerlink

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/pion/webrtc/v4"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/datachan"
)

// How long a dropped or failed link waits before the next try, as the web UI's.
const retry = 30 * time.Second

// How long a request waits for its data channel to open before it goes through the relay instead.
const openTimeout = 3 * time.Second

// Proxy is one server's: its relay, and a link per host.
type Proxy struct {
	server *url.URL
	relay  *httputil.ReverseProxy
	api    *webrtc.API
	calls  *http.Client

	mu    sync.Mutex
	ln    net.Listener
	links map[string]*link
	ice   []string
	// The listener stopped serving, as iOS does to an app's sockets while it is suspended.
	dead bool
}

// Start serves a proxy for server, the address the web UI opens at, on a loopback port of its own.
func Start(server string) (*Proxy, error) { return StartWithRoots(server, nil) }

// StartWithRoots is Start trusting roots for the server's certificate in place of the system's: those the device
// trusts, which Go cannot read itself where the system keeps them from apps (Android's own and the person's, and
// those the app brings). nil is the system's.
func StartWithRoots(server string, roots *x509.CertPool) (*Proxy, error) {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("not an http(s) server address")
	}
	var se webrtc.SettingEngine
	se.DetachDataChannels()
	p := &Proxy{
		server: u,
		relay: &httputil.ReverseProxy{
			Rewrite:       func(r *httputil.ProxyRequest) { r.SetURL(u) },
			FlushInterval: -1,
			Transport:     toServer(roots),
		},
		api:   webrtc.NewAPI(webrtc.WithSettingEngine(se)),
		calls: &http.Client{Timeout: 30 * time.Second, Transport: toServer(roots)},
		links: map[string]*link{},
	}
	if err := p.listen(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Proxy) listen() error {
	// Again on the port it had, as the app keeps clients made with the address.
	// shortcut: one another app took meanwhile gives a new port, which those clients miss until made again.
	addr := "127.0.0.1:0"
	if p.ln != nil {
		addr = p.ln.Addr().String()
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return err
	}
	p.ln, p.dead = ln, false
	srv := &http.Server{Handler: p}
	go func() {
		_ = srv.Serve(ln)
		p.mu.Lock()
		if p.ln == ln {
			p.dead = true
		}
		p.mu.Unlock()
	}()
	return nil
}

// Base is where the proxy serves, listening again first when the old listener stopped.
func (p *Proxy) Base() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dead {
		if err := p.listen(); err != nil {
			return "", err
		}
	}
	return "http://" + p.ln.Addr().String(), nil
}

// Direct says whether calls to host go straight to it now.
func (p *Proxy) Direct(host string) bool {
	p.mu.Lock()
	l := p.links[host]
	p.mu.Unlock()
	return l != nil && l.isUp()
}

// Reset drops every link, so calls go through the relay at once and links are made again, and listens again: for
// after the app was suspended, or the network changed, when a link may be gone without having said so yet. iOS
// takes a suspended app's listening socket without a word, so it is opened again, on the port it had.
func (p *Proxy) Reset() {
	p.dropLinks()
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.ln.Close()
	if err := p.listen(); err != nil {
		// Base tries again.
		p.dead = true
	}
}

func (p *Proxy) dropLinks() {
	p.mu.Lock()
	links := p.links
	p.links = map[string]*link{}
	p.mu.Unlock()
	for _, l := range links {
		l.close()
	}
}

// Close stops the proxy and its links.
func (p *Proxy) Close() {
	p.dropLinks()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dead = false
	_ = p.ln.Close()
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host, rest, ok := hostPath(r.URL.Path)
	auth := r.Header.Get("Authorization")
	if !ok || auth == "" {
		p.relay.ServeHTTP(w, r)
		return
	}
	l := p.link(host, auth)
	if !l.ready() {
		p.relay.ServeHTTP(w, r)
		return
	}
	direct := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = &url.URL{Scheme: "http", Host: "host", Path: "/" + rest, RawQuery: r.URL.RawQuery}
			pr.Out.Host = "host"
		},
		Transport:     l.transport,
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, out *http.Request, err error) {
			// No channel opened, so nothing of the request was sent: it goes through the relay instead.
			if errors.Is(err, errNoChannel) {
				l.down()
				p.relay.ServeHTTP(w, r)
				return
			}
			w.WriteHeader(http.StatusBadGateway)
		},
	}
	direct.ServeHTTP(w, r)
}

// hostPath is the host a call is to and the path it has on the host, as the server relays them: a Connect call at
// /hosts/{id}/inaba.v1.X/Y, and a host's own REST path /v1/x at /v1/hosts/{id}/x.
func hostPath(p string) (host, rest string, ok bool) {
	if s, found := strings.CutPrefix(p, "/v1/hosts/"); found {
		host, rest, ok = strings.Cut(s, "/")
		return host, "v1/" + rest, ok
	}
	s, found := strings.CutPrefix(p, "/hosts/")
	if !found {
		return "", "", false
	}
	return strings.Cut(s, "/")
}

// link is host's, made with auth, the caller's sign-in; another sign-in makes another.
func (p *Proxy) link(host, auth string) *link {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.links[host]
	if l != nil && l.auth == auth {
		return l
	}
	if l != nil {
		go l.close()
	}
	l = &link{p: p, host: host, auth: auth}
	l.transport = &http.Transport{DialContext: l.dial, DisableKeepAlives: true}
	p.links[host] = l
	return l
}

// iceURLs are the server's STUN servers, asked for once.
func (p *Proxy) iceURLs(ctx context.Context) []string {
	p.mu.Lock()
	ice := p.ice
	p.mu.Unlock()
	if ice != nil {
		return ice
	}
	auth := inabav1connect.NewAuthServiceClient(connect.NewClient(connecthttp.NewTransport(p.calls, p.server.String())))
	res, err := auth.GetConfig(ctx, &inabav1.GetConfigRequest{})
	if err != nil {
		return nil
	}
	ice = append([]string{}, res.IceUrls...)
	p.mu.Lock()
	p.ice = ice
	p.mu.Unlock()
	return ice
}

var errNoChannel = errors.New("no data channel")

// link is one direct connection to a host.
type link struct {
	p          *Proxy
	host, auth string
	transport  *http.Transport

	mu         sync.Mutex
	pc         *webrtc.PeerConnection
	up         bool
	connecting bool
	tried      time.Time
	closed     bool
}

func (l *link) isUp() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.up
}

// ready says whether a call can go over the link now, and starts making it when it is not and has not been
// tried for a while.
func (l *link) ready() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.up {
		return true
	}
	if !l.connecting && !l.closed && (l.tried.IsZero() || time.Since(l.tried) > retry) {
		l.connecting, l.tried = true, time.Now()
		go l.connect()
	}
	return false
}

// connect offers a connection through the relay (PeerService.Connect) and takes the host's answer.
func (l *link) connect() {
	ok := false
	defer func() {
		if !ok {
			l.mu.Lock()
			l.connecting = false
			l.mu.Unlock()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ice := l.p.iceURLs(ctx)
	var cfg webrtc.Configuration
	for _, u := range ice {
		cfg.ICEServers = append(cfg.ICEServers, webrtc.ICEServer{URLs: []string{u}})
	}
	pc, err := l.p.api.NewPeerConnection(cfg)
	if err != nil {
		return
	}
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		switch s {
		case webrtc.PeerConnectionStateConnected:
			l.mu.Lock()
			if l.pc == pc {
				l.up, l.connecting = true, false
			}
			l.mu.Unlock()
		case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateDisconnected, webrtc.PeerConnectionStateClosed:
			l.drop(pc)
		}
	})
	// A channel must exist for the offer to ask for data channels at all.
	if _, err := pc.CreateDataChannel("init", nil); err != nil {
		_ = pc.Close()
		return
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		_ = pc.Close()
		return
	}
	// The host takes one complete offer, so wait until every candidate is in it.
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		_ = pc.Close()
		return
	}
	select {
	case <-gathered:
	case <-time.After(5 * time.Second):
	}
	peers := inabav1connect.NewPeerServiceClient(connect.NewClient(connecthttp.NewTransport(l.p.calls, l.p.server.JoinPath("hosts", l.host).String())))
	callCtx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Authorization", l.auth)
	res, err := peers.Connect(callCtx, &inabav1.ConnectRequest{OfferSdp: pc.LocalDescription().SDP, IceUrls: ice})
	if err != nil {
		_ = pc.Close()
		return
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		_ = pc.Close()
		return
	}
	l.pc = pc
	l.mu.Unlock()
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: res.AnswerSdp}); err != nil {
		l.drop(pc)
		return
	}
	ok = true
}

// drop ends pc, the link's connection, so calls go through the relay until it is made again.
func (l *link) drop(pc *webrtc.PeerConnection) {
	l.mu.Lock()
	if l.pc == pc {
		l.pc, l.up, l.connecting = nil, false, false
	}
	l.mu.Unlock()
	// Not in pion's callback: Close waits for it.
	go pc.Close()
}

// down drops the link a call found it could not use.
func (l *link) down() {
	l.mu.Lock()
	pc := l.pc
	l.mu.Unlock()
	if pc != nil {
		l.drop(pc)
	}
}

func (l *link) close() {
	l.mu.Lock()
	l.closed = true
	pc := l.pc
	l.mu.Unlock()
	if pc != nil {
		l.drop(pc)
	}
	l.transport.CloseIdleConnections()
}

// dial opens a data channel for one request, which the host serves as a connection of its own.
func (l *link) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	l.mu.Lock()
	pc := l.pc
	l.mu.Unlock()
	if pc == nil {
		return nil, errNoChannel
	}
	dc, err := pc.CreateDataChannel("rpc", nil)
	if err != nil {
		return nil, errors.Join(errNoChannel, err)
	}
	opened := make(chan struct{})
	dc.OnOpen(func() { close(opened) })
	select {
	case <-opened:
	case <-time.After(openTimeout):
		_ = dc.Close()
		return nil, errNoChannel
	case <-ctx.Done():
		_ = dc.Close()
		return nil, errors.Join(errNoChannel, ctx.Err())
	}
	raw, err := dc.DetachWithDeadline()
	if err != nil {
		return nil, errors.Join(errNoChannel, err)
	}
	return datachan.NewConn(raw), nil
}

// toServer is how the proxy reaches the server: the default transport, trusting roots where given.
func toServer(roots *x509.CertPool) http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	if roots != nil {
		t.TLSClientConfig = &tls.Config{RootCAs: roots}
	}
	return t
}
