package server

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/pushseal"
	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/testdir"
)

func TestAppDevicesNeedARelayAndGetSealedNotifications(t *testing.T) {
	key, _ := ecdh.X25519().GenerateKey(rand.Reader)
	pub := base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	relayURL := "https://relay.example"
	app := func(n notifications, ann context.Context, handle, key string) error {
		_, err := n.RegisterDevice(ann, &inabav1.RegisterDeviceRequest{Platform: inabav1.PushPlatform_PUSH_PLATFORM_APNS, Endpoint: handle, PublicKey: key, RelayUrl: relayURL, Label: "yoke"})
		return err
	}

	// No relay set: nothing is offered, nor taken.
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	n := notifications{s: s}
	ann, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	if c, _ := n.GetPushConfig(as(ann), &inabav1.GetPushConfigRequest{}); c.RelayEnabled || c.RelayKey != "" {
		t.Fatalf("relay offered: %v", c)
	}
	if err := app(n, as(ann), "aGFuZGxl", pub); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("no relay: %v", err)
	}
	if s.senders["apns"] != nil {
		t.Fatal("an app sender with no relay")
	}

	// With it on, the app registers its handle, key and relay, and what it is sent reaches that relay
	// sealed, and signed with the key the server offered.
	var got push.RelayRequest
	var sig, path string
	var body []byte
	calls, status := 0, http.StatusOK
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		path = r.URL.Path
		w.WriteHeader(status)
		body, _ = io.ReadAll(r.Body)
		json.Unmarshal(body, &got)
		sig = r.Header.Get(push.SignatureHeader)
	}))
	defer relay.Close()
	s, err = New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db"), PushRelay: true})
	if err != nil {
		t.Fatal(err)
	}
	n = notifications{s: s}
	ann, _ = s.store.AddLocalUser("ann", "pw", false, nil)
	c, _ := n.GetPushConfig(as(ann), &inabav1.GetPushConfigRequest{})
	serverKey, _ := base64.RawURLEncoding.DecodeString(c.RelayKey)
	if !c.RelayEnabled || len(serverKey) != ed25519.PublicKeySize {
		t.Fatalf("relay offered: %v", c)
	}
	for _, bad := range [][2]string{{"not a handle!", pub}, {"aGFuZGxl", "c2hvcnQ"}} {
		if err := app(n, as(ann), bad[0], bad[1]); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	relayURL = "http://relay.example"
	if err := app(n, as(ann), "aGFuZGxl", pub); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("an http relay with no allow list: %v", err)
	}
	relayURL = "https://relay.example"
	if err := app(n, as(ann), "aGFuZGxl", pub); err != nil {
		t.Fatal(err)
	}
	devices, _ := s.store.Devices(ann.ID)
	if len(devices) != 1 || devices[0].Platform != "apns" || devices[0].Relay != "https://relay.example" {
		t.Fatalf("devices %+v", devices)
	}
	// The test's relay is plain http on loopback: an unlisted one is refused there, at dial time.
	devices[0].Relay = relay.URL
	if err := s.senders["apns"].Send(context.Background(), devices[0], push.Message{Title: "x"}); !errors.Is(err, push.ErrPrivate) {
		t.Fatalf("an unlisted relay inside the network: %v", err)
	}
	// Listed, a relay on the same network is taken, http and all, and others are refused.
	s.cfg.PushRelays = []string{relay.URL}
	relayURL = relay.URL
	if err := app(n, as(ann), "aGFuZGxl", pub); err != nil {
		t.Fatalf("a listed relay: %v", err)
	}
	relayURL = "https://relay.example"
	if err := app(n, as(ann), "aGFuZGxl", pub); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("an unlisted relay with a list: %v", err)
	}
	if err := s.senders["apns"].Send(context.Background(), devices[0], push.Message{Title: "Needs you", Body: "Allow it?"}); err != nil {
		t.Fatal(err)
	}
	sealed, _ := base64.RawURLEncoding.DecodeString(got.Sealed)
	if plain, err := pushseal.Open(key, sealed); got.Handle != "aGFuZGxl" || err != nil || !json.Valid(plain) {
		t.Fatalf("relay got %+v; opened %q, %v", got, plain, err)
	}
	ts, s64, _ := strings.Cut(strings.TrimPrefix(sig, "t="), ",s=")
	raw, _ := base64.RawURLEncoding.DecodeString(s64)
	if !ed25519.Verify(serverKey, append([]byte(ts+"."), body...), raw) {
		t.Fatalf("not signed with the offered key: %q", sig)
	}

	// A withdrawal goes to its own path, sealed and signed, with no collapse or priority, so an older relay
	// cannot show it; one that has no such path is not asked again.
	w := s.senders["apns"].(push.Withdrawer)
	if err := w.Withdraw(context.Background(), devices[0], push.Message{Withdraw: []rules.Withdrawal{{Tag: "t/input.needed", Before: 5}}}); err != nil {
		t.Fatal(err)
	}
	sealed, _ = base64.RawURLEncoding.DecodeString(got.Sealed)
	plain, _ := pushseal.Open(key, sealed)
	if path != "/v1/withdraw" || got.High || got.Collapse != "" || !strings.Contains(string(plain), `"withdraw":[{"tag":"t/input.needed","before":5}]`) {
		t.Fatalf("withdraw: %s %+v %s", path, got, plain)
	}
	status, calls = http.StatusNotFound, 0
	for range 2 {
		if err := w.Withdraw(context.Background(), devices[0], push.Message{Withdraw: []rules.Withdrawal{{Tag: "t/input.needed"}}}); err != nil || calls != 1 {
			t.Fatalf("an older relay: %v, asked %d times", err, calls)
		}
	}
}

