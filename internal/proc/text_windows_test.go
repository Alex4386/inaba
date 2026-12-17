package proc

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestTextANSICodePage(t *testing.T) {
	if windows.GetACP() != 949 {
		t.Skip("needs Korean Windows (code page 949)")
	}
	if got := Text("+\xc7\xd1\xb1\xdb\n+b\xed\x95"); got != "+한글\n+b�" {
		t.Errorf("got %q", got)
	}
}
