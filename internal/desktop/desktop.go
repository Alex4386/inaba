// Package desktop is the machine's own desktop as the host sees it: displays, their picture
// and input. What provides it differs by system (the macOS app the host is linked into,
// Windows' own APIs, an X11 or VNC display), and the host's desktop module knows only this.
package desktop

import (
	"context"
	"errors"
	"sync/atomic"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// ErrNone is the error of a host with no desktop registered.
var ErrNone = errors.New("this host has no desktop to show: it runs without one, or its app has not offered it")

// Frame is one picture of a display.
type Frame struct {
	DisplayID     uint32
	Width, Height int
	// Stride is the bytes to a row of a BGRA frame.
	Stride int
	Format inabav1.DesktopPixelFormat
	// Data may be the provider's own memory: it is good only until the call it came in
	// returns, so whoever keeps a frame copies it.
	Data        []byte
	TimestampNS uint64
	// Cursor is the pointer, for a capture asked for it apart (CursorApart); a frame may carry it alone, without Data,
	// when only the pointer moved. Its Image is set only with a serial new to the capture, and is not the provider's
	// memory: it may be kept.
	Cursor *inabav1.DesktopCursor
}

// Desktop is one machine's desktop. Every method may be called from any goroutine.
type Desktop interface {
	Displays(ctx context.Context) ([]*inabav1.DesktopDisplay, error)
	Permissions(ctx context.Context) (*inabav1.DesktopPermissions, error)
	// Screenshot is one frame of a display, encoded or not as the provider likes.
	Screenshot(ctx context.Context, req *inabav1.DesktopScreenshot) (*Frame, error)
	// Capture hands the display's frames to sink, one call at a time, until ctx ends or
	// capturing fails. One capture runs per display.
	Capture(ctx context.Context, req *inabav1.DesktopCaptureStart, sink func(*Frame)) error
	Input(ctx context.Context, in *inabav1.DesktopInput) error
}

// Pointer is a desktop that tells where the pointer is, in a display's pixels from its top left.
type Pointer interface {
	Pointer(ctx context.Context, display uint32) (x, y float64, err error)
}

// Sharer is a desktop shared only once a person asks for it: the system asks the person at the machine, which only a
// person's action in inaba may make it do, never an agent's.
type Sharer interface {
	Share(ctx context.Context) error
}

var current atomic.Pointer[Desktop]

// Register makes d the host's desktop; nil takes it away.
func Register(d Desktop) {
	if d == nil {
		current.Store(nil)
		return
	}
	current.Store(&d)
}

// Current is the host's desktop, or ErrNone.
func Current() (Desktop, error) {
	if d := current.Load(); d != nil {
		return *d, nil
	}
	return nil, ErrNone
}
