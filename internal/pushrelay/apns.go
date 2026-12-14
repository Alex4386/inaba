package pushrelay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/sideshow/apns2"

	"github.com/Alex4386/inaba/internal/push"
)

// apnsPush sends one notification to APNs, production or sandbox; a parameter, so tests need no Apple.
type apnsPush func(ctx context.Context, n *apns2.Notification, sandbox bool) (*apns2.Response, error)

// apnsDeliver delivers to the iOS app, topic being its bundle id, or to the watch app, topic+".watch". What APNs carries is a stand-in
// alert and the sealed notification; the app's notification extension opens it and shows the real one.
// A "voip:" handle's app is rung instead, as a PushKit call to its own bundle id's ".voip" topic.
func apnsDeliver(topic string, send apnsPush) deliver {
	return func(ctx context.Context, d device, in push.RelayRequest) (bool, error) {
		if id, ok := strings.CutPrefix(d.App, "voip:"); ok {
			// A call: PushKit wakes the app, which must report it to CallKit at once. No alert, the sealed
			// call alone. Now or never at high priority, whatever was asked: a call rung late is worse than none.
			payload, _ := json.Marshal(map[string]any{"s": in.Sealed})
			n := &apns2.Notification{DeviceToken: d.Token, Topic: id + ".voip", Payload: payload, PushType: apns2.PushTypeVOIP,
				Priority: apns2.PriorityHigh, Expiration: time.Now()}
			return apnsResult(send(ctx, n, d.Sandbox))
		}
		payload, _ := json.Marshal(map[string]any{
			// What shows if the extension cannot open it: "New notification", in the app's language.
			"aps": map[string]any{"alert": map[string]any{"loc-key": "New notification"}, "mutable-content": 1, "sound": "default"},
			"s":   in.Sealed,
		})
		t := topic
		if d.App == "watch" {
			t += ".watch"
		}
		n := &apns2.Notification{DeviceToken: d.Token, Topic: t, Payload: payload, PushType: apns2.PushTypeAlert,
			Priority: apns2.PriorityLow, Expiration: time.Now().Add(time.Hour)}
		if in.Activity != "" {
			n.Topic, n.PushType, n.Payload = topic+".push-type.liveactivity", apns2.PushTypeLiveActivity, activityPayload(in, time.Now())
			in.Collapse = ""
		}
		// A background push, which wakes the app to remove what it shows: no alert, so nothing is shown, and
		// priority 5, the only one APNs takes for one.
		if in.Withdraw {
			n.PushType = apns2.PushTypeBackground
			n.Payload, _ = json.Marshal(map[string]any{"aps": map[string]any{"content-available": 1}, "w": in.Sealed})
		}
		if in.High {
			n.Priority = apns2.PriorityHigh
		}
		// Not kept for a device that is offline: an expiration that has passed (apns2 sends no header for 0,
		// which APNs would take as keep).
		if in.Once {
			n.Expiration = time.Now()
		}
		if len(in.Collapse) <= 64 {
			n.CollapseID = in.Collapse
		}
		return apnsResult(send(ctx, n, d.Sandbox))
	}
}

// apnsResult is what APNs answered as deliver says it: gone when APNs no longer knows the device.
func apnsResult(res *apns2.Response, err error) (gone bool, _ error) {
	switch {
	case err != nil:
		return false, err
	case res.StatusCode == http.StatusGone || res.Reason == apns2.ReasonBadDeviceToken || res.Reason == apns2.ReasonUnregistered:
		return true, nil
	case !res.Sent():
		return false, fmt.Errorf("APNs refused: %d %s", res.StatusCode, res.Reason)
	}
	return false, nil
}

// activityStale is how long a Live Activity's last state holds: past it the system shows it as out of
// date, and an ended one leaves the Lock Screen.
const activityStale = 15 * time.Minute

// activityPayload is a Live Activity push: its state is the sealed one alone, which the app's widget
// opens, so APNs carries no word of the thread.
func activityPayload(in push.RelayRequest, now time.Time) []byte {
	// The server's time for the state, so one held up on the way is not taken over a later one; not
	// one in the future, which would hold back the activity's next states.
	stamp := now.Unix()
	if in.At > 0 && in.At <= stamp+60 {
		stamp = in.At
	}
	aps := map[string]any{"timestamp": stamp, "event": in.Activity, "content-state": map[string]any{"sealed": in.Sealed}}
	if in.Activity == "end" {
		aps["dismissal-date"] = now.Add(activityStale).Unix()
	} else {
		aps["stale-date"] = now.Add(activityStale).Unix()
	}
	payload, _ := json.Marshal(map[string]any{"aps": aps})
	return payload
}
