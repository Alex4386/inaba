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
	if got.At == nil {
		t.Fatal("no time sent at")
	}

	// Read on another device, it is taken back on the call, and told again to a call opened later.
	defer func(d, e time.Duration) { withdrawDelay, withdrawEvery = d, e }(withdrawDelay, withdrawEvery)
	withdrawDelay, withdrawEvery = 0, 0
	if _, err := s.MarkThreadSeen(as(ann), &inabav1.MarkThreadSeenRequest{HostId: h.ID, ThreadId: "t1", Seq: 1}); err != nil {
		t.Fatal(err)
	}
	if got, err := stream.Receive(); err != nil || len(got.Withdraw) != 1 || got.Withdraw[0].Tag != "t1/input.needed" || got.Withdraw[0].Before.AsTime().Before(got.At.AsTime()) {
		t.Fatalf("withdrawal: %+v %v", got, err)
	}
	later, err := client.WatchNotifications(ctx, &inabav1.WatchNotificationsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer later.Close()
	if first, err := later.Receive(); err != nil || len(first.Withdraw) != 0 {
		t.Fatalf("the empty first: %+v %v", first, err)
	}
	if got, err := later.Receive(); err != nil || len(got.Withdraw) != 1 || got.Withdraw[0].Tag != "t1/input.needed" {
		t.Fatalf("withdrawals on opening: %+v %v", got, err)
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
