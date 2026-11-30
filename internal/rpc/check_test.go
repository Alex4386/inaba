package rpc

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestPicture(t *testing.T) {
	url := func(kind string, n int) string {
		return "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(make([]byte, n))
	}
	// Exactly the limit fits: it is the picture that is measured, not its encoding.
	if typ, data, err := Picture("a picture", url("png", 1<<10), 1<<10, false); err != nil || typ != "image/png" || len(data) != 1<<10 {
		t.Fatalf("at the limit: %q %d %v", typ, len(data), err)
	}
	for name, s := range map[string]string{
		"too big":    url("png", 1<<10+1),
		"empty":      url("png", 0),
		"svg":        url("svg+xml", 10),
		"gif":        url("gif", 10),
		"no prefix":  strings.TrimPrefix(url("png", 10), "data:"),
		"bad base64": "data:image/png;base64,@@@@",
	} {
		if _, _, err := Picture("a picture", s, 1<<10, false); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if _, _, err := Picture("an icon", url("svg+xml", 10), 1<<10, true); err != nil {
		t.Errorf("svg where allowed: %v", err)
	}
	if !LongName(strings.Repeat("가", MaxName+1)) || LongName(strings.Repeat("가", MaxName)) {
		t.Error("a name is counted in characters")
	}
}
