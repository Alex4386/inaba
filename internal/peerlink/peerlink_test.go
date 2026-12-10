package peerlink

import (
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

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

// A server whose certificate only the roots given vouch for, as one with a CA the person installed on their phone,
// is reached through the relay with them, and not without.
func TestTheRelayTrustsTheRootsGiven(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "relayed") }))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	for _, c := range []struct {
		roots *x509.CertPool
		want  int
	}{{pool, http.StatusOK}, {nil, http.StatusBadGateway}} {
		p, err := StartWithRoots(srv.URL, c.roots)
		if err != nil {
			t.Fatal(err)
		}
		base, _ := p.Base()
		res, err := http.Get(base + "/v1/anything")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		p.Close()
		if res.StatusCode != c.want || (c.want == http.StatusOK && string(body) != "relayed") {
			t.Fatalf("roots %v: %d %q", c.roots != nil, res.StatusCode, body)
		}
	}
}
