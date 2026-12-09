//go:build cgo

// libinaba is inaba as a C library, for an app that carries it: built with -buildmode=c-archive.
// What every build has is in the files without a build tag: yoke's subset of routines
// (libinaba.yoke.h, make libinaba-yoke builds it alone with -tags yoke). host.go adds the host
// itself (libinaba.h, make libinaba). jni.go is the yoke subset for Android, over JNI. The logic is in
// internal/; these files only cross the boundary.
package main

/*
#include <stdlib.h>
#define LIBINABA_BUILDING
#include "libinaba.yoke.h"
*/
import "C"

import (
	"unsafe"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A c-archive has no main to run.
func main() {}

// answer puts b, or the error, in the caller's out as C memory.
func answer(b []byte, err error, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	code := C.int32_t(0)
	if err != nil {
		b, _ = proto.Marshal(&inabav1.EmbedError{Message: err.Error()})
		code = 1
	}
	if out != nil && outLen != nil {
		*out, *outLen = nil, C.size_t(len(b))
		if len(b) > 0 {
			*out = (*C.uint8_t)(C.CBytes(b))
		}
	}
	return code
}

// view is the app's bytes as a slice, without copying; good only during the call.
func view(data *C.uint8_t, n C.size_t) []byte {
	if data == nil || n == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(data)), int(n))
}

//export inaba_free
func inaba_free(data *C.uint8_t) { C.free(unsafe.Pointer(data)) }
