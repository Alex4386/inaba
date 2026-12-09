package host

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/gen/inaba/v1/inabav1connect"
	"github.com/Alex4386/inaba/internal/peerlink"
)

// Inaba Yoke's proxy calls a host through the relay until its direct connection is up, then over it.
func TestPeerlinkGoesDirectOnceConnected(t *testing.T) {
	h := New(fakeProvider{})
	t.Cleanup(h.Close)
	handler, err := h.Handler()
	if err != nil {
		t.Fatal(err)
	}
	var relayed atomic.Int32
	mux := http.NewServeMux()
	mux.Handle("/hosts/h1/", http.StripPrefix("/hosts/h1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		relayed.Add(1)
		asServer(handler).ServeHTTP(w, r)
	})))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	p, err := peerlink.Start(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	base, err := p.Base()
	if err != nil {
		t.Fatal(err)
	}
	threads := inabav1connect.NewThreadServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, base+"/hosts/h1")))
	list := func() {
		t.Helper()
		ctx, info := connect.NewClientContext(context.Background())
		info.RequestHeader().Set("Authorization", "Bearer token")
		if _, err := threads.ListThreads(ctx, &inabav1.ListThreadsRequest{}); err != nil {
			t.Fatal(err)
		}
	}

	list()
	if relayed.Load() == 0 {
		t.Fatal("the first call did not go through the relay")
	}
	deadline := time.Now().Add(15 * time.Second)
	for !p.Direct("h1") {
		if time.Now().After(deadline) {
			t.Fatal("the direct connection did not come up")
		}
		time.Sleep(50 * time.Millisecond)
	}
	before := relayed.Load()
	for range 3 {
		list()
	}
	// A turn's events stream back over it as they come.
	ctx, info := connect.NewClientContext(context.Background())
	info.RequestHeader().Set("Authorization", "Bearer token")
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	th, err := threads.CreateThread(ctx, &inabav1.CreateThreadRequest{Provider: "fake", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := threads.StartTurn(ctx, &inabav1.StartTurnRequest{ThreadId: th.Id, Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	stream, err := threads.Subscribe(ctx, &inabav1.SubscribeRequest{ThreadId: th.Id})
	if err != nil {
		t.Fatal(err)
	}
	for {
		ev, err := stream.Receive()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := ev.Payload.(*inabav1.Event_TurnEnded); ok {
			break
		}
	}
	stream.Close()
	logStream, err := threads.SubscribeLog(ctx, &inabav1.SubscribeLogRequest{ThreadId: th.Id})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := logStream.Receive(); err != nil || res.Log.GetItems()[0].GetItem().GetUser().GetText() != "hi" {
		t.Fatalf("the log over the direct connection: %v %v", res, err)
	}
	logStream.Close()
	if got := relayed.Load(); got != before {
		t.Fatalf("calls went through the relay with the direct connection up: %d more", got-before)
	}

	// Dropped, calls go through the relay again at once, at the address the proxy had: it listens again there.
	p.Reset()
	if again, err := p.Base(); err != nil || again != base {
		t.Fatalf("after a reset the proxy serves at %q (%v), not %q", again, err, base)
	}
	list()
	if relayed.Load() == before {
		t.Fatal("after a reset the call did not go through the relay")
	}
}
