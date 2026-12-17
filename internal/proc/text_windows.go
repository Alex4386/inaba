//go:build windows

package proc

import (
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

const (
	cpACP             = 0 // the system's ANSI code page (GetACP)
	mbErrInvalidChars = 0x8
)

// legacy reads s in the ANSI code page, which native Windows programs and older files write; it fails on
// bytes that are not text in that code page either, as UTF-8 cut off mid character is.
// shortcut: console programs may write the OEM code page instead, which only CJK locales share with the ANSI
// one (1252 and 850 on Western Windows); read the OEM one for command output if that is seen.
func legacy(s string) (string, bool) {
	b := []byte(s)
	n, err := windows.MultiByteToWideChar(cpACP, mbErrInvalidChars, &b[0], int32(len(b)), nil, 0)
	if err != nil || n == 0 {
		return "", false
	}
	w := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(cpACP, mbErrInvalidChars, &b[0], int32(len(b)), &w[0], n); err != nil {
		return "", false
	}
	return string(utf16.Decode(w)), true
}
