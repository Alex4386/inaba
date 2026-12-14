package pushrelay

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sideshow/apns2"

	"github.com/Alex4386/inaba/internal/push"
	"github.com/Alex4386/inaba/internal/pushseal"
	"github.com/Alex4386/inaba/internal/store"
)

// fakeAPNs records what the relay pushed, and answers reason (empty: sent).
type fakeAPNs struct {
	got     []*apns2.Notification
	sandbox []bool
	reason  string
}

func (f *fakeAPNs) push(_ context.Context, n *apns2.Notification, sandbox bool) (*apns2.Response, error) {
	f.got, f.sandbox = append(f.got, n), append(f.sandbox, sandbox)
	if f.reason != "" {
		return &apns2.Response{StatusCode: http.StatusGone, Reason: f.reason}, nil
	}
	return &apns2.Response{StatusCode: http.StatusOK}, nil
}

// newTestRelay is a relay with services, ringing the voip apps.
func newTestRelay(t *testing.T, services map[string]deliver, voip ...string) *httptest.Server {
	t.Helper()
	secret := make([]byte, 32)
	rand.Read(secret)
	return newTestRelayWith(t, secret, services, voip...)
}

// newTestRelayWith is newTestRelay with the secret given, so two relays open each other's handles.
func newTestRelayWith(t *testing.T, secret []byte, services map[string]deliver, voip ...string) *httptest.Server {
	t.Helper()
	h, err := newRelay(secret, services, voip)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, url, body string, header ...string) (*http.Response, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if len(header) == 2 {
		req.Header.Set(header[0], header[1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res, out
}

const deviceToken = "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"

func serverKey(t *testing.T) (ed25519.PrivateKey, string) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	return priv, base64.RawURLEncoding.EncodeToString(pub)
}

// register gets a handle for deviceToken, bound to the server whose public key is key.
func register(t *testing.T, relay, platform, token, key string) string {
	t.Helper()
	res, out := post(t, relay+"/v1/register", `{"platform":"`+platform+`","token":"`+token+`","sandbox":true,"server_key":"`+key+`"}`)
	h, _ := out["handle"].(string)
	if res.StatusCode != 200 || h == "" {
		t.Fatalf("register: %d %v", res.StatusCode, out)
	}
	return h
}

// signedSend sends body to the relay as a server holding key would.
func signedSend(t *testing.T, relay string, key ed25519.PrivateKey, body string) int {
	t.Helper()
	res, _ := post(t, relay+"/v1/send", body, push.SignatureHeader, push.Sign(key, time.Now(), []byte(body)))
	return res.StatusCode
}

func TestAServersNotificationReachesTheDeviceSealed(t *testing.T) {
	apns := &fakeAPNs{}
	relay := newTestRelay(t, map[string]deliver{"apns": apnsDeliver("me.alex4386.inaba.yoke", apns.push)})
	priv, pub := serverKey(t)
	handle := register(t, relay.URL, "apns", deviceToken, pub)
	if strings.Contains(handle, deviceToken[:16]) {
		t.Fatal("the handle shows the token")
	}
	// A server sends through it as push.NewRelay does, and the device opens what it gets.
	key, _ := ecdh.X25519().GenerateKey(rand.Reader)
	d := store.PushDevice{Platform: "apns", Endpoint: handle, Relay: relay.URL, P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())}
	if err := push.NewRelay(priv, func(string) bool { return true }).Send(context.Background(), d, push.Message{Title: "Needs you", Body: "Allow it?", Tag: "t1", High: true}); err != nil {
		t.Fatal(err)
	}
	if len(apns.got) != 1 {
		t.Fatalf("%d pushes", len(apns.got))
	}
	n := apns.got[0]
	if n.DeviceToken != deviceToken || n.Topic != "me.alex4386.inaba.yoke" || !apns.sandbox[0] || n.Priority != apns2.PriorityHigh || n.CollapseID != "t1" {
		t.Fatalf("pushed %+v sandbox %v", n, apns.sandbox[0])
	}
	payload := n.Payload.([]byte)
	if bytes.Contains(payload, []byte("Needs you")) || !bytes.Contains(payload, []byte(`"mutable-content":1`)) {
		t.Fatalf("payload %s", payload)
	}
	var p struct{ S string }
	json.Unmarshal(payload, &p)
	sealed, _ := base64.RawURLEncoding.DecodeString(p.S)
	if plain, err := pushseal.Open(key, sealed); err != nil || !bytes.Contains(plain, []byte("Needs you")) {
		t.Fatalf("the device opened %q, %v", plain, err)
	}
}

// Anyone may speak the protocol; only the server the device chose may send to it.
func TestOnlyTheServerTheDeviceChoseMaySend(t *testing.T) {
	apns := &fakeAPNs{}
	relay := newTestRelay(t, map[string]deliver{"apns": apnsDeliver("t", apns.push)})
	priv, pub := serverKey(t)
	impostor, _ := serverKey(t)
	handle := register(t, relay.URL, "apns", deviceToken, pub)
	body := `{"handle":"` + handle + `","sealed":"x"}`

	if res, _ := post(t, relay.URL+"/v1/send", body); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unsigned: %d", res.StatusCode)
	}
	if got := signedSend(t, relay.URL, impostor, body); got != http.StatusUnauthorized {
		t.Fatalf("another server's key: %d", got)
	}
	// A signature is for the body it came with, and for a few minutes only.
	sig := push.Sign(priv, time.Now(), []byte(body))
	if res, _ := post(t, relay.URL+"/v1/send", `{"handle":"`+handle+`","sealed":"y"}`, push.SignatureHeader, sig); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("another body: %d", res.StatusCode)
	}
	old := push.Sign(priv, time.Now().Add(-clockSkew-time.Minute), []byte(body))
	if res, _ := post(t, relay.URL+"/v1/send", body, push.SignatureHeader, old); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("an old signature: %d", res.StatusCode)
	}
	if len(apns.got) != 0 {
		t.Fatalf("pushed for an impostor: %d", len(apns.got))
	}
	if got := signedSend(t, relay.URL, priv, body); got != 200 {
		t.Fatalf("the right server: %d", got)
	}
}

