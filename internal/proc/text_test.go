package proc

import (
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestText(t *testing.T) {
	if got := Text("한글 ok\n"); got != "한글 ok\n" {
		t.Errorf("valid text changed: %q", got)
	}
	// "한글" in CP949, between UTF-8 lines: one with a stray byte, and one cut off mid character at the end.
	// Neither UTF-8 line is read in a legacy code page, on Windows too.
	in := []byte("+한 \xff\n+\xc7\xd1\xb1\xdb\n+b\xed\x95")
	got := Text(in)
	if !utf8.ValidString(got) {
		t.Fatalf("not valid UTF-8: %q", got)
	}
	if !strings.HasPrefix(got, "+한 �\n+") || !strings.HasSuffix(got, "\n+b�") {
		t.Errorf("UTF-8 lines not kept: %q", got)
	}
	if runtime.GOOS != "windows" && got != "+한 �\n+�ѱ�\n+b�" {
		t.Errorf("got %q", got)
	}
}
