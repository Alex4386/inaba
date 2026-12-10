//go:build linux

package desktop

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/desktop/wl"
)

// A Wayland output's picture: ext-image-copy-capture where the compositor has it, which sends the pointer apart, else
// wlr-screencopy, which can only draw it in. Either copies into shared memory inaba gives the compositor.
// shortcut: shared memory only, which costs the compositor a copy from the GPU; dma-buf would spare it, at the cost
// of a GPU of inaba's own.

// The wl_shm formats taken: in memory, B G R A (or X), or R G B A.
const (
	shmARGB8888 = 0
	shmXRGB8888 = 1
	shmABGR8888 = 0x34324241
	shmXBGR8888 = 0x34324258
)

func shmTaken(f uint32) bool {
	return f == shmARGB8888 || f == shmXRGB8888 || f == shmABGR8888 || f == shmXBGR8888
}

// shmBuffer is a wl_buffer in memory shared with the compositor.
type shmBuffer struct {
	id                   uint32
	data                 []byte
	w, h, stride, format int
}

func (s *wlSession) newBuffer(w, h, stride int, format uint32) (*shmBuffer, error) {
	size := stride * h
	if w <= 0 || h <= 0 || stride < w*4 {
		return nil, fmt.Errorf("a %dx%d buffer of stride %d", w, h, stride)
	}
	fd, err := unix.MemfdCreate("inaba-desktop", unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		return nil, err
	}
	data, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	pool, err := s.c.Create(nil, s.shm, 0, wl.NewObject, wl.FD(fd), int32(size))
	var id uint32
	if err == nil {
		id, err = s.c.Create(nil, pool, 0, wl.NewObject, int32(0), int32(w), int32(h), int32(stride), format)
		err = errors.Join(err, s.c.Send(pool, 1))
	}
	if err != nil {
		unix.Munmap(data)
		return nil, err
	}
	return &shmBuffer{id: id, data: data, w: w, h: h, stride: stride, format: int(format)}, nil
}

func (s *wlSession) freeBuffer(b *shmBuffer) {
	if b != nil {
		s.c.Send(b.id, 0)
		unix.Munmap(b.data)
	}
}

// shot is a copied picture as the compositor gave it: in the output's own orientation, transform turning it as shown.
type shot struct {
	b         *shmBuffer
	transform int32
	yInvert   bool
}

// grabber copies an output's picture again and again.
type grabber interface {
	// next waits for the picture to change (a first one comes at once) and copies it.
	next(ctx context.Context) (shot, error)
	close()
}

// signal wakes whoever waits on a protocol object's events.
type signal chan struct{}

func newSignal() signal { return make(signal, 1) }
func (s signal) wake() {
	select {
	case s <- struct{}{}:
	default:
	}
}