func TestTheRelayRefusesWhatIsNotItsOwn(t *testing.T) {
	apns := &fakeAPNs{}
	relay := newTestRelay(t, map[string]deliver{"apns": apnsDeliver("t", apns.push)})
	priv, pub := serverKey(t)
	for name, body := range map[string]string{
		"fcm, not set up": `{"platform":"fcm","token":"` + strings.Repeat("f", 152) + `","server_key":"` + pub + `"}`,
		"a bad token":     `{"platform":"apns","token":"not hex","server_key":"` + pub + `"}`,
		"no server key":   `{"platform":"apns","token":"` + deviceToken + `"}`,
	} {
		if res, _ := post(t, relay.URL+"/v1/register", body); res.StatusCode != 400 {
			t.Fatalf("%s: %d", name, res.StatusCode)
		}
	}
	// A handle another relay (or anyone) made is gone, as far as the server is concerned.
	if got := signedSend(t, relay.URL, priv, `{"handle":"bm90IG91cnM","sealed":"x"}`); got != http.StatusGone {
		t.Fatalf("foreign handle: %d", got)
	}
	handle := register(t, relay.URL, "apns", deviceToken, pub)
	// APNs saying the app is gone reaches the server as gone, so it drops the device.
	apns.reason = apns2.ReasonUnregistered
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"x"}`); got != http.StatusGone {
		t.Fatalf("unregistered: %d", got)
	}
	apns.reason = ""
	// A flood to one device stops at perMinute, however many handles it has.
	other := register(t, relay.URL, "apns", deviceToken, pub)
	var last int
	for i := range perMinute + 1 {
		h := handle
		if i%2 == 1 {
			h = other
		}
		last = signedSend(t, relay.URL, priv, `{"handle":"`+h+`","sealed":"x"}`)
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("after %d: %d", perMinute+1, last)
	}
}

func TestFCMGetsADataMessageOnly(t *testing.T) {
	var got map[string]map[string]any
	gone := "" // the error FCM answers with, none when empty
	fcm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		switch {
		case strings.Contains(gone, "NOT_FOUND"):
			w.WriteHeader(http.StatusNotFound)
		case strings.Contains(gone, "PERMISSION_DENIED"):
			w.WriteHeader(http.StatusForbidden)
		case gone != "":
			w.WriteHeader(http.StatusBadRequest)
		}
		w.Write([]byte(gone))
	}))
	defer fcm.Close()
	relay := newTestRelay(t, map[string]deliver{"fcm": fcmDeliver(fcm.URL, fcm.Client())})
	priv, pub := serverKey(t)
	token := strings.Repeat("f", 152)
	handle := register(t, relay.URL, "fcm", token, pub)
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"c2VhbGVk","high":true,"collapse":"t1"}`); got != 200 {
		t.Fatalf("send: %d", got)
	}
	m := got["message"]
	android := m["android"].(map[string]any)
	if m["token"] != token || m["data"].(map[string]any)["s"] != "c2VhbGVk" || m["notification"] != nil || android["priority"] != "HIGH" || android["collapse_key"] != nil {
		t.Fatalf("sent %v", m)
	}
	// Not asked high, it goes at high all the same: every one is shown.
	if code := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"c2VhbGVk"}`); code != 200 {
		t.Fatalf("send: %d", code)
	}
	if p := got["message"]["android"].(map[string]any)["priority"]; p != "HIGH" {
		t.Fatalf("not high: %v", p)
	}
	// A Live Activity's state is the same data message, its event in "a", for the app's Live Update; a notification has none.
	if data := got["message"]["data"].(map[string]any); data["a"] != nil {
		t.Fatalf("a notification with an event: %v", data)
	}
	// High only when asked: the app shows nothing for one unpinned, and FCM lowers an app whose high ones show nothing.
	for _, c := range []struct {
		event, high, priority string
	}{{"update", "false", "NORMAL"}, {"update", "true", "HIGH"}, {"end", "true", "HIGH"}} {
		if code := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"c2VhbGVk","activity":"`+c.event+`","high":`+c.high+`}`); code != 200 {
			t.Fatalf("%s: %d", c.event, code)
		}
		m := got["message"]
		if data := m["data"].(map[string]any); data["a"] != c.event || data["s"] != "c2VhbGVk" || len(data) != 2 || m["notification"] != nil || m["android"].(map[string]any)["priority"] != c.priority {
			t.Fatalf("%v: sent %v", c, m)
		}
	}
	for _, reply := range []string{
		`{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`,
		`{"error":{"status":"PERMISSION_DENIED","details":[{"errorCode":"SENDER_ID_MISMATCH"}]}}`,
	} {
		gone = reply
		if code := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"x"}`); code != http.StatusGone {
			t.Fatalf("%s: %d", reply, code)
		}
	}
	// A request FCM will not take says nothing of the device: not gone.
	gone = `{"error":{"status":"INVALID_ARGUMENT","details":[{"errorCode":"INVALID_ARGUMENT"}]}}`
	if code := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"x"}`); code == http.StatusGone {
		t.Fatalf("invalid argument taken as gone")
	}
}

