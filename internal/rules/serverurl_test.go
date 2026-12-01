package rules

import "testing"

func TestServerURL(t *testing.T) {
	for typed, want := range map[string]string{
		"inaba.example.com":              "https://inaba.example.com",
		" https://inaba.example.com/ \n": "https://inaba.example.com",
		"https://inaba.example.com/ui":   "https://inaba.example.com",
		// The address bar of any page.
		"https://inaba.example.com/ui/hosts/h1/threads/t1?x=1#y": "https://inaba.example.com",
		"http://nas.local:8080/ui/":                              "http://nas.local:8080",
		"HTTP://nas.local:8080":                                  "http://nas.local:8080",
		"localhost:8080":                                         "https://localhost:8080",
		// A server behind a path prefix keeps it, and only the web UI's own /ui is cut.
		"https://example.com/inaba/ui/hosts": "https://example.com/inaba",
		"https://example.com/uikit":          "https://example.com/uikit",
		"https://example.com/a%20b/ui":       "https://example.com/a%20b",
	} {
		if got, err := ServerURL(typed); err != nil || got != want {
			t.Errorf("ServerURL(%q) = %q, %v; want %q", typed, got, err, want)
		}
	}
	for _, bad := range []string{"", "  ", "ftp://x", "https://", "not a url at all://", "https://a b"} {
		if got, err := ServerURL(bad); err == nil {
			t.Errorf("ServerURL(%q) = %q, want an error", bad, got)
		}
	}
}
