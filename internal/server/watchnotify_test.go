package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func TestWatchNotifications(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := New(ctx, Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	handler, _ := s.Handler()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	ann, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	h, _, _ := s.store.AddHost("box", ann.ID)
	_, secret, _ := s.store.NewToken(store.KindAPI, ann.ID, "t", 0)

	client := inabav1connect.NewNotificationServiceClient(connect.NewClient(connecthttp.NewTransport(&http.Client{Transport: bearer(secret)}, srv.URL)))
	stream, err := client.WatchNotifications(ctx, &inabav1.WatchNotificationsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	// The empty first says the server keeps the call.
	if first, err := stream.Receive(); err != nil || first.Title != "" {
		t.Fatalf("the empty first: %+v %v", first, err)
	}
	s.fanOut(h.ID, &inabav1.Alert{Event: "input.needed", ThreadId: "t1", ThreadTitle: "Fix it", Message: "Which one?"})
	got, err := stream.Receive()
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Fix it" || got.Body != "Needs your input: Which one?" || !got.High || got.HostId != h.ID || got.ThreadId != "t1" || got.Event != "input.needed" {
		t.Fatalf("notification: %+v", got)
	}

	// Without a sign-in there is nothing to watch.
	anon := inabav1connect.NewNotificationServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, srv.URL)))
	if st, err := anon.WatchNotifications(ctx, &inabav1.WatchNotificationsRequest{}); err == nil {
		if _, err = st.Receive(); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Fatalf("anonymous: %v", err)
		}
	} else if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous: %v", err)
	}
}
