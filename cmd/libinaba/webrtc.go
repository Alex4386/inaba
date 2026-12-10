//go:build cgo && webrtc

package main

import (
	"crypto/x509"
	"errors"
	"sync"

	"github.com/Alex4386/inaba/internal/peerlink"
)

// The app's proxy: one, for the server it is signed in to. The C functions (peer.go) and the JNI ones (jni.go) both
// call the three below.
var proxy struct {
	sync.Mutex
	server string
	p      *peerlink.Proxy
	// roots, when set, are what the server's certificate is checked against, in place of the system's.
	roots *x509.CertPool
}

// peerRoots sets the certificates the proxy trusts for the server, as PEM, in place of the system's: the Android
// app's, which hands over what the device trusts (its own roots, the person's, and those the app brings), as Go
// cannot read the person's. A proxy already serving is closed, to start again trusting them.
func peerRoots(pem []byte) error {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return errors.New("no certificates in what was given")
	}
	proxy.Lock()
	defer proxy.Unlock()
	proxy.roots = pool
	if proxy.p != nil {
		proxy.p.Close()
		proxy.p = nil
	}
	return nil
}

// peerBase is where the proxy for server serves, started first, or started again for another server.
func peerBase(server string) (string, error) {
	proxy.Lock()
	defer proxy.Unlock()
	if proxy.p == nil || proxy.server != server {
		if proxy.p != nil {
			proxy.p.Close()
		}
		p, err := peerlink.StartWithRoots(server, proxy.roots)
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
