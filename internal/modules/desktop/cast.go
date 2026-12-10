package desktop

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	desk "github.com/Alex4386/inaba/internal/desktop"
)

const (
	// What a viewer gets when it does not say: enough to read text, light enough to encode.
	defaultMaxDimension, defaultFPS = 1920, 30
	// The most a viewer may ask for.
	maxMaxDimension, maxFPS = 8192, 60
	jpegQuality             = 70
)

// cast is one display being captured, for everyone watching it: the provider's frames are
// encoded one at a time, and each viewer is sent the newest.
type cast struct {
	display uint32
	stop    context.CancelFunc

	mu      sync.Mutex
	viewers int
	// raw is the frame waiting to be encoded, and busy whether the encoder holds it; a
	// frame that arrives meanwhile is dropped rather than queued: the next is newer.
	raw  desk.Frame
	busy bool
	wake chan struct{}
	// jpeg is the newest encoded frame, seq its number, and fresh is closed when a newer one is ready.
	jpeg  []byte
	seq   uint64
	fresh chan struct{}
	// cursor is the pointer, for a capture with it apart, its image kept from the frame that brought it; cursorSeq
	// counts its changes. fresh is closed on those too.
	cursor    *inabav1.DesktopCursor
	cursorSeq uint64
	// apart is whether the capture sends the pointer apart. drawers are its viewers who did not ask for that (from
	// before it), for whom the pointer is drawn into a picture of their own, drawn, numbered drawnSeq; redraw is that
	// picture wanted again, with the pointer moved, from the last frame. displayWidth scales the pointer to the picture.
	apart        bool
	drawers      int
	drawn        []byte
	drawnSeq     uint64
	redraw       bool
	displayWidth int
	// err is why capturing ended, once it has.
	err  error
	done chan struct{}

	framesIn, framesOut, bytesIn uint64
	width, height                int
	encodeMS                     float64
}

func (c *cast) stats() *inabav1.DesktopCaptureStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return &inabav1.DesktopCaptureStats{DisplayId: c.display, Viewers: uint32(c.viewers), FramesIn: c.framesIn, FramesOut: c.framesOut, BytesIn: c.bytesIn, Width: uint32(c.width), Height: uint32(c.height), EncodeMs: c.encodeMS}
}

// take is the provider's frame arriving: counted, and copied for the encoder if it is free.
// f.Data is the provider's memory, good only until this returns.
func (c *cast) take(f *desk.Frame) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.framesIn++
	c.bytesIn += uint64(len(f.Data))
	moved := f.Cursor != nil && c.pointer(f.Cursor)
	if c.busy || f.Format != inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA || f.Width <= 0 || f.Height <= 0 || f.Stride < f.Width*4 || len(f.Data) < f.Stride*(f.Height-1)+f.Width*4 {
		if moved {
			c.again()
		}
		return
	}
	buf := c.raw.Data[:0]
	c.raw = *f
	c.raw.Data = append(buf, f.Data...)
	c.busy = true
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// again has the last frame drawn again with the pointer for those who want it drawn in, when the encoder is free. c.mu
// is held.
func (c *cast) again() {
	if !c.apart || c.drawers == 0 || c.busy || len(c.raw.Data) == 0 {
		return
	}
	c.busy, c.redraw = true, true
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// pointer notes the pointer a frame brought, waking viewers when it changed, and says whether it did. c.mu is held.
func (c *cast) pointer(p *inabav1.DesktopCursor) bool {
	next := proto.Clone(p).(*inabav1.DesktopCursor)
	if len(next.Image) == 0 && c.cursor != nil && c.cursor.Serial == next.Serial {
		next.Image = c.cursor.Image
	}
	if proto.Equal(next, c.cursor) {
		return false
	}
	c.cursor = next
	c.cursorSeq++
	close(c.fresh)
	c.fresh = make(chan struct{})
	return true
}

// pointerFor is the pointer to send a viewer who has its image for the serial had: without it, when it is the same.
func pointerFor(p *inabav1.DesktopCursor, had uint64) *inabav1.DesktopCursor {
	if p == nil || p.Serial != had {
		return p
	}
	out := proto.CloneOf(p)
	out.Image = nil
	return out
}

// encode turns the waiting frames into JPEG until ctx ends.
func (c *cast) encode(ctx context.Context) {
	var rgba, withPointer image.RGBA
	var out bytes.Buffer
	// The pointer's image, decoded, and the serial it is for.
	var look image.Image
	var lookSerial uint64
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
		}
		c.mu.Lock()
		only, draw, cur := c.redraw, c.apart && c.drawers > 0, c.cursor
		c.redraw = false
		c.mu.Unlock()
		// busy keeps take off raw meanwhile; rgba still has the last frame when only the pointer moved.
		f := &c.raw
		began := time.Now()
		var err error
		var plain, drawn []byte
		if !only {
			toRGBA(&rgba, f)
			out.Reset()
			if err = jpeg.Encode(&out, &rgba, &jpeg.Options{Quality: jpegQuality}); err == nil {
				plain = append([]byte(nil), out.Bytes()...)
			}
		}
		if draw && err == nil {
			if cur != nil && len(cur.Image) > 0 && cur.Serial != lookSerial {
				look, _ = png.Decode(bytes.NewReader(cur.Image))
				lookSerial = cur.Serial
			}
			withPointer.Pix = append(withPointer.Pix[:0], rgba.Pix...)
			withPointer.Stride, withPointer.Rect = rgba.Stride, rgba.Rect
			if cur != nil && cur.Visible && look != nil && cur.Serial == lookSerial {
				k := 1.0
				if c.displayWidth > 0 {
					k = float64(f.Width) / float64(c.displayWidth)
				}
				drawPointer(&withPointer, look, cur, k)
			}
			out.Reset()
			if err = jpeg.Encode(&out, &withPointer, &jpeg.Options{Quality: jpegQuality}); err == nil {
				drawn = append([]byte(nil), out.Bytes()...)
			}
		}
		c.mu.Lock()
		c.busy = false
		if plain != nil {
			c.jpeg = plain
			c.seq++
			c.framesOut++
			c.width, c.height = f.Width, f.Height
			c.encodeMS = float64(time.Since(began).Microseconds()) / 1000
		}
		if drawn != nil {
			c.drawn = drawn
			c.drawnSeq++
		}
		if plain != nil || drawn != nil {
			close(c.fresh)
			c.fresh = make(chan struct{})
		}
		c.mu.Unlock()
	}
}

