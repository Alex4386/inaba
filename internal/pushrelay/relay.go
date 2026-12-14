// Package pushrelay is the push relay: the one server holding the apps' push credentials, which every
// other inaba-server hands its notifications for the apps to: APNs for the iOS app, and FCM for the
// Android app if its operator sets it up (the Android app can also fetch from its own server). It keeps nothing:
// a device's push token travels as a handle only the relay can open, and the notification itself is
// sealed to the device's key (pushseal.Seal), so the relay forwards what it cannot read.
package pushrelay

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sideshow/apns2"
	"github.com/sideshow/apns2/token"

	"github.com/Alex4386/inaba/internal/push"
)

// Config is what the relay pushes with. Each push service is optional; one it has no credentials for
// is refused at registration.
type Config struct {
	// APNsKey is the .p8 key's PEM; KeyID and TeamID say whose it is; Topic is the iOS app's bundle id;
	// the watch app's is Topic+".watch", derived, as its bundle id is.
	APNsKey       []byte
	KeyID, TeamID string
	Topic         string
	// FCMCredentials is the Firebase service account's JSON.
	FCMCredentials []byte
	// Secret seals handles: 32 bytes, kept, so handles given out stay good across restarts.
	Secret []byte
	// VoIPApps are apps of the APNs key's team whose calls the relay may ring, by bundle id: register
	// takes app "voip:<bundle id>" for these only, and pushes to them as PushKit VoIP pushes.
	VoIPApps []string
}

// deliver hands one sealed notification to a push service; gone says the service no longer knows the device.
type deliver func(ctx context.Context, d device, in push.RelayRequest) (gone bool, err error)

type relay struct {
	seal cipher.AEAD
	// services delivers by platform: "apns", "fcm".
	services map[string]deliver
	// voip are the bundle ids a "voip:" handle may name.
	voip map[string]bool

	mu   sync.Mutex
	sent map[string]*window
}

// window counts one handle's sends in the current minute.
type window struct {
	start time.Time
	n     int
}

// perMinute is how many notifications one device takes a minute: plenty for a person, little for a flood.
const perMinute = 60

// New makes the relay's handler, POST /v1/register, POST /v1/send and POST /v1/withdraw, with the services cfg has credentials for.
func New(ctx context.Context, cfg Config) (http.Handler, error) {
	services := map[string]deliver{}
	var voip []string
	if len(cfg.APNsKey) > 0 {
		voip = cfg.VoIPApps
		key, err := token.AuthKeyFromBytes(cfg.APNsKey)
		if err != nil {
			return nil, errors.New("push.apns_key is not an APNs .p8 key")
		}
		tok := &token.Token{AuthKey: key, KeyID: cfg.KeyID, TeamID: cfg.TeamID}
		production, sandbox := apns2.NewTokenClient(tok).Production(), apns2.NewTokenClient(tok).Development()
		services["apns"] = apnsDeliver(cfg.Topic, func(ctx context.Context, n *apns2.Notification, dev bool) (*apns2.Response, error) {
			if dev {
				return sandbox.PushWithContext(ctx, n)
			}
			return production.PushWithContext(ctx, n)
		})
	}
	if len(cfg.FCMCredentials) > 0 {
		fcm, err := newFCM(ctx, cfg.FCMCredentials)
		if err != nil {
			return nil, err
		}
		services["fcm"] = fcm
	}
	if len(services) == 0 {
		return nil, errors.New("the push relay needs push.relay.serve.apns.key or push.relay.serve.fcm.credentials")
	}
	return newRelay(cfg.Secret, services, voip)
}