// An iPhone may register the P-256 key in its Secure Enclave, which its Live Activity's widget can use where it cannot
// reach the Keychain; what it is sent is sealed to that key. Android keeps its X25519 key, and only whole points go.
func TestAnIPhoneRegistersItsSecureEnclaveKey(t *testing.T) {
	var got push.RelayRequest
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
	}))
	defer relay.Close()
	s, err := New(context.Background(), Config{DataPath: filepath.Join(testdir.New(t), "s.db"), PushRelay: true, PushRelays: []string{relay.URL}})
	if err != nil {
		t.Fatal(err)
	}
	n := notifications{s: s}
	ann, _ := s.store.AddLocalUser("ann", "pw", false, nil)
	key, _ := ecdh.P256().GenerateKey(rand.Reader)
	pub := key.PublicKey().Bytes()
	register := func(platform inabav1.PushPlatform, key []byte) (*inabav1.PushDevice, error) {
		return n.RegisterDevice(as(ann), &inabav1.RegisterDeviceRequest{Platform: platform, Endpoint: "aGFuZGxl", PublicKey: base64.RawURLEncoding.EncodeToString(key), RelayUrl: relay.URL})
	}
	if _, err := register(inabav1.PushPlatform_PUSH_PLATFORM_FCM, pub); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("a P-256 key from FCM: %v", err)
	}
	off := append([]byte{}, pub...)
	off[64] ^= 1
	if _, err := register(inabav1.PushPlatform_PUSH_PLATFORM_APNS, off); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("a point off the curve: %v", err)
	}
	if _, err := register(inabav1.PushPlatform_PUSH_PLATFORM_APNS, pub); err != nil {
		t.Fatal(err)
	}
	devices, _ := s.store.Devices(ann.ID)
	if len(devices) != 1 {
		t.Fatalf("devices %+v", devices)
	}
	if err := s.senders["apns"].Send(context.Background(), devices[0], push.Message{Title: "Needs you"}); err != nil {
		t.Fatal(err)
	}
	sealed, _ := base64.RawURLEncoding.DecodeString(got.Sealed)
	if plain, err := pushseal.Open(key, sealed); err != nil || sealed[0] != 2 || !strings.Contains(string(plain), "Needs you") {
		t.Fatalf("opened %q, %v", plain, err)
	}
}
