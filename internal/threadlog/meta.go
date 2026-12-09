package threadlog

import (
	"strings"
)

// TitleFrom names a thread after the message that started it: its first line, cut short.
// shortcut: no summarizing; have the agent or a small model write titles if these read poorly.
func TitleFrom(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if r := []rune(line); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return line
}