// drawPointer lays the pointer's image over the picture, scaled by k from the display's pixels to the picture's.
func drawPointer(dst *image.RGBA, look image.Image, p *inabav1.DesktopCursor, k float64) {
	b := look.Bounds()
	w, h := int(float64(b.Dx())*k+0.5), int(float64(b.Dy())*k+0.5)
	ox, oy := int(math.Round((p.X-float64(p.HotX))*k)), int(math.Round((p.Y-float64(p.HotY))*k))
	for y := range h {
		for x := range w {
			at := image.Pt(ox+x, oy+y)
			if !at.In(dst.Rect) {
				continue
			}
			// Premultiplied, 16 bits a channel.
			r, g, bl, a := look.At(b.Min.X+int(float64(x)/k), b.Min.Y+int(float64(y)/k)).RGBA()
			if a == 0 {
				continue
			}
			o := dst.PixOffset(at.X, at.Y)
			for i, s := range [3]uint32{r, g, bl} {
				dst.Pix[o+i] = byte((s + uint32(dst.Pix[o+i])*257*(0xffff-a)/0xffff) >> 8)
			}
		}
	}
}

// toRGBA copies a BGRA frame into dst as RGBA, without its rows' padding.
func toRGBA(dst *image.RGBA, f *desk.Frame) {
	n := f.Width * f.Height * 4
	if cap(dst.Pix) < n {
		dst.Pix = make([]byte, n)
	}
	dst.Pix, dst.Stride, dst.Rect = dst.Pix[:n], f.Width*4, image.Rect(0, 0, f.Width, f.Height)
	for y := 0; y < f.Height; y++ {
		src := f.Data[y*f.Stride : y*f.Stride+f.Width*4]
		row := dst.Pix[y*dst.Stride : (y+1)*dst.Stride]
		for x := 0; x < len(row); x += 4 {
			row[x], row[x+1], row[x+2], row[x+3] = src[x+2], src[x+1], src[x], 0xff
		}
	}
}