// A Live Activity push goes to the activity's topic with only the sealed state in it.
func TestALiveActivityGetsItsSealedStateOnly(t *testing.T) {
	apns := &fakeAPNs{}
	relay := newTestRelay(t, map[string]deliver{"apns": apnsDeliver("me.alex4386.inaba.yoke", apns.push), "fcm": func(context.Context, device, push.RelayRequest) (bool, error) { return false, nil }})
	priv, pub := serverKey(t)
	handle := register(t, relay.URL, "apns", deviceToken, pub)
	key, _ := ecdh.X25519().GenerateKey(rand.Reader)
	d := store.PushDevice{Platform: "apns", Relay: relay.URL, P256dh: base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())}
	sender := push.NewRelay(priv, func(string) bool { return true }).(push.ActivitySender)
	for i, c := range []struct {
		event    string
		high     bool
		priority int
		date     string
	}{{"update", false, apns2.PriorityLow, "stale-date"}, {"end", true, apns2.PriorityHigh, "dismissal-date"}} {
		if err := sender.SendActivity(context.Background(), d, handle, c.event, []byte(`{"phase":"working","at":1}`), c.high, time.Unix(1700000000+int64(i), 0)); err != nil {
			t.Fatal(err)
		}
		n := apns.got[i]
		if n.Topic != "me.alex4386.inaba.yoke.push-type.liveactivity" || n.PushType != apns2.PushTypeLiveActivity || n.Priority != c.priority || n.CollapseID != "" {
			t.Fatalf("%s: pushed %+v", c.event, n)
		}
		var p struct {
			APS map[string]json.RawMessage `json:"aps"`
		}
		payload := n.Payload.([]byte)
		json.Unmarshal(payload, &p)
		var state struct{ Sealed string }
		json.Unmarshal(p.APS["content-state"], &state)
		sealed, _ := base64.RawURLEncoding.DecodeString(state.Sealed)
		if string(p.APS["event"]) != `"`+c.event+`"` || string(p.APS["timestamp"]) != fmt.Sprint(1700000000+i) || p.APS[c.date] == nil || len(p.APS) != 4 || bytes.Contains(payload, []byte("working")) {
			t.Fatalf("%s: payload %s", c.event, payload)
		}
		if plain, err := pushseal.Open(key, sealed); err != nil || string(plain) != `{"phase":"working","at":1}` {
			t.Fatalf("%s: the widget opened %q, %v", c.event, plain, err)
		}
	}
	// Anything else is refused, to an FCM device too.
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"x","activity":"start"}`); got != http.StatusBadRequest {
		t.Fatalf("start: %d", got)
	}
	fcm := register(t, relay.URL, "fcm", strings.Repeat("f", 152), pub)
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+fcm+`","sealed":"x","activity":"start"}`); got != http.StatusBadRequest {
		t.Fatalf("fcm: %d", got)
	}
}

