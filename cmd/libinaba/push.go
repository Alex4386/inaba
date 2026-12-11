//go:build cgo

package main

/*
#define LIBINABA_BUILDING
#include "libinaba.yoke.h"
*/
import "C"

import (
	"crypto/ecdh"
	"encoding/json"

	"github.com/Alex4386/inaba/internal/pushseal"
	"github.com/Alex4386/inaba/internal/rules"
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

// pushWithdrawn answers the JSON of the indexes of shown that the withdrawals remove.
func pushWithdrawn(in []byte) ([]byte, error) {
	var req struct {
		Shown    []rules.Shown      `json:"shown"`
		Withdraw []rules.Withdrawal `json:"withdraw"`
	}
	if err := json.Unmarshal(in, &req); err != nil {
		return nil, err
	}
	return json.Marshal(rules.Withdrawn(req.Shown, req.Withdraw))
}

//export inaba_push_withdrawn
func inaba_push_withdrawn(in *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := pushWithdrawn(view(in, n))
	return answer(b, err, out, outLen)
}
