package peerlink

import "testing"

func TestHostPath(t *testing.T) {
	for p, want := range map[string][3]any{
		"/hosts/h1/inaba.v1.ThreadService/List": {"h1", "inaba.v1.ThreadService/List", true},
		"/v1/hosts/h1/threads/t1/raw":           {"h1", "v1/threads/t1/raw", true},
		// The server's own: the host itself, and its services.
		"/v1/hosts/h1":                    {"", "", false},
		"/inaba.v1.HostService/ListHosts": {"", "", false},
		"/v1/avatars/a":                   {"", "", false},
	} {
		host, rest, ok := hostPath(p)
		if ok != want[2] || (ok && (host != want[0] || rest != want[1])) {
			t.Errorf("hostPath(%q) = %q, %q, %v; want %v", p, host, rest, ok, want)
		}
	}
}
