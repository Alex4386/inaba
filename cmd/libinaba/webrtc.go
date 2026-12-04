//go:build cgo && webrtc

package main

/*
#define LIBINABA_BUILDING
#include "libinaba.yoke.h"
*/
import "C"

import (
	"sync"

	"github.com/Alex4386/inaba/internal/peerlink"
)

// The app's proxy: one, for the server it is signed in to.
var proxy struct {
	sync.Mutex
	server string
	p      *peerlink.Proxy
}

//export inaba_peer_base
func inaba_peer_base(server *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	s := string(view(server, n))
	proxy.Lock()
	defer proxy.Unlock()
	if proxy.p == nil || proxy.server != s {
		if proxy.p != nil {
			proxy.p.Close()
		}
		p, err := peerlink.Start(s)
		if err != nil {
			proxy.p = nil
			return answer(nil, err, out, outLen)
		}
		proxy.server, proxy.p = s, p
	}
	base, err := proxy.p.Base()
	return answer([]byte(base), err, out, outLen)
}

//export inaba_peer_direct
func inaba_peer_direct(host *C.uint8_t, n C.size_t) C.int32_t {
	proxy.Lock()
	p := proxy.p
	proxy.Unlock()
	if p != nil && p.Direct(string(view(host, n))) {
		return 1
	}
	return 0
}

//export inaba_peer_reset
func inaba_peer_reset() {
	proxy.Lock()
	p := proxy.p
	proxy.Unlock()
	if p != nil {
		p.Reset()
	}
}
