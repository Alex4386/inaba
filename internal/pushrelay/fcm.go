package pushrelay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/Alex4386/inaba/internal/push"
)

// fcmEndpoint is FCM's HTTP v1 send, for a project; a variable, so tests point it elsewhere.
var fcmEndpoint = "https://fcm.googleapis.com/v1/projects/%s/messages:send"

// newFCM delivers to the Android app through Firebase Cloud Messaging, as the service account in
// credentials. It sends a data message only, the sealed notification: the app opens and shows it;
// a Live Activity's state comes the same way, with "a" its event.
//
// A notification goes at high priority: each one ends as a notification the app shows, which is what
// FCM asks high priority for, and a normal one waits out Doze, a finished turn told hours late. A Live
// Activity's state goes at high priority only when the server asks it to (its phase changed: it works
// again, waits, needs the person, or the turn ended), which the shown Live Update then shows; FCM
// lowers an app whose high-priority messages show nothing. Counts, words and titles, which the server
// holds to one each ten seconds, wait out Doze as APNs's priority 5 does. None
// has a collapse key: FCM keeps four at most for a device, and more lose messages kept while it is
// offline; the app folds repeats itself, by the tag inside the sealed message, which Google then
// does not see either. A withdrawal comes in "w", at normal priority.
func newFCM(ctx context.Context, credentials []byte) (deliver, error) {
	creds, err := google.CredentialsFromJSON(ctx, credentials, "https://www.googleapis.com/auth/firebase.messaging")
	if err != nil || creds.ProjectID == "" {
		return nil, errors.New("push.relay.serve.fcm.credentials is not a Firebase service account's JSON")
	}
	return fcmDeliver(fmt.Sprintf(fcmEndpoint, creds.ProjectID), oauth2.NewClient(ctx, creds.TokenSource)), nil
}

func fcmDeliver(endpoint string, client *http.Client) deliver {
	return func(ctx context.Context, d device, in push.RelayRequest) (bool, error) {
		priority := "HIGH"
		if (in.Activity != "" && !in.High) || in.Withdraw {
			priority = "NORMAL"
		}
		android := map[string]any{"priority": priority, "ttl": "3600s"}
		// Delivered now or dropped, as FCM does with a time to live of 0.
		if in.Once {
			android["ttl"] = "0s"
		}
		data := map[string]string{"s": in.Sealed}
		// Notifications to remove, in "w" so an older app, which shows what is in "s", skips it; at normal
		// priority, as it shows nothing, and FCM lowers an app whose high-priority messages show nothing.
		if in.Withdraw {
			data = map[string]string{"w": in.Sealed}
		}
		// A followed turn's state ("update" or "end"), which the app shows as its Live Update rather than a notification.
		if in.Activity != "" {
			data["a"] = in.Activity
		}
		body, _ := json.Marshal(map[string]any{"message": map[string]any{"token": d.Token, "data": data, "android": android}})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return false, err
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			return false, err
		}
		defer res.Body.Close()
		if res.StatusCode < 300 {
			return false, nil
		}
		var e struct {
			Error struct {
				Status  string `json:"status"`
				Details []struct {
					ErrorCode string `json:"errorCode"`
				} `json:"details"`
			} `json:"error"`
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<10))
		_ = json.Unmarshal(b, &e)
		// A token FCM no longer knows (the app was removed, or its data cleared), or one of another
		// Firebase project, which this relay can never reach. Not INVALID_ARGUMENT, also a request FCM
		// will not take, which says nothing of the device.
		for _, d := range e.Error.Details {
			if d.ErrorCode == "UNREGISTERED" || d.ErrorCode == "SENDER_ID_MISMATCH" {
				return true, nil
			}
		}
		if res.StatusCode == http.StatusNotFound {
			return true, nil
		}
		return false, fmt.Errorf("FCM refused: %s %s", res.Status, e.Error.Status)
	}
}
