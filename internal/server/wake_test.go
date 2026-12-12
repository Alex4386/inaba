package server

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/pushseal"
	"github.com/Alex4386/inaba/internal/store"
	"github.com/Alex4386/inaba/internal/testdir"
)

// After a start the apps' devices, every account's and no browser, are woken once, by a push that shows nothing
// and says the server restarted, sealed to each: once the first host is back and a moment has passed, or after
// a longer while with none back; never once the server closes.
func TestWakeApps(t *testing.T) {
	defer func(after, most time.Duration) { wakeAfterHost, wakeAtMost = after, most }(wakeAfterHost, wakeAtMost)
	// Each device's own key, as a device's key is one install.
	keys := map[string]*ecdh.PrivateKey{}
	for _, h := range []string{"ann-phone", "ann-android", "bob-phone"} {
		keys[h], _ = ecdh.X25519().GenerateKey(rand.Reader)
	}
	var mu sync.Mutex
	var got []string
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in push.RelayRequest
		json.NewDecoder(r.Body).Decode(&in)
		sealed, _ := base64.RawURLEncoding.DecodeString(in.Sealed)
		plain, err := pushseal.Open(keys[in.Handle], sealed)
		var m push.Message
		if err != nil || json.Unmarshal(plain, &m) != nil || !m.Restarted || m.Title != "" || len(m.Withdraw) != 0 || in.High || !in.Once {
			t.Errorf("sent %s %q: %v", r.URL.Path, plain, err)
		}
		mu.Lock()
		got = append(got, r.URL.Path+" "+in.Handle)
		mu.Unlock()
	}))
	defer relay.Close()
	sent := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Sorted(slices.Values(got))
		got = nil
		return out
	}
	open := func(t *testing.T) *Server {
		s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db"), PushRelay: true, PushRelays: []string{relay.URL}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		ann, _ := s.store.AddLocalUser("ann", "pw", false, nil)
		bob, _ := s.store.AddLocalUser("bob", "pw", false, nil)
		public := func(h string) string { return base64.RawURLEncoding.EncodeToString(keys[h].PublicKey().Bytes()) }
		for _, d := range []*store.PushDevice{
			{UserID: ann.ID, Platform: "apns", Endpoint: "ann-phone", Relay: relay.URL, P256dh: public("ann-phone")},
			{UserID: ann.ID, Platform: "fcm", Endpoint: "ann-android", Relay: relay.URL, P256dh: public("ann-android")},
			{UserID: ann.ID, Platform: "web", Endpoint: "https://fcm.googleapis.com/ann", P256dh: "x"},
			{UserID: bob.ID, Platform: "apns", Endpoint: "bob-phone", Relay: relay.URL, P256dh: public("bob-phone")},
		} {
			if err := s.store.RegisterDevice(d); err != nil {
				t.Fatal(err)
			}
		}
		return s
	}
	want := []string{"/v1/withdraw ann-android", "/v1/withdraw ann-phone", "/v1/withdraw bob-phone"}
	waitFor := func(t *testing.T) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			mu.Lock()
			n := len(got)
			mu.Unlock()
			if n >= len(want) {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
		if s := sent(); !slices.Equal(s, want) {
			t.Fatalf("woke %v", s)
		}
	}

	t.Run("after the first host", func(t *testing.T) {
		wakeAfterHost, wakeAtMost = 100*time.Millisecond, time.Hour
		s := open(t)
		s.WakeApps()
		time.Sleep(300 * time.Millisecond)
		if s := sent(); len(s) != 0 {
			t.Fatalf("woke %v before any host was back", s)
		}
		back := time.Now()
		s.hostBackOnce.Do(func() { close(s.hostBack) })
		waitFor(t)
		if time.Since(back) < wakeAfterHost {
			t.Fatal("woke before the hosts had a moment")
		}
		// Once only, whoever connects next.
		time.Sleep(300 * time.Millisecond)
		if s := sent(); len(s) != 0 {
			t.Fatalf("woke again: %v", s)
		}
	})

	t.Run("with no host back", func(t *testing.T) {
		wakeAfterHost, wakeAtMost = 10*time.Millisecond, 100*time.Millisecond
		s := open(t)
		s.WakeApps()
		waitFor(t)
	})

	t.Run("closed first", func(t *testing.T) {
		wakeAfterHost, wakeAtMost = 10*time.Millisecond, 100*time.Millisecond
		s := open(t)
		s.WakeApps()
		s.Close()
		time.Sleep(300 * time.Millisecond)
		if s := sent(); len(s) != 0 {
			t.Fatalf("woke %v after closing", s)
		}
	})
}