// The watch app has its own topic; a handle made before apps were told apart is the phone's.
func TestAWatchHandlePushesToTheWatchTopic(t *testing.T) {
	apns := &fakeAPNs{}
	secret := make([]byte, 32)
	rand.Read(secret)
	h, err := newRelay(secret, map[string]deliver{"apns": apnsDeliver("me.alex4386.inaba.yoke", apns.push), "fcm": func(context.Context, device, push.RelayRequest) (bool, error) { return false, nil }}, nil)
	if err != nil {
		t.Fatal(err)
	}
	relay := httptest.NewServer(h)
	defer relay.Close()
	priv, pub := serverKey(t)
	res, out := post(t, relay.URL+"/v1/register", `{"platform":"apns","token":"`+deviceToken+`","server_key":"`+pub+`","app":"watch"}`)
	watch, _ := out["handle"].(string)
	if res.StatusCode != 200 || watch == "" {
		t.Fatalf("register the watch: %d %v", res.StatusCode, out)
	}
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+watch+`","sealed":"x"}`); got != 200 || apns.got[0].Topic != "me.alex4386.inaba.yoke.watch" || apns.got[0].PushType != apns2.PushTypeAlert {
		t.Fatalf("watch: %d %+v", got, apns.got)
	}
	// A Live Activity is the phone's alone.
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+watch+`","sealed":"x","activity":"update"}`); got != http.StatusBadRequest {
		t.Fatalf("activity to the watch: %d", got)
	}

	// A handle sealed with no app, as relays before this one made, still goes to the phone's topic.
	plain, _ := json.Marshal(map[string]any{"p": "apns", "t": deviceToken, "k": mustKey(t, pub), "e": time.Now().Add(time.Hour).Unix()})
	block, _ := aes.NewCipher(secret)
	gcm, _ := cipher.NewGCM(block)
	nonce := make([]byte, gcm.NonceSize())
	old := base64.RawURLEncoding.EncodeToString(gcm.Seal(nonce, nonce, plain, []byte(handleAD)))
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+old+`","sealed":"x"}`); got != 200 || apns.got[1].Topic != "me.alex4386.inaba.yoke" {
		t.Fatalf("old handle: %d %+v", got, apns.got)
	}

	for name, body := range map[string]string{
		"an unknown app": `{"platform":"apns","token":"` + deviceToken + `","server_key":"` + pub + `","app":"tv"}`,
		"a watch on fcm": `{"platform":"fcm","token":"` + strings.Repeat("f", 152) + `","server_key":"` + pub + `","app":"watch"}`,
	} {
		if res, _ := post(t, relay.URL+"/v1/register", body); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: %d", name, res.StatusCode)
		}
	}
}

