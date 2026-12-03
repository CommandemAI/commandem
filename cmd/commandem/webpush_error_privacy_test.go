package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"
)

func TestWebPushSubscriptionErrorsKeepPrivateDetailsOutOfResponse(t *testing.T) {
	const private = "/synthetic-private-path/provider-detail"
	originalLimit := errPushSubscriptionLimit
	errPushSubscriptionLimit = fmt.Errorf("%s: %w", private, originalLimit)
	t.Cleanup(func() { errPushSubscriptionLimit = originalLimit })

	pm := &pushManager{subs: make([]webpush.Subscription, maxPushSubscriptions)}
	for _, tc := range []struct {
		name string
		sub  webpush.Subscription
		code int
		want string
	}{
		{"invalid", webpush.Subscription{Endpoint: "https://fixture.invalid" + private}, http.StatusBadRequest, "invalid subscription"},
		{"full", testSub("https://fixture.invalid/new"), http.StatusConflict,
			fmt.Sprintf("push subscription limit reached (%d); remove an unused subscription and retry", maxPushSubscriptions)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := json.Marshal(tc.sub)
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			pm.handleSubscribe(w, httptest.NewRequest(http.MethodPost, "/api/push/subscribe", bytes.NewReader(payload)))

			if strings.Contains(w.Body.String(), private) {
				t.Error("subscription response exposed private error detail")
			}
			var body map[string]string
			if w.Code != tc.code || json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body) != 1 || body["error"] != tc.want {
				t.Error("subscription response changed the status, error key or safe hint")
			}
		})
	}
}
