package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseProxies(t *testing.T) {
	got, err := parseProxies([]string{"10.0.0.0/8", "192.168.1.7", "::ffff:172.16.0.1", "fd00::1/64"})
	if err != nil || fmt.Sprint(got) != "[10.0.0.0/8 192.168.1.7/32 172.16.0.1/32 fd00::/64]" {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"proxy.example.com", "10.0.0.0/33", ""} {
		if _, err := parseProxies([]string{bad}); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestICEURLs(t *testing.T) {
	for _, c := range []struct {
		configured            []string
		publicURL, stunListen string
		want                  []string
	}{
		{[]string{"stun:a:1"}, "https://inaba.example.com", ":3478", []string{"stun:a:1"}},
		{[]string{"stun:a:1"}, "https://inaba.example.com", "", []string{"stun:a:1"}},
		{nil, "https://inaba.example.com", ":3479", []string{"stun:inaba.example.com:3479"}},
		{nil, "https://inaba.example.com", "", []string{publicSTUN}},
		{nil, "", ":3478", nil},
		{nil, "", "", []string{publicSTUN}},
	} {
		if got := iceURLs(c.configured, c.publicURL, c.stunListen); !slices.Equal(got, c.want) {
			t.Errorf("iceURLs(%v, %q, %q) = %v, want %v", c.configured, c.publicURL, c.stunListen, got, c.want)
		}
	}
}

func TestAKeyIsItselfOrItsFile(t *testing.T) {
	pem := "-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----"
	file := filepath.Join(t.TempDir(), "AuthKey.p8")
	os.WriteFile(file, []byte(pem), 0o600)
	for name, v := range map[string]string{"inline": "  " + pem + "\n", "a file": file, "json": `{"type":"service_account"}`} {
		got, err := keyOrFile(v, "push.relay.serve.apns.key")
		if err != nil || (name != "json" && string(got) != pem) {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
	if _, err := keyOrFile("/no/such/AuthKey.p8", "push.relay.serve.apns.key"); err == nil || !strings.Contains(err.Error(), "push.relay.serve.apns.key") {
		t.Fatalf("missing file: %v", err)
	}
}

// The relay makes VoIP topics from these, so only a bundle id's shape gets through.
func TestAVoIPAppIsABundleID(t *testing.T) {
	for _, id := range []string{"me.alex4386.utils.scr01tray", "com.example.App-1"} {
		if !bundleID.MatchString(id) {
			t.Errorf("refused %q", id)
		}
	}
	for _, id := range []string{"", "scr01tray", "me.alex4386.", ".me.alex4386", "me alex4386.app", "me.alex4386.app/../x", "me.alex4386.app\n"} {
		if bundleID.MatchString(id) {
			t.Errorf("accepted %q", id)
		}
	}
}