// join adds a viewer to the display's cast, starting the capture for the first.
func (s *service) join(sc *screen, display uint32, req *inabav1.DesktopCaptureStart) (*cast, error) {
	d, err := sc.desktop()
	if err != nil {
		return nil, err
	}
	width := 0
	if req.CursorApart {
		width = s.displayWidth(sc, d, display)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := sc.casts[display]; c != nil {
		c.mu.Lock()
		c.viewers++
		if !req.CursorApart {
			c.drawers++
			c.again()
		}
		c.mu.Unlock()
		return c, nil
	}
	ctx, stop := context.WithCancel(sc.life)
	c := &cast{display: display, stop: stop, viewers: 1, apart: req.CursorApart, displayWidth: width, wake: make(chan struct{}, 1), fresh: make(chan struct{}), done: make(chan struct{})}
	sc.casts[display] = c
	go c.encode(ctx)
	go func() {
		// A provider that waited on the person at the machine (the portal's) has its permissions told afresh once the
		// first frame comes, and once it fails, so every client's hint follows without asking again.
		var first sync.Once
		err := d.Capture(ctx, req, func(f *desk.Frame) {
			first.Do(func() {
				s.mu.Lock()
				granted := sc.state.Permissions.GetCapture() == inabav1.DesktopPermission_DESKTOP_PERMISSION_GRANTED
				s.mu.Unlock()
				if !granted {
					go s.describe(sc.life, sc)
				}
			})
			c.take(f)
		})
		if err != nil && ctx.Err() == nil {
			go s.describe(sc.life, sc)
		}
		c.mu.Lock()
		c.err = err
		c.mu.Unlock()
		close(c.done)
		// A capture that ended by itself is not one to join.
		s.mu.Lock()
		if sc.casts[display] == c {
			delete(sc.casts, display)
		}
		s.mu.Unlock()
		stop()
	}()
	return c, nil
}

// displayWidth is a display's width in pixels, as the screen's state says or else as the provider does; 0 if neither.
func (s *service) displayWidth(sc *screen, d desk.Desktop, display uint32) int {
	s.mu.Lock()
	known := sc.state.Displays
	s.mu.Unlock()
	if len(known) == 0 {
		ctx, cancel := context.WithTimeout(sc.life, describeTimeout)
		known, _ = d.Displays(ctx)
		cancel()
	}
	for _, it := range known {
		if it.Id == display {
			return int(it.Width)
		}
	}
	return 0
}

// leave takes a viewer off the cast, apart saying whether it asked for the pointer apart; the last one ends the capture.
func (s *service) leave(sc *screen, c *cast, apart bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.mu.Lock()
	c.viewers--
	if !apart {
		c.drawers--
	}
	last := c.viewers <= 0
	c.mu.Unlock()
	if last {
		if sc.casts[c.display] == c {
			delete(sc.casts, c.display)
		}
		c.stop()
	}
}

func limit(n uint32, fallback, most uint32) uint32 {
	if n == 0 {
		n = fallback
	}
	return min(n, most)
}

// heartbeat is how often a viewer hears from a stream that has nothing new to show.
var heartbeat = 5 * time.Second

// WatchDisplay sends a display's picture until the viewer leaves. Watching needs only to
// reach the host, as for a thread's browser and devices.
func (s *service) WatchDisplay(ctx context.Context, req *inabav1.DesktopCaptureStart, stream inabav1connect.DesktopServiceWatchDisplayServerStream) error {
	sc, err := s.screenFor(ctx, req.ThreadId)
	if err != nil {
		return err
	}
	s.share(ctx, sc)
	c, err := s.join(sc, req.DisplayId, &inabav1.DesktopCaptureStart{
		// The pointer apart as the first viewer asks; one who did not ask joining a capture that sends it apart gets
		// it drawn in here, into a picture of its own.
		DisplayId: req.DisplayId, ShowCursor: true, CursorApart: req.CursorApart,
		MaxDimension: limit(req.MaxDimension, defaultMaxDimension, maxMaxDimension), MaxFps: limit(req.MaxFps, defaultFPS, maxFPS),
	})
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
	}
	s.view(sc, 1)
	defer s.view(sc, -1)
	defer s.leave(sc, c, req.CursorApart)
	// The picture and the pointer sent last, and the serial of the pointer's image the viewer has.
	var sent, sentCursor, had uint64
	// A frame without a picture now and then, so a viewer can tell a still screen from a dead connection.
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	for {
		c.mu.Lock()
		frame, seq, fresh, w, h, cursor, cursorSeq := c.jpeg, c.seq, c.fresh, c.width, c.height, c.cursor, c.cursorSeq
		if c.apart && !req.CursorApart {
			frame, seq = c.drawn, c.drawnSeq
		}
		c.mu.Unlock()
		if !req.CursorApart {
			cursor, cursorSeq = nil, sentCursor
		}
		if seq != sent || cursorSeq != sentCursor {
			out := &inabav1.DesktopFrame{DisplayId: req.DisplayId}
			if seq != sent {
				out.Width, out.Height, out.Format, out.Data = uint32(w), uint32(h), inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_JPEG, frame
			}
			if cursorSeq != sentCursor {
				out.Cursor = pointerFor(cursor, had)
			}
			if err := stream.Send(out); err != nil {
				return err
			}
			sent, sentCursor = seq, cursorSeq
			if cursor != nil {
				had = cursor.Serial
			}
			continue
		}
		select {
		case <-fresh:
		case <-beat.C:
			if err := stream.Send(&inabav1.DesktopFrame{DisplayId: req.DisplayId}); err != nil {
				return err
			}
		case <-c.done:
			c.mu.Lock()
			err := c.err
			c.mu.Unlock()
			return err
		case <-ctx.Done():
			return nil
		}
	}
}
