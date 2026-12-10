package termshare

import (
	"regexp"
	"strings"

	"github.com/hinshun/vt10x"
)

// Screen is what a terminal shows now, as text: its recent output replayed on an emulator
// of its size, each row with its trailing spaces cut and the blank rows after the last one
// with text or the cursor left out; and where the cursor is, from 0.
// shortcut: vt10x gives a wide (CJK) character one cell, so a row with one reads slightly
// shifted; an emulator that knows widths (charmbracelet/x/vt) would fix it.
func Screen(buf []byte, cols, rows int) (text string, curRow, curCol int) {
	if cols <= 0 || rows <= 0 {
		cols, rows = 80, 24
	}
	vt := vt10x.New(vt10x.WithSize(cols, rows))
	// The emulator is not ours, and output is anything a program printed: a sequence it
	// trips on costs the screen, not the host.
	func() {
		defer func() { _ = recover() }()
		_, _ = vt.Write(buf)
	}()
	vt.Lock()
	defer vt.Unlock()
	cur := vt.Cursor()
	lines := make([]string, rows)
	last := cur.Y
	for y := range rows {
		var b strings.Builder
		for x := range cols {
			c := vt.Cell(x, y).Char
			if c == 0 {
				c = ' '
			}
			b.WriteRune(c)
		}
		lines[y] = strings.TrimRight(b.String(), " ")
		if lines[y] != "" {
			last = max(last, y)
		}
	}
	return strings.Join(lines[:min(last+1, rows)], "\n"), cur.Y, cur.X
}

// escapes are the sequences that draw rather than print: OSC (titles, links), DCS and the
// like, CSI (colours, moves), and two-character ones.
var escapes = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)?|\x1b[P^_X][^\x1b]*(?:\x1b\\)?|\x1b\[[0-?]*[ -/]*[@-~]|\x1b[ -/]*[0-~]`)

// Plain is output as text, its escape sequences left out: the lines a program printed, in
// order, past whatever cleared the screen.
// shortcut: a carriage return keeps only what came after it on its line, where the terminal
// would overwrite only as much; right for progress bars, which rewrite the whole line.
func Plain(buf []byte) string {
	s := escapes.ReplaceAllString(string(buf), "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if j := strings.LastIndexByte(strings.TrimRight(l, "\r"), '\r'); j >= 0 {
			l = l[j+1:]
		}
		lines[i] = strings.Map(func(r rune) rune {
			if r < ' ' && r != '\t' || r == 0x7f {
				return -1
			}
			return r
		}, l)
	}
	return strings.Join(lines, "\n")
}

// lastLines is the last n lines of text.
func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