func mustKey(t *testing.T, b64 string) []byte {
	t.Helper()
	k, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// A state's timestamp is the server's, unless it is unset or ahead of the relay's clock, which would hold back the next.
func TestActivityTimestamp(t *testing.T) {
	now := time.Unix(1700000000, 0)
	for _, c := range []struct{ at, want int64 }{{0, 1700000000}, {1699999990, 1699999990}, {1700000060, 1700000060}, {1700000061, 1700000000}} {
		var p struct{ APS struct{ Timestamp int64 } }
		json.Unmarshal(activityPayload(push.RelayRequest{Activity: "update", At: c.at}, now), &p)
		if p.APS.Timestamp != c.want {
			t.Fatalf("at %d: %d", c.at, p.APS.Timestamp)
		}
	}
}

// A withdrawal reaches the phone's app as a push that shows nothing and wakes it, in "w"; the watch's
// is let be. It is signed and counted as a notification is.
func TestAWithdrawalShowsNothing(t *testing.T) {
	apns := &fakeAPNs{}
	var got map[string]map[string]any
	fcm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { json.NewDecoder(r.Body).Decode(&got) }))
	defer fcm.Close()
	relay := newTestRelay(t, map[string]deliver{"apns": apnsDeliver("me.alex4386.inaba.yoke", apns.push), "fcm": fcmDeliver(fcm.URL, fcm.Client())})
	priv, pub := serverKey(t)
	withdraw := func(body string, key ed25519.PrivateKey) int {
		res, _ := post(t, relay.URL+"/v1/withdraw", body, push.SignatureHeader, push.Sign(key, time.Now(), []byte(body)))
		return res.StatusCode
	}
	phone := register(t, relay.URL, "apns", deviceToken, pub)
	if code := withdraw(`{"handle":"`+phone+`","sealed":"c2VhbGVk","high":true,"collapse":"t1/input.needed"}`, priv); code != 200 {
		t.Fatalf("apns: %d", code)
	}
	n := apns.got[0]
	payload := string(n.Payload.([]byte))
	if n.PushType != apns2.PushTypeBackground || n.Priority != apns2.PriorityLow || n.CollapseID != "" || n.Topic != "me.alex4386.inaba.yoke" ||
		payload != `{"aps":{"content-available":1},"w":"c2VhbGVk"}` {
		t.Fatalf("apns: %+v %s", n, payload)
	}
	android := register(t, relay.URL, "fcm", strings.Repeat("f", 152), pub)
	if code := withdraw(`{"handle":"`+android+`","sealed":"c2VhbGVk","high":true}`, priv); code != 200 {
		t.Fatalf("fcm: %d", code)
	}
	if data := got["message"]["data"].(map[string]any); data["w"] != "c2VhbGVk" || len(data) != 1 || got["message"]["android"].(map[string]any)["priority"] != "NORMAL" {
		t.Fatalf("fcm: %v", got["message"])
	}
	res, out := post(t, relay.URL+"/v1/register", `{"platform":"apns","token":"`+deviceToken+`","server_key":"`+pub+`","app":"watch"}`)
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	if code := withdraw(`{"handle":"`+out["handle"].(string)+`","sealed":"x"}`, priv); code != http.StatusNoContent || len(apns.got) != 1 {
		t.Fatalf("watch: %d, %d pushes", code, len(apns.got))
	}
	// A wake after a restart is delivered now or not at all; a withdrawal is kept an hour.
	if n.Expiration.Before(time.Now().Add(time.Hour-time.Minute)) || got["message"]["android"].(map[string]any)["ttl"] != "3600s" {
		t.Fatalf("kept: %v, %v", n.Expiration, got["message"]["android"])
	}
	if code := withdraw(`{"handle":"`+phone+`","sealed":"x","once":true}`, priv); code != 200 || apns.got[1].Expiration.After(time.Now()) {
		t.Fatalf("apns once: %d %+v", code, apns.got)
	}
	if code := withdraw(`{"handle":"`+android+`","sealed":"x","once":true}`, priv); code != 200 || got["message"]["android"].(map[string]any)["ttl"] != "0s" {
		t.Fatalf("fcm once: %d %v", code, got["message"])
	}
	impostor, _ := serverKey(t)
	if code := withdraw(`{"handle":"`+phone+`","sealed":"x"}`, impostor); code != http.StatusUnauthorized {
		t.Fatalf("another server: %d", code)
	}
	last := 0
	for range perMinute {
		last = withdraw(`{"handle":"`+phone+`","sealed":"x"}`, priv)
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("a flood: %d", last)
	}
}

