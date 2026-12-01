//go:build cgo

package main

/*
#define LIBINABA_BUILDING
#include "libinaba.yoke.h"
*/
import "C"

import (
	"crypto/ecdh"

	"github.com/Alex4386/inaba/internal/pushseal"
)

//export inaba_push_open
func inaba_push_open(key *C.uint8_t, keyLen C.size_t, sealed *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	k, err := ecdh.X25519().NewPrivateKey(view(key, keyLen))
	if err != nil {
		return answer(nil, err, out, outLen)
	}
	b, err := pushseal.Open(k, view(sealed, n))
	return answer(b, err, out, outLen)
}
