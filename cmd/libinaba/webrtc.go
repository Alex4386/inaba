//go:build cgo && webrtc

package main

import (
	"sync"

	"github.com/Alex4386/inaba/internal/peerlink"
)

// The app's proxy: one, for the server it is signed in to. The C functions (peer.go) and the JNI ones (jni.go) both
// call the three below.
var proxy struct {
	sync.Mutex
	server string
	p      *peerlink.Proxy
}

// peerBase is where the proxy for server serves, started first, or started again for another server.
func peerBase(server string) (string, error) {
	proxy.Lock()
	defer proxy.Unlock()
	if proxy.p == nil || proxy.server != server {
		if proxy.p != nil {
			proxy.p.Close()
		}
		p, err := peerlink.Start(server)
		if err != nil {
			proxy.p = nil
			return "", err
		}
		proxy.server, proxy.p = server, p
	}
	return proxy.p.Base()
}

// peerDirect says whether calls to host go straight to it now.
func peerDirect(host string) bool {
	proxy.Lock()
	p := proxy.p
	proxy.Unlock()
	return p != nil && p.Direct(host)
}

// peerReset drops the links and has the proxy listen again (peerlink.Proxy.Reset).
func peerReset() {
	proxy.Lock()
	p := proxy.p
	proxy.Unlock()
	if p != nil {
		p.Reset()
	}
}
