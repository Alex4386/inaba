package desktop

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"strconv"
	"sync"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	desk "github.com/Alex4386/inaba/internal/desktop"
)

const (
	// What a viewer gets when it does not say: enough to read text, light enough to encode.
	defaultMaxDimension, defaultFPS = 1920, 30
	// The most a viewer may ask for.
	maxMaxDimension, maxFPS = 8192, 60
	jpegQuality             = 70
	boundary                = "inabaframe"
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
	if c.busy || f.Format != inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA || f.Width <= 0 || f.Height <= 0 || f.Stride < f.Width*4 || len(f.Data) < f.Stride*(f.Height-1)+f.Width*4 {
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

// encode turns the waiting frames into JPEG until ctx ends.
func (c *cast) encode(ctx context.Context) {
	var rgba image.RGBA
	var out bytes.Buffer
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
		}
		// busy keeps take off raw meanwhile.
		f := &c.raw
		began := time.Now()
		toRGBA(&rgba, f)
		out.Reset()
		err := jpeg.Encode(&out, &rgba, &jpeg.Options{Quality: jpegQuality})
		c.mu.Lock()
		c.busy = false
		if err == nil {
			c.jpeg = append([]byte(nil), out.Bytes()...)
			c.seq++
			c.framesOut++
			c.width, c.height = f.Width, f.Height
			c.encodeMS = float64(time.Since(began).Microseconds()) / 1000
			close(c.fresh)
			c.fresh = make(chan struct{})
		}
		c.mu.Unlock()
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
func (s *service) join(display uint32, req *inabav1.DesktopCaptureStart) (*cast, error) {
	d, err := desk.Current()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.casts[display]; c != nil {
		c.mu.Lock()
		c.viewers++
		c.mu.Unlock()
		return c, nil
	}
	ctx, stop := context.WithCancel(s.life)
	c := &cast{display: display, stop: stop, viewers: 1, wake: make(chan struct{}, 1), fresh: make(chan struct{}), done: make(chan struct{})}
	s.casts[display] = c
	go c.encode(ctx)
	go func() {
		err := d.Capture(ctx, req, c.take)
		c.mu.Lock()
		c.err = err
		c.mu.Unlock()
		close(c.done)
		// A capture that ended by itself is not one to join.
		s.mu.Lock()
		if s.casts[display] == c {
			delete(s.casts, display)
		}
		s.mu.Unlock()
		stop()
	}()
	return c, nil
}

// leave takes a viewer off the cast; the last one ends the capture.
func (s *service) leave(c *cast) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.mu.Lock()
	c.viewers--
	last := c.viewers <= 0
	c.mu.Unlock()
	if last {
		if s.casts[c.display] == c {
			delete(s.casts, c.display)
		}
		c.stop()
	}
}

func limit(q string, fallback, most int) uint32 {
	n, err := strconv.Atoi(q)
	if err != nil || n <= 0 {
		n = fallback
	}
	return uint32(min(n, most))
}

// serveStream sends a display's picture as MJPEG until the viewer leaves. Watching needs
// only to reach the host, as for a thread's browser and devices.
func (s *service) serveStream(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	// The first viewer's size and rate are the cast's; a later one watches what is there.
	c, err := s.join(uint32(id), &inabav1.DesktopCaptureStart{
		DisplayId: uint32(id), ShowCursor: true,
		MaxDimension: limit(q.Get("max"), defaultMaxDimension, maxMaxDimension), MaxFps: limit(q.Get("fps"), defaultFPS, maxFPS),
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	s.view(1)
	defer s.view(-1)
	defer s.leave(c)
	h := w.Header()
	h.Set("Content-Type", "multipart/x-mixed-replace; boundary="+boundary)
	h.Set("Cache-Control", "no-store, no-transform")
	h.Set("X-Content-Type-Options", "nosniff")
	flush := http.NewResponseController(w)
	var sent uint64
	for {
		c.mu.Lock()
		frame, seq, fresh := c.jpeg, c.seq, c.fresh
		c.mu.Unlock()
		if seq != sent {
			sent = seq
			if _, err := fmt.Fprintf(w, "--%s\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", boundary, len(frame)); err != nil {
				return
			}
			if _, err := w.Write(frame); err != nil {
				return
			}
			if _, err := w.Write([]byte("\r\n")); err != nil || flush.Flush() != nil {
				return
			}
			continue
		}
		select {
		case <-fresh:
		case <-c.done:
			return
		case <-r.Context().Done():
			return
		}
	}
}