// wait waits for sig, the connection's end or ctx's.
func (s *wlSession) wait(ctx context.Context, sig signal) error {
	select {
	case <-sig:
		return nil
	case <-s.c.Done():
		return s.c.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// screencopy is a wlr-screencopy grabber: a frame object a picture, the pointer drawn in or not.
type screencopy struct {
	s      *wlSession
	o      *wlOutput
	cursor bool
	// damage waits for the picture to change before copying, after the first.
	damage, copied bool
	b              *shmBuffer
}

func (g *screencopy) next(ctx context.Context) (shot, error) {
	s := g.s
	sig := newSignal()
	var mu sync.Mutex
	var format, w, h, stride uint32
	var flags uint32
	var bufferDone, ready, failed bool
	overlay := int32(0)
	if g.cursor {
		overlay = 1
	}
	frame, err := s.c.Create(func(op uint16, e *wl.Event) {
		mu.Lock()
		defer mu.Unlock()
		switch op {
		case 0: // buffer
			f, fw, fh, fs := e.Uint(), e.Uint(), e.Uint(), e.Uint()
			if shmTaken(f) {
				format, w, h, stride = f, fw, fh, fs
			}
			if s.screencopyVersion < 3 {
				bufferDone = true
			}
		case 1:
			flags = e.Uint()
		case 2:
			ready = true
		case 3:
			failed = true
		case 6:
			bufferDone = true
		default:
			return
		}
		sig.wake()
	}, s.screencopy, 0, wl.NewObject, overlay, g.o.id)
	if err != nil {
		return shot{}, err
	}
	defer s.c.Send(frame, 1)
	for {
		mu.Lock()
		done, bad := bufferDone, failed
		mu.Unlock()
		if bad {
			return shot{}, errors.New("the compositor would not copy the screen")
		}
		if done {
			break
		}
		if err := s.wait(ctx, sig); err != nil {
			return shot{}, err
		}
	}
	mu.Lock()
	f, fw, fh, fs := format, int(w), int(h), int(stride)
	mu.Unlock()
	if fw == 0 {
		return shot{}, errors.New("the compositor offers the screen in no format inaba reads (it wants 32-bit RGB)")
	}
	if g.b == nil || g.b.w != fw || g.b.h != fh || g.b.stride != fs || g.b.format != int(f) {
		s.freeBuffer(g.b)
		var err error
		if g.b, err = s.newBuffer(fw, fh, fs, f); err != nil {
			return shot{}, err
		}
	}
	op := uint16(0)
	if g.damage && g.copied && s.screencopyVersion >= 2 {
		op = 2 // copy_with_damage, which waits for the picture to change
	}
	if err := s.c.Send(frame, op, g.b.id); err != nil {
		return shot{}, err
	}
	for {
		mu.Lock()
		ok, bad := ready, failed
		mu.Unlock()
		if bad {
			return shot{}, errors.New("the compositor could not copy the screen")
		}
		if ok {
			break
		}
		if err := s.wait(ctx, sig); err != nil {
			return shot{}, err
		}
	}
	g.copied = true
	mu.Lock()
	defer mu.Unlock()
	return shot{b: g.b, transform: g.o.transform, yInvert: flags&1 != 0}, nil
}

func (g *screencopy) close() { g.s.freeBuffer(g.b) }

// copySession is an ext-image-copy-capture session: of an output's picture, or of its pointer's.
type copySession struct {
	s  *wlSession
	id uint32

	sig     signal
	mu      sync.Mutex
	w, h    int
	formats []uint32
	// known is set once the compositor said what buffers it takes; stopped once it ends the session.
	known, stopped bool
	b              *shmBuffer
}

func (cs *copySession) event(op uint16, e *wl.Event) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	switch op {
	case 0: // buffer_size
		cs.w, cs.h, cs.formats = int(e.Uint()), int(e.Uint()), nil
	case 1: // shm_format
		cs.formats = append(cs.formats, e.Uint())
	case 4: // done
		cs.known = true
	case 5: // stopped
		cs.stopped = true
	default:
		return
	}
	cs.sig.wake()
}

// errStopped is a capture the compositor ended: its output is gone.
var errStopped = errors.New("the compositor stopped copying the display: it is gone")

// next waits for the picture to change (a first one comes at once) and copies it into the session's buffer. An empty
// shot is a session with nothing to copy (a pointer hidden).
func (cs *copySession) next(ctx context.Context) (shot, error) {
	s := cs.s
	for {
		cs.mu.Lock()
		known, stopped, w, h := cs.known, cs.stopped, cs.w, cs.h
		var format uint32
		taken := false
		for _, f := range cs.formats {
			if shmTaken(f) {
				format, taken = f, true
				break
			}
		}
		cs.mu.Unlock()
		if stopped {
			return shot{}, errStopped
		}
		if !known {
			if err := s.wait(ctx, cs.sig); err != nil {
				return shot{}, err
			}
			continue
		}
		if !taken {
			return shot{}, errors.New("the compositor offers the screen in no format inaba reads (it wants 32-bit RGB)")
		}
		if w == 0 || h == 0 {
			if err := s.wait(ctx, cs.sig); err != nil {
				return shot{}, err
			}
			continue
		}
		if cs.b == nil || cs.b.w != w || cs.b.h != h || cs.b.format != int(format) {
			s.freeBuffer(cs.b)
			var err error
			if cs.b, err = s.newBuffer(w, h, w*4, format); err != nil {
				return shot{}, err
			}
		}
		sig := newSignal()
		var mu sync.Mutex
		var transform int32
		reason := -1
		ready := false
		frame, err := s.c.Create(func(op uint16, e *wl.Event) {
			mu.Lock()
			defer mu.Unlock()
			switch op {
			case 0:
				transform = int32(e.Uint())
			case 3:
				ready = true
			case 4:
				reason = int(e.Uint())
			default:
				return
			}
			sig.wake()
		}, cs.id, 0, wl.NewObject)
		err = errors.Join(err, s.c.Send(frame, 1, cs.b.id), s.c.Send(frame, 2, int32(0), int32(0), int32(w), int32(h)), s.c.Send(frame, 3))
		for err == nil {
			mu.Lock()
			done := ready || reason >= 0
			mu.Unlock()
			if done {
				break
			}
			err = s.wait(ctx, sig)
		}
		s.c.Send(frame, 0)
		if err != nil {
			return shot{}, err
		}
		mu.Lock()
		ok, why, t := ready, reason, transform
		mu.Unlock()
		switch {
		case ok:
			return shot{b: cs.b, transform: t}, nil
		case why == 1:
			// The buffer no longer fits (the display was resized): one made to the new size is tried.
			continue
		case why == 2:
			return shot{}, errStopped
		}
		return shot{}, errors.New("the compositor could not copy the screen")
	}
}

func (cs *copySession) close() {
	cs.s.c.Send(cs.id, 1)
	cs.s.freeBuffer(cs.b)
}

// extGrabber is an ext-image-copy-capture grabber of an output.
type extGrabber struct {
	*copySession
	source uint32
}

func (s *wlSession) extGrab(o *wlOutput, cursor bool) *extGrabber {
	source, _ := s.c.Create(nil, s.source, 0, wl.NewObject, o.id)
	cs := &copySession{s: s, sig: newSignal()}
	options := uint32(0)
	if cursor {
		options = 1 // paint_cursors
	}
	cs.id, _ = s.c.Create(cs.event, s.copy, 0, wl.NewObject, source, options)
	return &extGrabber{cs, source}
}

func (g *extGrabber) close() {
	g.copySession.close()
	g.s.c.Send(g.source, 0)
}

// grabber copies o's picture: through ext-image-copy-capture where there is, else wlr-screencopy.
func (s *wlSession) grabber(o *wlOutput, cursor, damage bool) grabber {
	if s.source != 0 && s.copy != 0 {
		return s.extGrab(o, cursor)
	}
	return &screencopy{s: s, o: o, cursor: cursor, damage: damage}
}

func (w *wayland) Screenshot(ctx context.Context, req *inabav1.DesktopScreenshot) (*Frame, error) {
	s, err := w.directly(ctx)
	if err != nil {
		return nil, err
	}
	o, err := s.find(req.DisplayId)
	if err != nil {
		return nil, err
	}
	g := s.grabber(o, true, false)
	defer g.close()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sh, err := g.next(ctx)
	if err != nil {
		return nil, captureFailed(err)
	}
	return sh.frame(o.name, int(req.MaxDimension)), nil
}

// captureFailed is the error of a capture that failed before its first picture, with what may be the cause.
func captureFailed(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errStopped) {
		return err
	}
	exe, _ := os.Executable()
	return fmt.Errorf("%w (a compositor that asks programs for permission, as Hyprland does with ecosystem.enforce_permissions, may have refused or be asking at the machine: allow %s to copy the screen in its permission rules)", err, exe)
}

