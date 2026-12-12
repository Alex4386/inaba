// Package push sends notifications to people's devices: browsers through Web Push for
// now, native apps later through their own senders.
package push

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/SherClockHolmes/webpush-go"

	"github.com/Alex4386/inaba/internal/rules"
	"github.com/Alex4386/inaba/internal/store"
)

// Message is one notification. Tag collapses repeats, such as several about one thread.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
	// High asks the push service to wake the device, for something waiting on its person,
	// and the device to keep it on screen until it is dealt with.
	High bool `json:"high,omitempty"`
	// At is when the server sent it, Unix milliseconds on its clock: what a withdrawal's Before is
	// compared with (rules.Withdrawn).
	At int64 `json:"at,omitempty"`
	// Withdraw, on a message with no title or body, lists notifications to remove where they are
	// still shown, not one to show.
	Withdraw []rules.Withdrawal `json:"withdraw,omitempty"`
	// Restarted, on a message with no title or body, says the server restarted and forgot the Live Activities
	// it followed: an app wakes to give them again (WakeApps). An older app finds nothing to withdraw in it.
	Restarted bool `json:"restarted,omitempty"`
}

// Sender delivers a message to one device of its platform.
type Sender interface {
	Send(ctx context.Context, d store.PushDevice, m Message) error
}

// Withdrawer takes back notifications a device may still show (Message.Withdraw), showing nothing;
// a sender that cannot leaves it to the app's catch-up (ListWithdrawals), answering nil.
type Withdrawer interface {
	Withdraw(ctx context.Context, d store.PushDevice, m Message) error
}

// ErrGone is a device its push service no longer knows; the caller deletes it.
var ErrGone = errors.New("push: device is gone")

// Limits on what is sent, well under the 4 KiB a push payload may be once encrypted.
const (
	maxTitle = 120
	maxBody  = 300
	ttl      = 3600
)

type web struct {
	public, private, subscriber string
	client                      webpush.HTTPClient
}

// NewWeb sends through Web Push, signed with the server's VAPID keys. subscriber is how a
// push service can reach whoever runs the server: an https URL or an e-mail address.
func NewWeb(public, private, subscriber string) Sender {
	return &web{public: public, private: private, subscriber: subscriber, client: noRedirects}
}

// noRedirects keeps a push to the endpoint that passed the allowlist: following a redirect
// from a push service would let it send the server anywhere, internal addresses included.
var noRedirects = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (w *web) Send(ctx context.Context, d store.PushDevice, m Message) error {
	m.Title, m.Body = Cut(m.Title, maxTitle), Cut(m.Body, maxBody)
	payload, err := json.Marshal(m)
	if err != nil {
		return err
	}
	urgency := webpush.UrgencyNormal
	if m.High {
		urgency = webpush.UrgencyHigh
	}
	return w.push(ctx, d, payload, urgency, topic(m.Tag))
}

// Withdraw closes notifications in a browser on a Chromium push service only. A push must show something
// (userVisibleOnly): Chrome lets a site's worker show nothing now and then, while Safari ends a subscription
// after a few such pushes and Firefox counts them against a quota that ends it too. Those browsers are left
// to the page, which asks ListWithdrawals when it is shown. Only answered questions are pushed: Chrome counts a
// push that leaves nothing shown while no page is visible, and one for every thread read would spend its
// allowance until it shows its own "updated in the background"; read ones wait for the page too. No Topic: one
// would replace a withdrawal still queued for an offline browser with the next, of other tags.
func (w *web) Withdraw(ctx context.Context, d store.PushDevice, m Message) error {
	m.Withdraw = slices.DeleteFunc(slices.Clone(m.Withdraw), func(x rules.Withdrawal) bool { return !strings.HasSuffix(x.Tag, "/"+rules.EventInputNeeded) })
	if !Chromium(d.Endpoint) || len(m.Withdraw) == 0 {
		return nil
	}
	payload, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return w.push(ctx, d, payload, webpush.UrgencyNormal, "")
}

// Chromium says whether a browser's push endpoint is a Chromium browser's push service: Chrome's or Edge's.
func Chromium(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "fcm.googleapis.com" || strings.HasSuffix(host, ".notify.windows.com")
}

func (w *web) push(ctx context.Context, d store.PushDevice, payload []byte, urgency webpush.Urgency, topic string) error {
	res, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{Endpoint: d.Endpoint, Keys: webpush.Keys{P256dh: d.P256dh, Auth: d.Auth}}, &webpush.Options{
		HTTPClient: w.client, Subscriber: w.subscriber, VAPIDPublicKey: w.public, VAPIDPrivateKey: w.private,
		TTL: ttl, Urgency: urgency, Topic: topic,
	})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4<<10))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode < 200 || res.StatusCode > 299:
		return fmt.Errorf("push: the push service answered %d", res.StatusCode)
	}
	return nil
}

// topic is a tag as a Topic header allows it: at most 32 URL-safe characters.
func topic(tag string) string {
	if tag == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(tag))
	return base64.RawURLEncoding.EncodeToString(sum[:24])
}

// Cut shortens s to at most n bytes without splitting a character.
func Cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n-len("…")]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}
