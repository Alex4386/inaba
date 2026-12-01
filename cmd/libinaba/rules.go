//go:build cgo

package main

/*
#define LIBINABA_BUILDING
#include "libinaba.yoke.h"
*/
import "C"

import "github.com/Alex4386/inaba/internal/rules"

//export inaba_server_url
func inaba_server_url(typed *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	s, err := rules.ServerURL(string(view(typed, n)))
	return answer([]byte(s), err, out, outLen)
}
