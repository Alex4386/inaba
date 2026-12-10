//go:build cgo

package main

/*
#define LIBINABA_BUILDING
#include "libinaba.yoke.h"
*/
import "C"

// The direct connections to hosts (webrtc.go; webrtc_off.go without -tags webrtc), for C.

//export inaba_peer_base
func inaba_peer_base(server *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	base, err := peerBase(string(view(server, n)))
	return answer([]byte(base), err, out, outLen)
}

//export inaba_peer_direct
func inaba_peer_direct(host *C.uint8_t, n C.size_t) C.int32_t {
	if peerDirect(string(view(host, n))) {
		return 1
	}
	return 0
}

//export inaba_peer_reset
func inaba_peer_reset() { peerReset() }