// frame is the shot as shown, turned and flipped as its output is, in BGRA at most limit pixels on its long side.
func (sh shot) frame(display uint32, limit int) *Frame {
	data, w, h := orient(sh.b.data, sh.b.w, sh.b.h, sh.b.stride, uint32(sh.b.format), sh.transform, sh.yInvert)
	if dw, dh := scaled(w, h, limit); dw != w || dh != h {
		data, w, h = Resize(data, w, h, dw, dh), dw, dh
	}
	return &Frame{DisplayID: display, Width: w, Height: h, Stride: w * 4, Format: inabav1.DesktopPixelFormat_DESKTOP_PIXEL_FORMAT_BGRA,
		Data: data, TimestampNS: uint64(time.Now().UnixNano())}
}

// orient copies a w by h picture of 4-byte pixels in format, rows stride apart, into packed BGRA as it is shown: turned
// by transform (wl_output.transform's: 90 is a quarter counter-clockwise, flipped ones mirrored left to right first)
// and, yInvert, upside down to begin with.
func orient(src []byte, w, h, stride int, format uint32, transform int32, yInvert bool) ([]byte, int, int) {
	dw, dh := w, h
	if transform&1 == 1 {
		dw, dh = h, w
	}
	dst := make([]byte, dw*dh*4)
	rgb := format == shmABGR8888 || format == shmXBGR8888
	if transform == 0 {
		// Not turned, the common case: row by row, a fourth of the time the walk below takes.
		for y := range h {
			sy := y
			if yInvert {
				sy = h - 1 - y
			}
			d := dst[y*w*4 : (y+1)*w*4]
			copy(d, src[sy*stride:sy*stride+w*4])
			if rgb {
				for i := 0; i < len(d); i += 4 {
					d[i], d[i+2] = d[i+2], d[i]
				}
			}
		}
		return dst, dw, dh
	}
	for y := range dh {
		for x := range dw {
			// The buffer's pixel shown at (x, y): the turn undone, then the mirror.
			var sx, sy int
			switch transform & 3 {
			case 0:
				sx, sy = x, y
			case 1:
				sx, sy = y, dw-1-x
			case 2:
				sx, sy = dw-1-x, dh-1-y
			case 3:
				sx, sy = dh-1-y, x
			}
			if transform&4 != 0 {
				sx = w - 1 - sx
			}
			if yInvert {
				sy = h - 1 - sy
			}
			s, d := src[sy*stride+sx*4:sy*stride+sx*4+4], dst[(y*dw+x)*4:(y*dw+x)*4+4]
			if rgb {
				d[0], d[1], d[2], d[3] = s[2], s[1], s[0], s[3]
			} else {
				copy(d, s)
			}
		}
	}
	return dst, dw, dh
}

