//go:build cgo

package main

/*
#define LIBINABA_BUILDING
#include "libinaba.yoke.h"
*/
import "C"

import (
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"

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

// packageVersion is inaba_package_version on the JSON array of an agent's command.
func packageVersion(in []byte) ([]byte, error) {
	var command []string
	if err := json.Unmarshal(in, &command); err != nil {
		return nil, err
	}
	v, ok := rules.PackageVersion(command)
	if !ok {
		return nil, errors.New("the command runs no npx or uvx package")
	}
	return []byte(v), nil
}

// withPackageVersion is inaba_with_package_version on the JSON {"command":[…],"version":"…"}.
func withPackageVersion(in []byte) ([]byte, error) {
	var req struct {
		Command []string `json:"command"`
		Version string   `json:"version"`
	}
	if err := json.Unmarshal(in, &req); err != nil {
		return nil, err
	}
	return json.Marshal(rules.WithPackageVersion(req.Command, req.Version))
}

//export inaba_package_version
func inaba_package_version(command *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := packageVersion(view(command, n))
	return answer(b, err, out, outLen)
}

//export inaba_with_package_version
func inaba_with_package_version(in *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := withPackageVersion(view(in, n))
	return answer(b, err, out, outLen)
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
		MaxFileBytes: rules.MaxUploadBytes, MaxTotalBytes: rules.MaxAttachmentBytes, MaxUploadPieceBytes: rules.MaxUploadPiece,
	})
	return answer(b, err, out, outLen)
}

//export inaba_attachment_problem
func inaba_attachment_problem(size C.int64_t, mimeType *C.uint8_t, n C.size_t, heldCount, heldBytes C.int64_t) C.int32_t {
	return C.int32_t(rules.AttachmentProblem(int(size), string(view(mimeType, n)), int(heldCount), int(heldBytes)))
}

//export inaba_attachment_inline
func inaba_attachment_inline(size C.int64_t, mimeType *C.uint8_t, n C.size_t, inlineHeld C.int64_t) C.int32_t {
	if rules.Inline(int(size), string(view(mimeType, n)), int(inlineHeld)) {
		return 1
	}
	return 0
}

//export inaba_layout_popouts
func inaba_layout_popouts(layout *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := proto.Marshal(&inabav1.PoppedOutTabs{Tabs: rules.PoppedOut(string(view(layout, n)))})
	return answer(b, err, out, outLen)
}

// The trackpads the apps hold, one for each desktop picture shown, by handle.
var (
	trackpads    sync.Map
	lastTrackpad atomic.Int64
)

func trackpadNew() int64 {
	id := lastTrackpad.Add(1)
	trackpads.Store(id, &rules.Trackpad{})
	return id
}

// trackpadFeed answers the JSON of the PointerActs a TouchEvent's JSON makes. A picture's touches come one at a
// time, from its one thread.
func trackpadFeed(id int64, event []byte) ([]byte, error) {
	p, ok := trackpads.Load(id)
	if !ok {
		return nil, errors.New("no such trackpad")
	}
	var e rules.TouchEvent
	if err := json.Unmarshal(event, &e); err != nil {
		return nil, err
	}
	acts := p.(*rules.Trackpad).Feed(e)
	if acts == nil {
		acts = []rules.PointerAct{}
	}
	return json.Marshal(acts)
}

//export inaba_trackpad_new
func inaba_trackpad_new() C.int64_t { return C.int64_t(trackpadNew()) }

//export inaba_trackpad_free
func inaba_trackpad_free(id C.int64_t) { trackpads.Delete(int64(id)) }

//export inaba_trackpad_feed
func inaba_trackpad_feed(id C.int64_t, event *C.uint8_t, n C.size_t, out **C.uint8_t, outLen *C.size_t) C.int32_t {
	b, err := trackpadFeed(int64(id), view(event, n))
	return answer(b, err, out, outLen)
}
