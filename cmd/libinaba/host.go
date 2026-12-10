//go:build cgo && !yoke

// The host, for the macOS app that carries it (libinaba.h): left out of yoke's subset, which runs no host.
package main

/*
#define LIBINABA_BUILDING
#include "libinaba.h"

// cgo cannot call a C function pointer, so these call them for it.
static void call_bytes(inaba_bytes_fn fn, void *ctx, const uint8_t *data, size_t len) { fn(ctx, data, len); }
static void call_desktop(inaba_desktop_fn fn, void *ctx, uint64_t call, int32_t op, const uint8_t *req, size_t len) { fn(ctx, call, op, req, len); }
*/
import "C"

import (
	"context"
	"sync"
	"unsafe"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/desktop"
	"github.com/Alex4386/inaba/internal/embed"
)

// libinaba.h numbers the desktop operations; embed's copy must match it, or this does not compile.
var (
	_ = [1]struct{}{}[embed.OpDisplays-C.INABA_OP_DISPLAYS]
	_ = [1]struct{}{}[embed.OpPermissions-C.INABA_OP_PERMISSIONS]
	_ = [1]struct{}{}[embed.OpScreenshot-C.INABA_OP_SCREENSHOT]
	_ = [1]struct{}{}[embed.OpCaptureStart-C.INABA_OP_CAPTURE_START]
	_ = [1]struct{}{}[embed.OpCaptureStop-C.INABA_OP_CAPTURE_STOP]
	_ = [1]struct{}{}[embed.OpInput-C.INABA_OP_INPUT]
	_ = [1]struct{}{}[embed.OpPointer-C.INABA_OP_POINTER]
	_ = [1]struct{}{}[embed.OpShare-C.INABA_OP_SHARE]
)

var (
	lib = &embed.Lib{}
	// remote is the app's desktop, while it offers one.
	mu     sync.Mutex
	remote *embed.Remote
)

// bytesFn calls an app's callback with Go bytes, which it must not keep.
func bytesFn(fn C.inaba_bytes_fn, ctx unsafe.Pointer) func([]byte) {
	return func(b []byte) {
		if len(b) == 0 {
			C.call_bytes(fn, ctx, nil, 0)
			return
		}
		C.call_bytes(fn, ctx, (*C.uint8_t)(unsafe.Pointer(&b[0])), C.size_t(len(b)))
	}
}

//export inaba_set_log
func inaba_set_log(fn C.inaba_bytes_fn, ctx unsafe.Pointer) {
	if fn != nil {
		embed.LogTo(bytesFn(fn, ctx))
	}
}

//export inaba_set_state
func inaba_set_state(fn C.inaba_bytes_fn, ctx unsafe.Pointer) {
	if fn != nil {
		lib.OnState = bytesFn(fn, ctx)
	}
}

//export inaba_start
func inaba_start(config *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	// Copied: the host keeps reading its configuration after this returns.
	return answer(nil, lib.Start(append([]byte(nil), view(config, n)...)), out, outLen)
}

//export inaba_stop
func inaba_stop() { lib.Stop() }

//export inaba_status
func inaba_status(out **C.uint8_t, outLen *C.size_t) C.int32_t {
	return answer(lib.Status(), nil, out, outLen)
}

//export inaba_login_begin
func inaba_login_begin(request *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := lib.LoginBegin(context.Background(), view(request, n))
	return answer(b, err, out, outLen)
}

//export inaba_login_poll
func inaba_login_poll(deviceCode *C.char, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := lib.LoginPoll(context.Background(), C.GoString(deviceCode))
	return answer(b, err, out, outLen)
}

// inaba_call makes one RPC of the running host, as "/inaba.v1.Service/Method", with a serialized request:
// the app's settings use it. It blocks until the host answers.
//
//export inaba_call
func inaba_call(procedure *C.char, request *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := lib.Call(context.Background(), C.GoString(procedure), view(request, n))
	return answer(b, err, out, outLen)
}

//export inaba_register_desktop
func inaba_register_desktop(fn C.inaba_desktop_fn, ctx unsafe.Pointer) {
	mu.Lock()
	defer mu.Unlock()
	if fn == nil {
		remote = nil
		desktop.Register(nil)
		return
	}
	remote = &embed.Remote{Call: func(id uint64, op int32, req []byte) {
		var p *C.uint8_t
		if len(req) > 0 {
			p = (*C.uint8_t)(unsafe.Pointer(&req[0]))
		}
		C.call_desktop(fn, ctx, C.uint64_t(id), C.int32_t(op), p, C.size_t(len(req)))
	}}
	desktop.Register(remote)
}

func theRemote() *embed.Remote {
	mu.Lock()
	defer mu.Unlock()
	return remote
}

//export inaba_desktop_reply
func inaba_desktop_reply(call C.uint64_t, data *C.uint8_t, n C.size_t, failure *C.char) {
	if r := theRemote(); r != nil {
		msg := ""
		if failure != nil {
			msg = C.GoString(failure)
			if msg == "" {
				msg = "the desktop call failed"
			}
		}
		r.Reply(uint64(call), view(data, n), msg)
	}
}

//export inaba_desktop_frame
func inaba_desktop_frame(displayID C.uint32_t, data *C.uint8_t, n C.size_t, width, height, stride C.uint32_t, timestampNS C.uint64_t) {
	if r := theRemote(); r != nil {
		r.Frame(&desktop.Frame{
			DisplayID: uint32(displayID), Width: int(width), Height: int(height), Stride: int(stride),
			Format: inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA, Data: view(data, n), TimestampNS: uint64(timestampNS),
		})
	}
}

//export inaba_desktop_cursor
func inaba_desktop_cursor(displayID C.uint32_t, msg *C.uint8_t, n C.size_t) {
	c := &inabav1.DesktopCursor{}
	if r := theRemote(); r != nil && proto.Unmarshal(view(msg, n), c) == nil {
		// A frame of the pointer alone; Unmarshal copied its image out of the app's memory.
		r.Frame(&desktop.Frame{DisplayID: uint32(displayID), Cursor: c})
	}
}
