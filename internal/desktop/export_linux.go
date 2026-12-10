//go:build linux

package desktop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// What a desktop outside this package shares with the X11 and Wayland ones here: the portal's, which
// inaba-desktop-helper serves (internal/desktop/portal).

// Driver is a desktop's input by keysyms, one step at a time, which Drive puts in order.
type Driver interface {
	// Move puts the pointer at a place on a display, in its pixels.
	Move(display uint32, x, y float64) error
	Button(b inabav1.DesktopButton, down bool) error
	// Wheel turns the wheel by lines: down and right are positive.
	Wheel(dx, dy int) error
	// Key presses or lets go of the key that gives sym.
	Key(sym uint32, down bool) error
}

// Drive does one input with d, as the X11 and Wayland desktops do theirs.
func Drive(d Driver, in *inabav1.DesktopInput) error { return drive(keyed{d}, in) }

// keyed is a Driver as drive takes it: modifiers, taps and text made of keys.
type keyed struct{ Driver }

func (k keyed) move(display uint32, x, y float64) error         { return k.Move(display, x, y) }
func (k keyed) button(b inabav1.DesktopButton, down bool) error { return k.Button(b, down) }
func (k keyed) wheel(dx, dy int) error                          { return k.Wheel(dx, dy) }
func (k keyed) flush() error                                    { return nil }

func (k keyed) hold(mods []string) (func() error, error) {
	var held []uint32
	for _, n := range mods {
		if sym, ok := modifierSym(n); ok && !slices.Contains(held, sym) {
			if err := k.Key(sym, true); err != nil {
				return nil, err
			}
			held = append(held, sym)
		}
	}
	return func() error {
		var errs []error
		for _, sym := range slices.Backward(held) {
			errs = append(errs, k.Key(sym, false))
		}
		return errors.Join(errs...)
	}, nil
}

func (k keyed) tap(sym uint32, mods []string, action inabav1.DesktopKey_Action) error {
	release, err := k.hold(mods)
	if err != nil {
		return err
	}
	if action != inabav1.DesktopKey_ACTION_UP {
		if err := k.Key(sym, true); err != nil {
			return errors.Join(err, release())
		}
	}
	if action != inabav1.DesktopKey_ACTION_DOWN {
		return errors.Join(k.Key(sym, false), release())
	}
	return nil
}

func (k keyed) text(syms []uint32) error {
	for _, sym := range syms {
		if err := errors.Join(k.Key(sym, true), k.Key(sym, false)); err != nil {
			return err
		}
	}
	return nil
}

// Output is one of a Wayland session's displays as its wl_output and xdg-output tell, which any program of the session
// may read without asking anyone.
type Output struct {
	*inabav1.DesktopDisplay
	// Connector is the output's name (wl_output's name, as eDP-1), which GNOME's own API names monitors by.
	Connector string
	// LX, LY, LW and LH are its place and size in the layout's points, which the portal names a stream's by.
	LX, LY, LW, LH int
}

// outputs is the session's connection for Outputs, apart from the host's own provider.
var outputs wayland

// Outputs are the Wayland session's displays, first first; their ids are the compositor's names for them, the same
// as the Wayland desktop's.
func Outputs(ctx context.Context) ([]Output, error) {
	s, err := outputs.open(ctx)
	if err != nil {
		return nil, err
	}
	// The outputs come and go as events: a round trip takes those sent meanwhile.
	if err := s.c.Roundtrip(ctx); err != nil {
		outputs.drop(s)
		return nil, err
	}
	return outputsOf(s), nil
}

// outputsOf are the session's outputs as displays.
func outputsOf(s *wlSession) []Output {
	var out []Output
	for i, o := range s.displays() {
		wd, ht := o.size()
		k := o.scale()
		out = append(out, Output{
			DesktopDisplay: &inabav1.DesktopDisplay{Id: o.name, Name: cmp.Or(o.label, o.model, fmt.Sprintf("Display %d", i+1)),
				Width: uint32(wd), Height: uint32(ht), Scale: k, X: int32(math.Round(float64(o.lx) * k)), Y: int32(math.Round(float64(o.ly) * k)),
				Primary: i == 0},
			Connector: o.label, LX: int(o.lx), LY: int(o.ly), LW: int(o.lw), LH: int(o.lh),
		})
	}
	return out
}

// Portal is whether the user's session is a Wayland one that shares its screen only through its portal (GNOME, KDE,
// COSMIC): inaba-desktop-helper serves it then. false with no Wayland session, or one the host drives itself.
func Portal(ctx context.Context) bool {
	s, err := outputs.open(ctx)
	return err == nil && !s.direct()
}

// EvdevButton is a button's evdev code, as Wayland and the portal take it.
func EvdevButton(b inabav1.DesktopButton) uint32 { return evdevButton(b) }

// Scaled is w by h with its long side at most limit, which zero leaves as it is.
func Scaled(w, h, limit int) (int, int) { return scaled(w, h, limit) }

// CursorImage is a pointer's image, w by h pixels of premultiplied BGRA, as DesktopCursor.image takes it: PNG.
func CursorImage(w, h int, bgra []byte) []byte { return cursorPNG(w, h, straightRGBA(bgra)) }
