package desktop

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// A provider across the boundary answers calls by number, later and from another
// goroutine, and its frames reach the display's capture alone.
func TestRemoteDesktop(t *testing.T) {
	var r *Remote
	var ops []int32
	var mu sync.Mutex
	r = &Remote{Call: func(id uint64, op int32, req []byte) {
		mu.Lock()
		ops = append(ops, op)
		mu.Unlock()
		go func() {
			switch op {
			case OpDisplays:
				b, _ := proto.Marshal(&inabav1.DesktopDisplays{Displays: []*inabav1.DesktopDisplay{{Id: 1, Width: 3840, Height: 2160, Scale: 2, Primary: true}}})
				r.Reply(id, b, "")
			case OpInput:
				in := &inabav1.DesktopInput{}
				if proto.Unmarshal(req, in) != nil || in.GetClick().GetX() != 10 {
					r.Reply(id, nil, "not the click sent")
					return
				}
				r.Reply(id, nil, "")
				r.Reply(id, nil, "a second answer is dropped")
			case OpPermissions:
				r.Reply(id, nil, "the app is not allowed to look")
			default:
				r.Reply(id, nil, "")
			}
		}()
	}}
	ctx := context.Background()
	displays, err := r.Displays(ctx)
	if err != nil || len(displays) != 1 || displays[0].Width != 3840 {
		t.Fatalf("displays: %v %v", displays, err)
	}
	if err := r.Input(ctx, &inabav1.DesktopInput{DisplayId: 1, Event: &inabav1.DesktopInput_Click{Click: &inabav1.DesktopClick{X: 10, Y: 20}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Permissions(ctx); err == nil || err.Error() != "the app is not allowed to look" {
		t.Fatalf("a failed call: %v", err)
	}

	capture, stop := context.WithCancel(ctx)
	var frames atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- r.Capture(capture, &inabav1.DesktopCaptureStart{DisplayId: 1}, func(f *Frame) { frames.Add(1) })
	}()
	for deadline := time.Now().Add(5 * time.Second); frames.Load() == 0 && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		r.Frame(&Frame{DisplayID: 1, Width: 2, Height: 1, Stride: 8, Data: make([]byte, 8)})
		r.Frame(&Frame{DisplayID: 2})
	}
	if err := r.Capture(ctx, &inabav1.DesktopCaptureStart{DisplayId: 1}, func(*Frame) {}); err == nil {
		t.Fatal("a display was captured twice at once")
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	n := frames.Load()
	r.Frame(&Frame{DisplayID: 1})
	if n == 0 || frames.Load() != n {
		t.Fatalf("frames: %d then %d", n, frames.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ops) != 5 || ops[3] != OpCaptureStart || ops[4] != OpCaptureStop {
		t.Fatalf("calls: %v", ops)
	}

	// An answer that never comes fails the call rather than hold it for good.
	callTimeout = 50 * time.Millisecond
	defer func() { callTimeout = 30 * time.Second }()
	silent := &Remote{Call: func(uint64, int32, []byte) {}}
	if _, err := silent.Displays(ctx); err == nil {
		t.Fatal("a call with no answer returned")
	}
}
