//go:build linux

package desktop

import (
	"fmt"
	"slices"
	"strings"
)

// xkbKeymap is a Wayland virtual keyboard's own keyboard: a key for each keysym it has typed, so any character is typed
// without the layout of the person's keyboard (as wtype does), the four modifiers first.
type xkbKeymap struct {
	syms []uint32
}

// xkbKeys is how many keys the keymap holds before it starts over: X programs (through XWayland) take keycodes up to
// 255, and a keymap sent again each few characters would be sent again mid-text.
const xkbKeys = 200

// The modifiers' masks, the X ones: Shift, Control, Mod1 (Alt) and Mod4 (Super), each the key at that index.
var xkbModifiers = []struct {
	sym  uint32
	name string
	mask uint32
}{{symShift, "Shift", 1}, {symControl, "Control", 4}, {symAlt, "Mod1", 8}, {symSuper, "Mod4", 64}}

func newXKBKeymap() *xkbKeymap {
	k := &xkbKeymap{}
	for _, m := range xkbModifiers {
		k.syms = append(k.syms, m.sym)
	}
	return k
}

// code is the evdev keycode of the key that gives sym.
func (k *xkbKeymap) code(sym uint32) (uint32, bool) {
	i := slices.Index(k.syms, sym)
	return uint32(i + 1), i >= 0
}

// fits says whether syms can all be had without starting over.
func (k *xkbKeymap) fits(syms []uint32) bool {
	n := len(k.syms)
	for i, s := range syms {
		if !slices.Contains(k.syms, s) && !slices.Contains(syms[:i], s) {
			n++
		}
	}
	return n <= xkbKeys
}

// add gives keys to syms, and says whether the keymap changed and must be sent again. Keys past the limit start it
// over, with only the modifiers and syms.
func (k *xkbKeymap) add(syms []uint32) bool {
	if !k.fits(syms) {
		k.syms = newXKBKeymap().syms
	}
	changed := false
	for _, s := range syms {
		if !slices.Contains(k.syms, s) {
			k.syms, changed = append(k.syms, s), true
		}
	}
	return changed
}

// text is the keymap in XKB's text format, as a virtual keyboard sends it. Keysyms are written as numbers, which
// xkbcommon takes for any keysym, so no table of their names is needed.
func (k *xkbKeymap) text() string {
	var b strings.Builder
	b.WriteString("xkb_keymap {\nxkb_keycodes \"inaba\" {\nminimum = 8;\nmaximum = 255;\n")
	for i := range k.syms {
		fmt.Fprintf(&b, "<K%d> = %d;\n", i, i+9)
	}
	b.WriteString("};\nxkb_types \"inaba\" { include \"complete\" };\nxkb_compat \"inaba\" { include \"complete\" };\nxkb_symbols \"inaba\" {\n")
	for i, s := range k.syms {
		fmt.Fprintf(&b, "key <K%d> {[ %#x ]};\n", i, s)
	}
	for i, m := range xkbModifiers {
		fmt.Fprintf(&b, "modifier_map %s { <K%d> };\n", m.name, i)
	}
	b.WriteString("};\n};\n")
	return b.String()
}
