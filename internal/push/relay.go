package push

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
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
	// Once has the push delivered now or not at all: one a device that is offline would get later is not
	// kept, so it does not take the place of a notification APNs keeps for the device (one an app). An
	// older relay ignores it and keeps it as any other.
	Once bool `json:"once,omitempty"`
	// Withdraw is set by the relay for what came to /v1/withdraw, never on the wire: an older relay would
	// show it, so it goes to a path of its own.
	Withdraw bool `json:"-"`
}

type relay struct {
	key ed25519.PrivateKey
	// public refuses the server's own network; listed may reach it, for the relays the operator named.
	public, listed *http.Client
	allowed        func(relay string) bool
	// old are the relays, by origin, that answered they take no withdrawals, and when.
	old sync.Map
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
	return r.post(ctx, d, "/v1/send", RelayRequest{Handle: d.Endpoint, High: m.High, Collapse: m.Tag}, plain)
}

// Withdraw asks the relay to take notifications back on the device, by a push that shows nothing
// (pushrelay's /v1/withdraw). An older relay has no such path; it is not asked again for relayOldFor,
// so a passing 404 from a proxy in front of it does not end withdrawals for good.
func (r *relay) Withdraw(ctx context.Context, d store.PushDevice, m Message) error {
	if at, old := r.old.Load(origin(d.Relay)); old && time.Since(at.(time.Time)) < relayOldFor {
		return nil
	}
	plain, err := json.Marshal(m)
	if err != nil {
		return err
	}
	err = r.post(ctx, d, "/v1/withdraw", RelayRequest{Handle: d.Endpoint, Once: m.Restarted}, plain)
	if errors.Is(err, errNoPath) {
		r.old.Store(origin(d.Relay), time.Now())
		return nil
	}
	return err
}

// relayOldFor is how long a relay that answered it has no withdrawal path is left unasked.
const relayOldFor = time.Hour

// errNoPath is a relay answering it has no such path: an older one.
var errNoPath = errors.New("push relay: no such path")

// origin is where a relay is, so its paths share what is known of it.
func origin(relay string) string {
	u, err := url.Parse(relay)
	if err != nil {
		return relay
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// ActivitySender pushes to a Live Activity on an app device: through the device's relay, to the
// activity's own handle, its state sealed to the device's key. ErrGone is the activity's handle gone,
// not the device. at is when the state was made, which orders it among the activity's others.
type ActivitySender interface {
	SendActivity(ctx context.Context, d store.PushDevice, handle, event string, state []byte, high bool, at time.Time) error
}

func (r *relay) SendActivity(ctx context.Context, d store.PushDevice, handle, event string, state []byte, high bool, at time.Time) error {
	return r.post(ctx, d, "/v1/send", RelayRequest{Handle: handle, High: high, Activity: event, At: at.Unix()}, state)
}

// post seals plain to the device's key and asks the device's relay, signed, at path, to send in with it.
func (r *relay) post(ctx context.Context, d store.PushDevice, path string, in RelayRequest, plain []byte) error {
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(d.Relay, "/")+path, bytes.NewReader(body))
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
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed:
		return fmt.Errorf("%w: %s", errNoPath, res.Status)
	case res.StatusCode >= 300:
		return fmt.Errorf("push relay: %s", res.Status)
	}
	return nil
}
