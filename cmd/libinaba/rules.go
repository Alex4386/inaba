//go:build cgo

package main

/*
#define LIBINABA_BUILDING
#include "libinaba.yoke.h"
*/
import "C"

import (
	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/rules"
)

//export inaba_server_url
func inaba_server_url(typed *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	s, err := rules.ServerURL(string(view(typed, n)))
	return answer([]byte(s), err, out, outLen)
}

//export inaba_provider_id_check
func inaba_provider_id_check(id *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	return answer(nil, rules.CheckProviderID(string(view(id, n))), out, outLen)
}

//export inaba_password_min
func inaba_password_min() C.int32_t { return rules.MinPassword }

//export inaba_password_check
func inaba_password_check(password *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	return answer(nil, rules.CheckPassword(string(view(password, n))), out, outLen)
}

//export inaba_channel_events
func inaba_channel_events(out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := proto.Marshal(&inabav1.ChannelEvents{Events: rules.ChannelEvents})
	return answer(b, err, out, outLen)
}

//export inaba_attachment_limits
func inaba_attachment_limits(out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := proto.Marshal(&inabav1.AttachmentLimits{
		MaxCount: rules.MaxAttachments, MaxImageBytes: rules.MaxImageBytes,
		MaxFileBytes: rules.MaxFileBytes, MaxTotalBytes: rules.MaxAttachmentBytes,
	})
	return answer(b, err, out, outLen)
}

//export inaba_attachment_problem
func inaba_attachment_problem(size C.int64_t, mimeType *C.uint8_t, n C.size_t, heldCount, heldBytes C.int64_t) C.int32_t {
	return C.int32_t(rules.AttachmentProblem(int(size), string(view(mimeType, n)), int(heldCount), int(heldBytes)))
}

//export inaba_layout_popouts
func inaba_layout_popouts(layout *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := proto.Marshal(&inabav1.PoppedOutTabs{Tabs: rules.PoppedOut(string(view(layout, n)))})
	return answer(b, err, out, outLen)
}
