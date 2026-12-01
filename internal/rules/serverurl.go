// Package rules holds the rules the server, its hosts and the apps all apply. It has no network,
// store or host in it, so libinaba's yoke subset carries it and yoke calls these rather than a copy.
package rules

import (
	"fmt"
	"net/url"
	"strings"
)

// ServerURL is a server's address from what someone typed or pasted: https:// when no scheme is
// given, and only what is before the web UI's /ui, so a page's whole address works, without a query
// or fragment. It fails unless that is an http(s) URL.
func ServerURL(typed string) (string, error) {
	s := strings.TrimSpace(typed)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("server %q is not an http(s) URL", typed)
	}
	u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = "", false, "", ""
	// A server behind a path prefix keeps it.
	p, _, _ := strings.Cut(u.Path, "/ui/")
	u.Path, u.RawPath = strings.TrimRight(strings.TrimSuffix(p, "/ui"), "/"), ""
	return u.String(), nil
}