// pointerWatch follows an output's pointer through an ext-image-copy-capture cursor session: where it is, and its
// picture, sent as Frame.Cursor.
type pointerWatch struct {
	s       *wlSession
	display uint32
	session uint32
	images  *copySession
	// moved wakes the sender when the pointer moved or changed.
	moved signal

	mu   sync.Mutex
	in   bool
	x, y int32
	// hotX, hotY is the hotspot the compositor said last; that of the image copied, imageHotX, imageHotY.
	hotX, hotY           int32
	imageHotX, imageHotY int32
	// serial counts the images, hash is the last one's, and sent is the serial a frame last carried the image of.
	serial, hash, sent uint64
	png                []byte
}

// watchPointer starts following the pointer of source, o's; the seat's pointer is had first, so it is not one
// without a pointer (a seat gets one with its first, here a virtual one if no mouse is there).
func (w *wayland) watchPointer(s *wlSession, o *wlOutput, source uint32) (*pointerWatch, error) {
	w.keys.Lock()
	_, err := wlInput{s}.thePointer()
	if err == nil && s.wlPointer == 0 {
		s.wlPointer, err = s.c.Create(nil, s.seat, 0, wl.NewObject)
	}
	w.keys.Unlock()
	if err != nil {
		return nil, err
	}
	p := &pointerWatch{s: s, display: o.name, moved: newSignal()}
	p.session, _ = s.c.Create(p.event, s.copy, 1, wl.NewObject, source, s.wlPointer)
	p.images = &copySession{s: s, sig: newSignal()}
	p.images.id, _ = s.c.Create(p.images.event, p.session, 1, wl.NewObject)
	return p, nil
}

func (p *pointerWatch) event(op uint16, e *wl.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch op {
	case 0:
		p.in = true
	case 1:
		p.in = false
	case 2:
		p.x, p.y = e.Int(), e.Int()
		p.s.mu.Lock()
		p.s.cursors[p.display] = wlPoint{float64(p.x), float64(p.y)}
		p.s.mu.Unlock()
	case 3:
		p.hotX, p.hotY = e.Int(), e.Int()
	default:
		return
	}
	p.moved.wake()
}

