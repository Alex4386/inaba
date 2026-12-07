package pushrelay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/sideshow/apns2"

	"github.com/Alex4386/inaba/internal/push"
)

// apnsPush sends one notification to APNs, production or sandbox; a parameter, so tests need no Apple.
type apnsPush func(ctx context.Context, n *apns2.Notification, sandbox bool) (*apns2.Response, error)

// uuidPattern is apns-id's form; anything else is left for APNs to make one.
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// apnsDeliver delivers to the iOS app, topic being its bundle id. What APNs carries is a stand-in
// alert and the sealed notification; the app's notification extension opens it and shows the real one.
func apnsDeliver(topic string, send apnsPush) deliver {
	return func(ctx context.Context, d device, in push.RelayRequest) (bool, error) {
		payload, _ := json.Marshal(map[string]any{
			// What shows if the extension cannot open it: "New notification", in the app's language.
			"aps": map[string]any{"alert": map[string]any{"loc-key": "New notification"}, "mutable-content": 1, "sound": "default"},
			"s":   in.Sealed,
		})
		n := &apns2.Notification{DeviceToken: d.Token, Topic: topic, Payload: payload, PushType: apns2.PushTypeAlert,
			Priority: apns2.PriorityLow, Expiration: time.Now().Add(time.Hour)}
		if in.High {
			n.Priority = apns2.PriorityHigh
		}
		if len(in.Collapse) <= 64 {
			n.CollapseID = in.Collapse
		}
		if !d.Apart && uuidPattern.MatchString(in.ID) {
			n.ApnsID = in.ID
		}
		res, err := send(ctx, n, d.Sandbox)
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
}
