package server

import (
	"context"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/store"
)

// openCall is a signed-in request under way, with the sign-in it came with.
type openCall struct {
	token  *store.Token
	cancel context.CancelFunc
}

// track keeps a request in calls until done is called, and ends it, by cancel, when its
// sign-in runs out: a request is signed in only as it starts, so a stream would otherwise
// outlive its sign-in.
func (s *Server) track(ctx context.Context, t *store.Token, cancel context.CancelFunc) (done func()) {
	c := &openCall{token: t, cancel: cancel}
	s.callsMu.Lock()
	if s.calls == nil {
		s.calls = map[*openCall]struct{}{}
	}
	s.calls[c] = struct{}{}
	s.callsMu.Unlock()
	if t.ExpiresAt != nil {
		go s.endAtExpiry(ctx, t.ID, *t.ExpiresAt, cancel)
	}
	return func() {
		cancel()
		s.callsMu.Lock()
		delete(s.calls, c)
		s.callsMu.Unlock()
	}
}

// endAtExpiry cancels a call as its sign-in runs out, until ctx ends. A sign-in used meanwhile
// has slid on, and the call goes on to its new expiry.
func (s *Server) endAtExpiry(ctx context.Context, id string, at time.Time, cancel context.CancelFunc) {
	for {
		timer := time.NewTimer(time.Until(at))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		t, err := s.store.Token(id)
		if err != nil || t.ExpiresAt == nil || !t.ExpiresAt.After(time.Now()) {
			cancel()
			return
		}
		at = *t.ExpiresAt
	}
}

// endSignIns ends what is under way with sign-ins that are gone: every one of user's, when
// user is set, and the tokens named. That is the calls through the server, and the direct
// connections to hosts, which each host is told to end.
func (s *Server) endSignIns(user string, tokens ...string) {
	if user == "" && len(tokens) == 0 {
		return
	}
	s.callsMu.Lock()
	for c := range s.calls {
		if (user != "" && c.token.Owner == user) || slices.Contains(tokens, c.token.ID) {
			c.cancel()
		}
	}
	s.callsMu.Unlock()
	s.mu.Lock()
	links := slices.Collect(maps.Values(s.links))
	s.mu.Unlock()
	req := &inabav1.EndPeersRequest{UserId: user, TokenIds: tokens}
	for _, l := range links {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return l.session.Open() }}
			defer transport.CloseIdleConnections()
			client := inabav1connect.NewAlertServiceClient(connect.NewClient(connecthttp.NewTransport(&http.Client{Transport: transport}, "http://host")))
			// shortcut: a host from before EndPeers answers Unimplemented, and one not connected now is not told later, so their direct connections go on until they close (or, on a host that knows the sign-in's expiry, it runs out); queue the ending for hosts if that matters.
			if _, err := client.EndPeers(ctx, req); err != nil {
				slog.Info("could not tell a host to end a sign-in's direct connections", "error", err)
			}
		}()
	}
}
