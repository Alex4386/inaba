//go:build linux

package desktop

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// Keysyms and the order of input's steps, shared by the X11 and Wayland desktops.

// keysyms are named keys' keysyms.
var keysyms = map[string]uint32{
	"Enter": 0xff0d, "Return": 0xff0d, "Tab": 0xff09, "Space": 0x20, "Backspace": 0xff08, "Escape": 0xff1b,
	"Delete": 0xffff, "Insert": 0xff63, "ArrowLeft": 0xff51, "ArrowUp": 0xff52, "ArrowRight": 0xff53, "ArrowDown": 0xff54,
	"Home": 0xff50, "End": 0xff57, "PageUp": 0xff55, "PageDown": 0xff56,
	"F1": 0xffbe, "F2": 0xffbf, "F3": 0xffc0, "F4": 0xffc1, "F5": 0xffc2, "F6": 0xffc3,
	"F7": 0xffc4, "F8": 0xffc5, "F9": 0xffc6, "F10": 0xffc7, "F11": 0xffc8, "F12": 0xffc9,
	"Shift": 0xffe1, "Control": 0xffe3, "Alt": 0xffe9, "Meta": 0xffeb,
}

// The modifiers' keysyms: Shift_L, Control_L, Alt_L and Super_L.
const (
	symShift, symControl, symAlt, symSuper = 0xffe1, 0xffe3, 0xffe9, 0xffeb
)

func modifierSym(name string) (uint32, bool) {
	switch strings.ToLower(name) {
	case "shift":
		return symShift, true
	case "control", "ctrl":
		return symControl, true
	case "alt", "option":
		return symAlt, true
	case "meta", "command", "cmd", "super", "win":
		return symSuper, true
	}
	return 0, false
}

// keysym is the keysym of a character: Latin-1 as it is, the rest of Unicode above 0x1000000.
func keysym(r rune) uint32 {
	switch {
	case r == '\n':
		return 0xff0d
	case r == '\t':
		return 0xff09
	case r >= 0x20 && r <= 0x7e, r >= 0xa0 && r <= 0xff:
		return uint32(r)
	}
	return 0x01000000 | uint32(r)
}

// keyOf is the keysym of a DesktopKey's key: a named one, or a character.
func keyOf(key string) (uint32, error) {
	if sym, ok := keysyms[key]; ok {
		return sym, nil
	}
	if r := []rune(key); len(r) == 1 {
		return keysym(r[0]), nil
	}
	return 0, fmt.Errorf("no key %s", key)
}

// driver is what a desktop does for input, one step at a time; drive puts the steps in order.
type driver interface {
	// move puts the pointer at a place on a display, in its pixels.
	move(display uint32, x, y float64) error
	button(b inabav1.DesktopButton, down bool) error
	// wheel turns the wheel by lines: down and right are positive.
	wheel(dx, dy int) error
	// hold presses the named modifiers, and gives what lets them go again.
	hold(mods []string) (func() error, error)
	// tap presses, releases or both the key that gives sym, with mods held.
	tap(sym uint32, mods []string, action inabav1.DesktopKey_Action) error
	// text types keysyms, one after the other.
	text(syms []uint32) error
	// flush waits until what was sent is in.
	flush() error
}

// drive does one input on a desktop.
func drive(d driver, in *inabav1.DesktopInput) error {
	display := in.DisplayId
	switch e := in.Event.(type) {
	case *inabav1.DesktopInput_Move:
		return d.move(display, e.Move.X, e.Move.Y)
	case *inabav1.DesktopInput_Click:
		c := e.Click
		switch c.Action {
		case inabav1.DesktopKey_ACTION_DOWN, inabav1.DesktopKey_ACTION_UP:
			return d.button(c.Button, c.Action == inabav1.DesktopKey_ACTION_DOWN)
		}
		if err := d.move(display, c.X, c.Y); err != nil {
			return err
		}
		release, err := d.hold(c.Modifiers)
		if err != nil {
			return err
		}
		for range max(1, c.Count) {
			if err := errors.Join(d.button(c.Button, true), d.button(c.Button, false)); err != nil {
				return err
			}
		}
		return release()
	case *inabav1.DesktopInput_Drag:
		g := e.Drag
		if err := d.move(display, g.FromX, g.FromY); err != nil {
			return err
		}
		if err := d.button(g.Button, true); err != nil {
			return err
		}
		// In steps, so what is dragged follows the way.
		for k := 1; k <= 10; k++ {
			t := float64(k) / 10
			_ = d.move(display, g.FromX+(g.ToX-g.FromX)*t, g.FromY+(g.ToY-g.FromY)*t)
			_ = d.flush()
			time.Sleep(8 * time.Millisecond)
		}
		return d.button(g.Button, false)
	case *inabav1.DesktopInput_Key:
		sym, err := keyOf(e.Key.Key)
		if err != nil {
			return err
		}
		return d.tap(sym, e.Key.Modifiers, e.Key.Action)
	case *inabav1.DesktopInput_Type:
		var syms []uint32
		for _, r := range e.Type.Text {
			if r != '\r' {
				syms = append(syms, keysym(r))
			}
		}
		return d.text(syms)
	case *inabav1.DesktopInput_Scroll:
		s := e.Scroll
		if err := d.move(display, s.X, s.Y); err != nil {
			return err
		}
		return d.wheel(int(math.Round(s.Dx)), int(math.Round(s.Dy)))
	}
	return errors.New("no input given")
}
