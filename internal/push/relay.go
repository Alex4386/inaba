package push

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Alex4386/inaba/internal/pushseal"
	"github.com/Alex4386/inaba/internal/store"
)

// RelayRequest is what a server sends a push relay (internal/pushrelay) for one app device: the
// device's handle, which only the relay can turn back into a push token, and the notification
// sealed to the device's key, which only the device can read.
type RelayRequest struct {
	Handle string `json:"handle"`
	Sealed string `json:"sealed"`
	High   bool   `json:"high,omitempty"`
	// Collapse folds repeats on the device, as Message.Tag does in a browser.
	Collapse string `json:"collapse,omitempty"`
	// Activity, "update" or "end", makes it a Live Activity push for the handle of an activity's own
	// push token, rather than a notification. An older relay ignores it and sends a notification.
	Activity string `json:"activity,omitempty"`
	// At, Unix seconds, is when the server made the activity's state: APNs's timestamp, by which the
	// device drops a state older than the one it shows. Unset, the relay's own clock (an older server).
	At int64 `json:"at,omitempty"`
}

type relay struct {
	key ed25519.PrivateKey
	// public refuses the server's own network; listed may reach it, for the relays the operator named.
	public, listed *http.Client
	allowed        func(relay string) bool
}

// NewRelay sends app notifications through the push relay each device named when it registered
// (store.PushDevice.Relay), sealed to the device's key and signed with the server's key, the one
// the device bound its handle to. A relay is the app's choice, so the server's own network is
// refused, unless allowed says the operator listed that relay (push.relay.allow).
func NewRelay(key ed25519.PrivateKey, allowed func(relay string) bool) Sender {
	return &relay{key: key, public: outbound(false), listed: outbound(true), allowed: allowed}
}

// SignatureHeader carries a server's signature of what it asks a relay to send:
// "t=<unix seconds>,s=<base64url Ed25519 signature of "<t>.<body>">".
const SignatureHeader = "Inaba-Signature"

// Sign is the SignatureHeader value for body, at t.
func Sign(key ed25519.PrivateKey, t time.Time, body []byte) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	return "t=" + ts + ",s=" + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, append([]byte(ts+"."), body...)))
}

func (r *relay) Send(ctx context.Context, d store.PushDevice, m Message) error {
	m.Title, m.Body = Cut(m.Title, maxTitle), Cut(m.Body, maxBody)
	plain, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return r.post(ctx, d, RelayRequest{Handle: d.Endpoint, High: m.High, Collapse: m.Tag}, plain)
}

// ActivitySender pushes to a Live Activity on an app device: through the device's relay, to the
// activity's own handle, its state sealed to the device's key. ErrGone is the activity's handle gone,
// not the device. at is when the state was made, which orders it among the activity's others.
type ActivitySender interface {
	SendActivity(ctx context.Context, d store.PushDevice, handle, event string, state []byte, high bool, at time.Time) error
}

func (r *relay) SendActivity(ctx context.Context, d store.PushDevice, handle, event string, state []byte, high bool, at time.Time) error {
	return r.post(ctx, d, RelayRequest{Handle: handle, High: high, Activity: event, At: at.Unix()}, state)
}

// post seals plain to the device's key and asks the device's relay, signed, to send in with it.
func (r *relay) post(ctx context.Context, d store.PushDevice, in RelayRequest, plain []byte) error {
	key, err := base64.RawURLEncoding.DecodeString(d.P256dh)
	if err != nil {
		return fmt.Errorf("push: the device's key: %w", err)
	}
	sealed, err := pushseal.Seal(key, plain)
	if err != nil {
		return err
	}
	in.Sealed = base64.RawURLEncoding.EncodeToString(sealed)
	body, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(d.Relay, "/")+"/v1/send", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(SignatureHeader, Sign(r.key, time.Now(), body))
	client := r.public
	if r.allowed(d.Relay) {
		client = r.listed
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	switch {
	case res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode >= 300:
		return fmt.Errorf("push relay: %s", res.Status)
	}
	return nil
}