// images copies the pointer's picture each time it changes, until ctx ends.
func (p *pointerWatch) follow(ctx context.Context) {
	for {
		sh, err := p.images.next(ctx)
		if err != nil {
			return
		}
		data, w, h := orient(sh.b.data, sh.b.w, sh.b.h, sh.b.stride, uint32(sh.b.format), sh.transform, false)
		f := fnv.New64a()
		f.Write(data)
		sum := f.Sum64()
		p.mu.Lock()
		hx, hy := p.hotX, p.hotY
		same := sum == p.hash
		p.mu.Unlock()
		if same {
			continue
		}
		rgba := straightRGBA(data)
		img := cursorPNG(w, h, rgba)
		p.mu.Lock()
		p.hash, p.serial, p.png, p.imageHotX, p.imageHotY = sum, p.serial+1, img, hx, hy
		p.mu.Unlock()
		p.moved.wake()
	}
}

// straightRGBA is premultiplied BGRA (as a Wayland buffer's alpha is) as straight-alpha RGBA, as PNG's is.
func straightRGBA(bgra []byte) []byte {
	out := make([]byte, len(bgra))
	for i := 0; i+3 < len(bgra); i += 4 {
		b, g, r, a := uint32(bgra[i]), uint32(bgra[i+1]), uint32(bgra[i+2]), uint32(bgra[i+3])
		if a > 0 {
			r, g, b = min(255, r*255/a), min(255, g*255/a), min(255, b*255/a)
		}
		out[i], out[i+1], out[i+2], out[i+3] = byte(r), byte(g), byte(b), byte(a)
	}
	return out
}

// cursor is the pointer as a frame carries it, its image only when its serial is not one sent before.
func (p *pointerWatch) cursor() *inabav1.DesktopCursor {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.serial == 0 {
		return nil
	}
	c := &inabav1.DesktopCursor{Serial: p.serial, HotX: uint32(max(0, p.imageHotX)), HotY: uint32(max(0, p.imageHotY)),
		X: float64(p.x), Y: float64(p.y), Visible: p.in}
	if p.serial != p.sent {
		c.Image, p.sent = p.png, p.serial
	}
	return c
}

func (p *pointerWatch) close() {
	p.images.close()
	p.s.c.Send(p.session, 0)
	p.s.mu.Lock()
	delete(p.s.cursors, p.display)
	p.s.mu.Unlock()
}

func (w *wayland) Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*Frame)) error {
	s, err := w.directly(ctx)
	if err != nil {
		return err
	}
	o, err := s.find(req.DisplayId)
	if err != nil {
		return err
	}
	fps := time.Duration(req.MaxFps)
	if fps == 0 {
		fps = 30
	}
	// The pointer is sent apart where the compositor has a cursor session; else it is drawn in, as a viewer that asked
	// for it apart and gets no Frame.Cursor shows the picture as it is.
	apart := req.CursorApart && s.source != 0 && s.copy != 0
	g := s.grabber(o, req.ShowCursor && !apart, true)
	defer g.close()
	var mu sync.Mutex
	send := func(f *Frame) {
		mu.Lock()
		defer mu.Unlock()
		sink(f)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var p *pointerWatch
	if apart {
		if p, err = w.watchPointer(s, o, g.(*extGrabber).source); err != nil {
			return err
		}
		defer p.close()
		go p.follow(ctx)
		go func() {
			// The pointer alone, each time it moves or changes, at most as often as frames.
			tick := time.NewTicker(time.Second / fps)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-p.moved:
				}
				if c := p.cursor(); c != nil {
					send(&Frame{DisplayID: o.name, Cursor: c})
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		}()
	}
	shown := false
	for {
		began := time.Now()
		sh, err := g.next(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			if !shown {
				return captureFailed(err)
			}
			return err
		}
		f := sh.frame(o.name, int(req.MaxDimension))
		if p != nil {
			f.Cursor = p.cursor()
		}
		send(f)
		shown = true
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second/fps - time.Since(began)):
		}
	}
}