func newRelay(secret []byte, services map[string]deliver, voip []string) (http.Handler, error) {
	block, err := aes.NewCipher(secret)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	r := &relay{seal: gcm, services: services, voip: map[string]bool{}, sent: map[string]*window{}}
	for _, id := range voip {
		r.voip[id] = true
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/register", r.register)
	mux.HandleFunc("POST /v1/send", func(w http.ResponseWriter, req *http.Request) { r.send(w, req, false) })
	mux.HandleFunc("POST /v1/withdraw", func(w http.ResponseWriter, req *http.Request) { r.send(w, req, true) })
	return mux, nil
}

// device is what a handle holds: where to push, and the one server allowed to ask for it.
type device struct {
	Platform  string `json:"p"`
	Token     string `json:"t"`
	Sandbox   bool   `json:"s,omitempty"`
	ServerKey []byte `json:"k"`
	// App is which app of the platform: "" the phone's, "watch" the watch's, "voip:<bundle id>" another
	// app of the team rung for calls. Older handles have none.
	App string `json:"a,omitempty"`
	// Expires is when the handle stops working (Unix seconds); the app registers again before.
	Expires int64 `json:"e"`
}

// RegisterRequest is an app asking for its handle: its push service ("apns" or "fcm"), its token
// there, for APNs whether it is a development build (Xcode's, pushed through the sandbox), and the
// Ed25519 public key (base64url) of the server it registers with, which alone may send to it.
// App is "" for the phone's app, or "watch" for the Apple Watch app, which APNs knows by its own topic,
// or "voip:<bundle id>" for an app of the key's team the relay rings for calls (Config.VoIPApps).
type RegisterRequest struct {
	Platform  string `json:"platform"`
	Token     string `json:"token"`
	Sandbox   bool   `json:"sandbox,omitempty"`
	ServerKey string `json:"server_key"`
	App       string `json:"app,omitempty"`
}

// handleLife is how long a handle works: a leaked one stops on its own, and the app gets a new one
// whenever it starts, well within it.
const handleLife = 30 * 24 * time.Hour

// clockSkew is how far a signed request's time may be from the relay's, either way.
const clockSkew = 5 * time.Minute

const handleAD = "inaba push relay handle v1"

func (r *relay) register(w http.ResponseWriter, req *http.Request) {
	var in RegisterRequest
	if !decode(w, req, &in) {
		return
	}
	if r.services[in.Platform] == nil {
		http.Error(w, "this relay does not push to "+strconv.Quote(in.Platform), http.StatusBadRequest)
		return
	}
	if !r.registers(in.Platform, in.App) {
		http.Error(w, "app is the phone's (none), or on APNs \"watch\" or \"voip:<bundle id>\" of an app this relay rings", http.StatusBadRequest)
		return
	}
	if !validToken(in.Platform, in.Token) {
		http.Error(w, "token is not a device token of "+in.Platform, http.StatusBadRequest)
		return
	}
	key, err := base64.RawURLEncoding.DecodeString(in.ServerKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		http.Error(w, "server_key is not an Ed25519 public key", http.StatusBadRequest)
		return
	}
	expires := time.Now().Add(handleLife)
	plain, _ := json.Marshal(device{Platform: in.Platform, Token: in.Token, Sandbox: in.Sandbox, ServerKey: key, App: in.App, Expires: expires.Unix()})
	nonce := make([]byte, r.seal.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		http.Error(w, "no randomness", http.StatusInternalServerError)
		return
	}
	handle := base64.RawURLEncoding.EncodeToString(r.seal.Seal(nonce, nonce, plain, []byte(handleAD)))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"handle": handle, "expires": expires.Unix()})
}

// registers says whether the relay gives handles for app on platform.
func (r *relay) registers(platform, app string) bool {
	if app == "" {
		return true
	}
	if platform != "apns" {
		return false
	}
	id, voip := strings.CutPrefix(app, "voip:")
	return app == "watch" || voip && r.voip[id]
}

func (r *relay) open(handle string) (device, bool) {
	b, err := base64.RawURLEncoding.DecodeString(handle)
	var d device
	if err != nil || len(b) < r.seal.NonceSize() {
		return d, false
	}
	plain, err := r.seal.Open(nil, b[:r.seal.NonceSize()], b[r.seal.NonceSize():], []byte(handleAD))
	return d, err == nil && json.Unmarshal(plain, &d) == nil
}

