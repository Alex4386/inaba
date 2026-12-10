package browser

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	gproto "google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// cast is one page's picture, shown to everyone watching it: a single screencast whose frames each watcher
// gets the latest of. Two tabs on the same thread watch side by side instead of taking the page from each
// other, which restarted the picture, and resized the window, back and forth.
type cast struct {
	subs map[chan *inabav1.PageFrame]struct{}
	stop context.CancelFunc
	// ended is closed when the screencast does: the page closed, or it would not start.
	ended chan struct{}
	err   error
	// last is the latest picture, for one who joins: Chrome sends a frame only when the page changes.
	last *inabav1.PageFrame
	// painted counts the frames, so the pointer's shape is looked for again as the page changes.
	painted atomic.Uint64
}

// watch joins the page's cast, starting it for the first watcher. The picture is the window's own size:
// each viewer scales it down to its panel, so one viewer's panel does not set what the others see.
// leave lets go; the last to leave stops the screencast.
func (s *service) watch(in *instance, p *rod.Page) (frames <-chan *inabav1.PageFrame, ended <-chan struct{}, leave func(), err func() error) {
	id := string(p.TargetID)
	sub := make(chan *inabav1.PageFrame, 1)
	s.mu.Lock()
	c := s.casts[id]
	if c == nil {
		ctx, stop := context.WithCancel(context.Background())
		c = &cast{subs: map[chan *inabav1.PageFrame]struct{}{}, stop: stop, ended: make(chan struct{})}
		s.casts[id] = c
		go s.run(ctx, c, in, p)
	}
	c.subs[sub] = struct{}{}
	// One who joins sees the page at once, with who has it now rather than when the picture was taken.
	if c.last != nil {
		f := gproto.Clone(c.last).(*inabav1.PageFrame)
		f.Control, f.AgentCursor, f.Dialog, f.Cursor = in.controlNow(), in.cursorOf(id), in.dialogOf(id), in.shapeOf(id)
		sub <- f
	}
	s.mu.Unlock()
	leave = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(c.subs, sub)
		if len(c.subs) == 0 {
			c.stop()
			if s.casts[id] == c {
				delete(s.casts, id)
			}
		}
	}
	return sub, c.ended, leave, func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		return c.err
	}
}

// run screencasts the page to the cast's watchers until no one watches or the page goes.
func (s *service) run(ctx context.Context, c *cast, in *instance, p *rod.Page) {
	id := string(p.TargetID)
	defer func() {
		s.mu.Lock()
		if s.casts[id] == c {
			delete(s.casts, id)
		}
		s.mu.Unlock()
		close(c.ended)
	}()
	// A screencast a viewer gone astray left running would refuse this one.
	_ = proto.PageStopScreencast{}.Call(p)
	p = p.Context(ctx)
	start := proto.PageStartScreencast{Format: proto.PageStartScreencastFormatJpeg, Quality: ptr(70)}
	// The history moves only as the page navigates, so it is asked for again only then, not each frame. The
	// address alone missed a navigation away and back between two frames, as Chrome paints no page in between.
	stale := true
	var back, forward bool
	// at is the address of the history's entry as last read: a frame at another address was painted after a
	// navigation that read did not see yet (one that came before this viewer, or before Chrome counted it).
	at := ""
	wait := p.EachEvent(func(f *proto.PageScreencastFrame) bool {
		c.painted.Add(1)
		frame := &inabav1.PageFrame{PageId: id, Jpeg: f.Data, Control: in.controlNow(), AgentCursor: in.cursorOf(id), Dialog: in.dialogOf(id), Cursor: in.shapeOf(id)}
		if m := f.Metadata; m != nil {
			frame.ViewportWidth, frame.ViewportHeight = m.DeviceWidth, m.DeviceHeight
		}
		if info, err := p.Info(); err == nil {
			frame.Url, frame.Title = info.URL, info.Title
		}
		if stale || frame.Url != at {
			if h, err := (proto.PageGetNavigationHistory{}).Call(p); err == nil {
				back, forward, stale = h.CurrentIndex > 0, h.CurrentIndex < len(h.Entries)-1, false
				if h.CurrentIndex >= 0 && h.CurrentIndex < len(h.Entries) {
					at = h.Entries[h.CurrentIndex].URL
				}
			}
		}
		frame.CanGoBack, frame.CanGoForward = gproto.Bool(back), gproto.Bool(forward)
		s.mu.Lock()
		c.last = frame
		for sub := range c.subs {
			// The latest frame only: one not yet taken is replaced, so a slow watcher holds no one up.
			select {
			case <-sub:
			default:
			}
			sub <- frame
		}
		s.mu.Unlock()
		// Chrome sends the next frame once this one is acknowledged.
		_ = proto.PageScreencastFrameAck{SessionID: f.SessionID}.Call(p)
		return false
	}, func(e *proto.PageJavascriptDialogOpening) bool {
		// Headless, nothing shows it: the page waits on whoever watches it to answer.
		in.setDialog(id, &inabav1.PageDialog{Type: string(e.Type), Message: e.Message, DefaultPrompt: e.DefaultPrompt})
		return false
	}, func(*proto.PageJavascriptDialogClosed) bool {
		in.endDialog(id)
		return false
	}, func(e *proto.PageFrameNavigated) bool {
		stale = stale || e.Frame.ParentID == ""
		return false
	}, func(*proto.PageNavigatedWithinDocument) bool {
		stale = true
		return false
	}, func(e *proto.TargetTargetDestroyed) bool {
		return e.TargetID == p.TargetID
	})
	// Its dialogs come with the Page domain; one already open is told again as it is enabled, and one
	// answered while no one watched is forgotten.
	in.endDialog(id)
	_ = proto.PageEnable{}.Call(p)
	// Chrome sends no frames for a page in the background, and the agent's browser tools and the person's
	// pages share one window: a page the agent used came to the front over the one watched, whose picture
	// then stopped, a spinner or frozen, with clicks going to it unseen. The page watched comes to the front,
	// and back to it whenever something else takes it.
	// shortcut: two viewers watching two pages of one window take the front from each other; a window per page if that matters.
	_ = proto.PageBringToFront{}.Call(p)
	if err := start.Call(p); err != nil {
		s.mu.Lock()
		c.err = err
		s.mu.Unlock()
		return
	}
	go keepInFront(ctx, p)
	go followShape(ctx, in, p, &c.painted)
	wait()
	// No one watches any more, or the page went; it stops sending, if it is still there to hear it.
	_ = proto.PageStopScreencast{}.Call(p.Context(context.Background()))
}

// keepInFront brings the page back to the front while it is watched, each time it finds it hidden.
func keepInFront(ctx context.Context, p *rod.Page) {
	tick := time.NewTicker(frontCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		r, err := proto.RuntimeEvaluate{Expression: "document.visibilityState"}.Call(p.Timeout(frontCheck))
		if err == nil && r.Result.Value.Str() == "hidden" {
			_ = proto.PageBringToFront{}.Call(p.Timeout(frontCheck))
		}
	}
}

// How often a watched page is checked for having lost the front.
const frontCheck = 2 * time.Second
