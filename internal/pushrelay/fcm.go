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
// credentials. It sends a data message only, the sealed notification: the app opens and shows it.
func newFCM(ctx context.Context, credentials []byte) (deliver, error) {
	creds, err := google.CredentialsFromJSON(ctx, credentials, "https://www.googleapis.com/auth/firebase.messaging")
	if err != nil || creds.ProjectID == "" {
		return nil, errors.New("push.fcm_credentials is not a Firebase service account's JSON")
	}
	return fcmDeliver(fmt.Sprintf(fcmEndpoint, creds.ProjectID), oauth2.NewClient(ctx, creds.TokenSource)), nil
}

func fcmDeliver(endpoint string, client *http.Client) deliver {
	return func(ctx context.Context, d device, in push.RelayRequest) (bool, error) {
		android := map[string]any{"priority": "NORMAL", "ttl": "3600s"}
		if in.High {
			android["priority"] = "HIGH"
		}
		if in.Collapse != "" {
			android["collapse_key"] = in.Collapse
		}
		body, _ := json.Marshal(map[string]any{"message": map[string]any{"token": d.Token, "data": map[string]string{"s": in.Sealed}, "android": android}})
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
		// A token FCM no longer knows: the app was removed, or its data cleared.
		for _, d := range e.Error.Details {
			if d.ErrorCode == "UNREGISTERED" {
				return true, nil
			}
		}
		if res.StatusCode == http.StatusNotFound {
			return true, nil
		}
		return false, fmt.Errorf("FCM refused: %s %s", res.Status, e.Error.Status)
	}
}
