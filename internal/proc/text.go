package proc

import (
	"strings"
	"unicode/utf8"
)

// Text is what a program, a file or a name from outside the host holds, made valid UTF-8 as every proto
// string has to be: one that is not fails the whole message it is in. Valid text is kept as it is. Each line
// that is not, and does not look like UTF-8 with a few bad bytes either (utf8ish), is read in the system's
// legacy code page where it has one (Windows' ANSI code page, such as CP949 on Korean Windows), line by line
// because a diff mixes files of either; what is still not valid becomes U+FFFD.
func Text[T ~string | ~[]byte](b T) string {
	s := string(b)
	if utf8.ValidString(s) {
		return s
	}
	var out strings.Builder
	for line := range strings.SplitAfterSeq(s, "\n") {
		read, ok := line, utf8.ValidString(line)
		if !ok && !utf8ish(line) {
			read, ok = legacy(line)
		}
		if !ok {
			read = strings.ToValidUTF8(line, "�")
		}
		out.WriteString(read)
	}
	return out.String()
}

// utf8ish tells a UTF-8 line with a few bad bytes, as a stray byte or a character cut off at the end leaves,
// from one in a legacy code page, whose pairs of bytes only now and then make a UTF-8 character: more of it is
// UTF-8 characters past ASCII than bad bytes. A cut-off character at the end counts as UTF-8 when its lead
// byte has a byte after it, and as bad when it is alone, which in a legacy code page is as likely a letter.
func utf8ish(line string) bool {
	good, bad := 0, 0
	for i := 0; i < len(line); {
		r, n := utf8.DecodeRuneInString(line[i:])
		switch {
		case n > 1:
			good += n
		case r < utf8.RuneSelf:
		case !utf8.FullRuneInString(line[i:]) && len(line)-i > 1:
			n = len(line) - i
			good += n
		default:
			bad++
		}
		i += n
	}
	return good > bad
}