// send pushes what a server asks: a notification, or with withdraw, one taking notifications back.
func (r *relay) send(w http.ResponseWriter, req *http.Request, withdraw bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 8<<10))
	var in push.RelayRequest
	if err != nil || json.Unmarshal(body, &in) != nil {
		http.Error(w, "the body is not the JSON expected", http.StatusBadRequest)
		return
	}
	d, ok := r.open(in.Handle)
	if !ok || time.Now().Unix() > d.Expires {
		// Not one of this relay's, or out of date: as good as a device that is gone, so the server forgets it.
		http.Error(w, "unknown handle", http.StatusGone)
		return
	}
	// The one server the device chose signed this, lately: anyone else speaking the protocol cannot.
	if !signed(d.ServerKey, req.Header.Get(push.SignatureHeader), body, time.Now()) {
		http.Error(w, "not signed by the server this device registered with", http.StatusUnauthorized)
		return
	}
	if r.services[d.Platform] == nil {
		http.Error(w, "this relay no longer pushes to "+d.Platform, http.StatusGone)
		return
	}
	// An app taken off the list is rung no more: its handles are gone, so the server forgets them.
	if id, voip := strings.CutPrefix(d.App, "voip:"); voip && !r.voip[id] {
		http.Error(w, "this relay no longer rings "+id, http.StatusGone)
		return
	}
	// On FCM it is a data message the Android app shows as a Live Update.
	if in.Activity != "" && (d.App != "" || (in.Activity != "update" && in.Activity != "end")) {
		http.Error(w, "a Live Activity is an update or end, to the phone's app", http.StatusBadRequest)
		return
	}
	// A push that takes notifications back and shows nothing. The watch app keeps its own until dismissed:
	// it is not woken for this. Nor is an app rung for calls: each of its pushes must report a call.
	if withdraw {
		if in.Activity != "" {
			http.Error(w, "a withdrawal is no Live Activity", http.StatusBadRequest)
			return
		}
		if d.App == "watch" || strings.HasPrefix(d.App, "voip:") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		in.Withdraw, in.High, in.Collapse = true, false, ""
	}
	// Counted by device, not handle: many handles for one device share one budget.
	if !r.allow(d.Platform + " " + d.Token) {
		http.Error(w, "too many notifications for this device", http.StatusTooManyRequests)
		return
	}
	gone, err := r.services[d.Platform](req.Context(), d, in)
	switch {
	case gone:
		http.Error(w, "the device is gone", http.StatusGone)
	case err != nil:
		slog.Warn("push relay: not delivered", "platform", d.Platform, "error", err)
		http.Error(w, "not delivered", http.StatusBadGateway)
	}
}

// signed says whether header is key's signature of body, made within clockSkew of now.
func signed(key ed25519.PublicKey, header string, body []byte, now time.Time) bool {
	var ts, sig string
	for _, part := range strings.Split(header, ",") {
		if v, ok := strings.CutPrefix(part, "t="); ok {
			ts = v
		} else if v, ok := strings.CutPrefix(part, "s="); ok {
			sig = v
		}
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || now.Sub(time.Unix(t, 0)).Abs() > clockSkew {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(sig)
	return err == nil && len(key) == ed25519.PublicKeySize && ed25519.Verify(key, append([]byte(ts+"."), body...), raw)
}

// validToken is the shape of a device token: hex for APNs, FCM's own registration token.
func validToken(platform, t string) bool {
	if platform == "apns" {
		b, err := hex.DecodeString(t)
		return err == nil && len(b) >= 32 && len(b) <= 100
	}
	return len(t) >= 100 && len(t) <= 4096 && !strings.ContainsAny(t, " \t\r\n")
}

// allow counts a send for a device, and says whether it is within perMinute.
func (r *relay) allow(device string) bool {
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	win := r.sent[device]
	if win == nil || now.Sub(win.start) > time.Minute {
		// Old windows go when a new one starts, so the map holds about a minute of devices.
		for k, v := range r.sent {
			if now.Sub(v.start) > time.Minute {
				delete(r.sent, k)
			}
		}
		win = &window{start: now}
		r.sent[device] = win
	}
	win.n++
	return win.n <= perMinute
}

func decode(w http.ResponseWriter, req *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 8<<10)).Decode(v); err != nil {
		http.Error(w, "the body is not the JSON expected", http.StatusBadRequest)
		return false
	}
	return true
}
