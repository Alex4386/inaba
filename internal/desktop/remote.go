package desktop

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// The operations a desktop provider is called with: libinaba.h's INABA_OP_ values, which
// cmd/libinaba checks these against when it compiles.
const (
	OpDisplays     int32 = 1 // no request; answers DesktopDisplays
	OpPermissions  int32 = 2 // no request; answers DesktopPermissions
	OpScreenshot   int32 = 3 // DesktopScreenshot; answers DesktopFrame
	OpCaptureStart int32 = 4 // DesktopCaptureStart; answers nothing, then sends frames
	OpCaptureStop  int32 = 5 // DesktopCaptureStop; answers nothing
	OpInput        int32 = 6 // DesktopInput; answers nothing
	OpPointer      int32 = 7 // DesktopPointer with the display's id; answers DesktopPointer, where the pointer is
	OpShare        int32 = 8 // no request; a person in inaba asks to share the screen; answers nothing, or why not
)

// callTimeout is how long a provider gets to answer: asking the system for a screenshot
// or a permission can take seconds.
var callTimeout = 30 * time.Second

// Remote is a desktop provided across a boundary, the library's or inaba-desktop-helper's pipe:
// each call goes out through Call with a number, and its answer comes back, at once or later and
// from any thread, through Reply. Frames come in through Frame.
type Remote struct {
	// Call hands a request to the provider. It must not block on the answer.
	Call func(id uint64, op int32, req []byte)

	mu       sync.Mutex
	next     uint64
	waiting  map[uint64]chan reply
	captures map[uint32]func(*Frame)
}

type reply struct {
	data []byte
	err  string
}

func (r *Remote) call(ctx context.Context, op int32, req proto.Message, res proto.Message) error {
	var body []byte
	if req != nil {
		var err error
		if body, err = proto.Marshal(req); err != nil {
			return err
		}
	}
	ch := make(chan reply, 1)
	r.mu.Lock()
	r.next++
	id := r.next
	if r.waiting == nil {
		r.waiting = map[uint64]chan reply{}
	}
	r.waiting[id] = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.waiting, id)
		r.mu.Unlock()
	}()
	r.Call(id, op, body)
	answered := func(got reply) error {
		if got.err != "" {
			return errors.New(got.err)
		}
		if res == nil {
			return nil
		}
		return proto.Unmarshal(got.data, res)
	}
	select {
	case got := <-ch:
		return answered(got)
	case <-ctx.Done():
		// An answer that came meanwhile wins: a capture whose frames came was started.
		select {
		case got := <-ch:
			return answered(got)
		default:
		}
		return ctx.Err()
	case <-time.After(callTimeout):
		return fmt.Errorf("the desktop did not answer within %s", callTimeout)
	}
}

// Reply is the provider's answer to call id: data, or why it failed. An answer to a call
// no longer waited for is dropped. data is copied.
func (r *Remote) Reply(id uint64, data []byte, err string) {
	r.mu.Lock()
	ch := r.waiting[id]
	r.mu.Unlock()
	if ch != nil {
		// Buffered for the one answer; a second for the same call is dropped.
		select {
		case ch <- reply{data: append([]byte(nil), data...), err: err}:
		default:
		}
	}
}

// fail answers every call still waited for with why: the provider is gone.
func (r *Remote) fail(why string) {
	r.mu.Lock()
	ids := make([]uint64, 0, len(r.waiting))
	for id := range r.waiting {
		ids = append(ids, id)
	}
	r.mu.Unlock()
	for _, id := range ids {
		r.Reply(id, nil, why)
	}
}

// Frame is a captured frame from the provider, handed to the display's capture and not
// kept: f.Data may be the provider's memory.
func (r *Remote) Frame(f *Frame) {
	r.mu.Lock()
	sink := r.captures[f.DisplayID]
	r.mu.Unlock()
	if sink != nil {
		sink(f)
	}
}

func (r *Remote) Displays(ctx context.Context) ([]*inabav1.DesktopDisplay, error) {
	res := &inabav1.DesktopDisplays{}
	return res.Displays, r.call(ctx, OpDisplays, nil, res)
}

func (r *Remote) Permissions(ctx context.Context) (*inabav1.DesktopPermissions, error) {
	res := &inabav1.DesktopPermissions{}
	return res, r.call(ctx, OpPermissions, nil, res)
}

func (r *Remote) Screenshot(ctx context.Context, req *inabav1.DesktopScreenshot) (*Frame, error) {
	res := &inabav1.DesktopFrame{}
	if err := r.call(ctx, OpScreenshot, req, res); err != nil {
		return nil, err
	}
	return &Frame{DisplayID: res.DisplayId, Width: int(res.Width), Height: int(res.Height), Stride: int(res.Stride), Format: res.Format, Data: res.Data, TimestampNS: res.TimestampNs}, nil
}

func (r *Remote) Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*Frame)) error {
	r.mu.Lock()
	if r.captures == nil {
		r.captures = map[uint32]func(*Frame){}
	}
	if r.captures[req.DisplayId] != nil {
		r.mu.Unlock()
		return fmt.Errorf("display %d is being captured already", req.DisplayId)
	}
	// One frame at a time reaches sink, whatever threads the provider sends them from.
	var one sync.Mutex
	r.captures[req.DisplayId] = func(f *Frame) {
		one.Lock()
		defer one.Unlock()
		sink(f)
	}
	r.mu.Unlock()
	stop := func() {
		r.mu.Lock()
		delete(r.captures, req.DisplayId)
		r.mu.Unlock()
	}
	if err := r.call(ctx, OpCaptureStart, req, nil); err != nil {
		stop()
		return err
	}
	<-ctx.Done()
	stop()
	// The capture's own context has ended; the provider is still told.
	bg, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return r.call(bg, OpCaptureStop, &inabav1.DesktopCaptureStop{DisplayId: req.DisplayId}, nil)
}

func (r *Remote) Input(ctx context.Context, in *inabav1.DesktopInput) error {
	return r.call(ctx, OpInput, in, nil)
}

// Share is a person in inaba asking for the screen to be shared, which a provider whose system asks the person at the
// machine (the portal of a GNOME or KDE session) starts on; a provider that needs no asking does not know the call.
func (r *Remote) Share(ctx context.Context) error { return r.call(ctx, OpShare, nil, nil) }

// Pointer is where the pointer is; an app from before OpPointer fails it, and the agent's
// tools fall back to where an agent last put it.
func (r *Remote) Pointer(ctx context.Context, display uint32) (float64, float64, error) {
	res := &inabav1.DesktopPointer{}
	err := r.call(ctx, OpPointer, &inabav1.DesktopPointer{DisplayId: display}, res)
	return res.X, res.Y, err
}