const voipApp = "me.alex4386.utils.scr01tray"

// registerVoIP gets a handle that rings voipApp on deviceToken, or fails with the status the relay answered.
func registerVoIP(t *testing.T, relay, key string) string {
	t.Helper()
	res, out := post(t, relay+"/v1/register", `{"platform":"apns","token":"`+deviceToken+`","sandbox":true,"server_key":"`+key+`","app":"voip:`+voipApp+`"}`)
	h, _ := out["handle"].(string)
	if res.StatusCode != 200 || h == "" {
		t.Fatalf("register voip: %d %v", res.StatusCode, out)
	}
	return h
}

// A call rings the other app at once, with its sealed call and nothing else, whatever the server asked.
func TestAVoIPHandleRingsTheAppWithItsSealedCall(t *testing.T) {
	apns := &fakeAPNs{}
	relay := newTestRelay(t, map[string]deliver{"apns": apnsDeliver("me.alex4386.inaba.yoke", apns.push)}, voipApp)
	priv, pub := serverKey(t)
	handle := registerVoIP(t, relay.URL, pub)
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"c2VhbGVk","collapse":"c1"}`); got != 200 {
		t.Fatalf("send: %d", got)
	}
	if len(apns.got) != 1 {
		t.Fatalf("%d pushes", len(apns.got))
	}
	n := apns.got[0]
	if n.DeviceToken != deviceToken || n.Topic != voipApp+".voip" || n.PushType != apns2.PushTypeVOIP || n.Priority != apns2.PriorityHigh ||
		n.Expiration.After(time.Now()) || n.CollapseID != "" || !apns.sandbox[0] {
		t.Fatalf("pushed %+v sandbox %v", n, apns.sandbox[0])
	}
	if payload := string(n.Payload.([]byte)); payload != `{"s":"c2VhbGVk"}` {
		t.Fatalf("payload %s", payload)
	}
}

func TestTheRelayRingsOnlyTheAppsItLists(t *testing.T) {
	apns := &fakeAPNs{}
	relay := newTestRelay(t, map[string]deliver{"apns": apnsDeliver("t", apns.push), "fcm": func(context.Context, device, push.RelayRequest) (bool, error) { return false, nil }}, voipApp)
	_, pub := serverKey(t)
	for name, body := range map[string]string{
		"an app it does not list": `{"platform":"apns","token":"` + deviceToken + `","server_key":"` + pub + `","app":"voip:com.example.other"}`,
		"on fcm":                  `{"platform":"fcm","token":"` + strings.Repeat("f", 152) + `","server_key":"` + pub + `","app":"voip:` + voipApp + `"}`,
		"no bundle id":            `{"platform":"apns","token":"` + deviceToken + `","server_key":"` + pub + `","app":"voip:"}`,
		"the bare bundle id":      `{"platform":"apns","token":"` + deviceToken + `","server_key":"` + pub + `","app":"` + voipApp + `"}`,
	} {
		if res, _ := post(t, relay.URL+"/v1/register", body); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: %d", name, res.StatusCode)
		}
	}
}

// Every VoIP push must report a call, so a silent withdrawal has nothing to go out as; nor has a Live Activity.
func TestAVoIPHandleTakesNoWithdrawalOrActivity(t *testing.T) {
	apns := &fakeAPNs{}
	relay := newTestRelay(t, map[string]deliver{"apns": apnsDeliver("t", apns.push)}, voipApp)
	priv, pub := serverKey(t)
	handle := registerVoIP(t, relay.URL, pub)
	body := `{"handle":"` + handle + `","sealed":"x"}`
	if res, _ := post(t, relay.URL+"/v1/withdraw", body, push.SignatureHeader, push.Sign(priv, time.Now(), []byte(body))); res.StatusCode != http.StatusNoContent {
		t.Fatalf("withdraw: %d", res.StatusCode)
	}
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"x","activity":"update"}`); got != http.StatusBadRequest {
		t.Fatalf("activity: %d", got)
	}
	if len(apns.got) != 0 {
		t.Fatalf("%d pushes", len(apns.got))
	}
}

