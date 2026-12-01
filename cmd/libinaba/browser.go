//go:build cgo && !yoke

package main

/*
#include <stdint.h>
#include <stddef.h>
*/
import "C"

import "github.com/Alex4386/inaba/internal/modules/browser"

// The app asks before the host runs, to offer installing a browser only when the host would find none.
//
//export inaba_browser
func inaba_browser(out **C.uint8_t, outLen *C.size_t) C.int32_t {
	bin, _ := browser.LookPath()
	return answer([]byte(bin), nil, out, outLen)
}
