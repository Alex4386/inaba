//go:build cgo && !webrtc

package main

/*
#define LIBINABA_BUILDING
#include "libinaba.yoke.h"
*/
import "C"

import "errors"

// Built without -tags webrtc, as the notification extension's is: no direct connections, so the app's
// calls to hosts go through the server's relay as they did before.

//export inaba_peer_base
func inaba_peer_base(server *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	return answer(nil, errors.New("built without webrtc"), out, outLen)
}

//export inaba_peer_direct
func inaba_peer_direct(host *C.uint8_t, n C.size_t) C.int32_t { return 0 }

//export inaba_peer_reset
func inaba_peer_reset() {}
