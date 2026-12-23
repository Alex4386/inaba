package ptyterm

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
)

// asks are the sequences a terminal emulator answers by itself, as if typed: what it is, where the
// cursor is, which colours, modes, size or settings it has.
const asks = `\x1b\](?:4|5|1[0-9]|52);[^\x07\x1b]*\?(?:\x07|\x1b\\)` + // colours, the clipboard
	`|\x1b\[[>=]?[0-9]*c|\x1bZ` + // device attributes
	`|\x1b\[\??[0-9;]*n` + // status, the cursor's place
	`|\x1b\[\??[0-9;]*\$p` + // modes
	`|\x1b\[\?u` + // kitty's keyboard flags
	`|\x1b\[>[0-9]*q` + // its version
	`|\x1b\[(?:1[13-9]|2[01])(?:;[0-9]*)*t` + // the window
	`|\x1b\[\?[0-9;]*S` + // graphics
	`|\x1b\[[01]?x` + // parameters
	`|\x1bP[$+]q[^\x1b]*\x1b\\` // settings, termcap

// reports turn on and off what an emulator sends unasked: the mouse and the focus.
const reports = `\x1b\[\?((?:9|100[0-6]|101[56])(?:;(?:9|100[0-6]|101[56]))*)([hl])`

// reset is a full reset, which turns every report off.
const reset = `\x1bc`

var replayed = regexp.MustCompile(asks + `|` + reports + `|(` + reset + `)`)

// The modes that say which mouse events are sent: one at a time, and turning any off turns the mouse off.
var mouse = []string{"9", "1000", "1002", "1003"}

// replay is output a viewer was already sent, as another is to draw it: without the questions, whose
// answers would reach whatever runs now as typing, and with the reports left on only at its end, so
// a mouse moved over it meanwhile is not told to a program that has gone.
func replay(data []byte) []byte {
	var on []string
	out := replayed.ReplaceAllFunc(data, func(seq []byte) []byte {
		if string(seq) == "\x1bc" {
			on = nil
			return seq
		}
		m := replayed.FindSubmatch(seq)
		if len(m[1]) == 0 {
			return nil
		}
		for _, mode := range strings.Split(string(m[1]), ";") {
			isMouse := slices.Contains(mouse, mode)
			on = slices.DeleteFunc(on, func(o string) bool { return o == mode || isMouse && slices.Contains(mouse, o) })
			if m[2][0] == 'h' {
				on = append(on, mode)
			}
		}
		return nil
	})
	if len(on) > 0 {
		out = append(bytes.Clone(out), "\x1b[?"+strings.Join(on, ";")+"h"...)
	}
	return out
}