// Taking an app off the list ends its handles: the server hears gone and forgets them.
func TestAVoIPHandleEndsWhenItsAppIsNoLongerListed(t *testing.T) {
	apns := &fakeAPNs{}
	secret := make([]byte, 32)
	rand.Read(secret)
	services := map[string]deliver{"apns": apnsDeliver("t", apns.push)}
	before := newTestRelayWith(t, secret, services, voipApp)
	after := newTestRelayWith(t, secret, services)
	priv, pub := serverKey(t)
	handle := registerVoIP(t, before.URL, pub)
	if got := signedSend(t, after.URL, priv, `{"handle":"`+handle+`","sealed":"x"}`); got != http.StatusGone || len(apns.got) != 0 {
		t.Fatalf("send: %d, %d pushes", got, len(apns.got))
	}
	// The phone's handles from the same relay are not touched.
	if got := signedSend(t, after.URL, priv, `{"handle":"`+register(t, before.URL, "apns", deviceToken, pub)+`","sealed":"x"}`); got != 200 {
		t.Fatalf("the phone's: %d", got)
	}
}

func TestAVoIPPushGoneIsGone(t *testing.T) {
	apns := &fakeAPNs{reason: apns2.ReasonUnregistered}
	relay := newTestRelay(t, map[string]deliver{"apns": apnsDeliver("t", apns.push)}, voipApp)
	priv, pub := serverKey(t)
	handle := registerVoIP(t, relay.URL, pub)
	if got := signedSend(t, relay.URL, priv, `{"handle":"`+handle+`","sealed":"x"}`); got != http.StatusGone {
		t.Fatalf("unregistered: %d", got)
	}
}
