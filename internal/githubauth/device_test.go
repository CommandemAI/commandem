package githubauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestDeviceFlowAndVerify drives the whole flow against a mock GitHub: start ->
// poll (pending, then token) -> verify /user. No network, no real OAuth app.
func TestDeviceFlowAndVerify(t *testing.T) {
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/device/code":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code": "DEV", "user_code": "WXYZ-1234",
				"verification_uri": "https://github.com/login/device", "interval": 0, "expires_in": 900,
			})
		case "/token":
			polls++
			if polls < 2 {
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "authorization_pending"})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "gho_TOKEN"})
			}
		case "/user":
			if r.Header.Get("Authorization") == "Bearer gho_TOKEN" {
				_ = json.NewEncoder(w).Encode(map[string]any{"login": "octocat"})
			} else {
				w.WriteHeader(http.StatusUnauthorized)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	deviceCodeURL = srv.URL + "/device/code"
	accessTokenURL = srv.URL + "/token"
	userAPIURL = srv.URL + "/user"
	minPollInterval = 2 * time.Millisecond // don't wait real seconds

	ctx := context.Background()
	d, err := StartDeviceFlow(ctx, "client-id", "read:user")
	if err != nil || d.UserCode != "WXYZ-1234" {
		t.Fatalf("StartDeviceFlow: code=%q err=%v", d.UserCode, err)
	}
	tok, err := PollToken(ctx, "client-id", d)
	if err != nil || tok != "gho_TOKEN" {
		t.Fatalf("PollToken: tok=%q err=%v (polls=%d)", tok, err, polls)
	}
	if polls < 2 {
		t.Errorf("expected an authorization_pending then a token, polls=%d", polls)
	}
	login, err := VerifyToken(ctx, tok)
	if err != nil || login != "octocat" {
		t.Fatalf("VerifyToken: login=%q err=%v", login, err)
	}
	// A bad token is rejected, not silently accepted.
	if _, err := VerifyToken(ctx, "wrong"); err == nil {
		t.Error("VerifyToken must reject an invalid token")
	}
}

func TestStartDeviceFlowNeedsClientID(t *testing.T) {
	if _, err := StartDeviceFlow(context.Background(), "", "read:user"); err == nil {
		t.Error("StartDeviceFlow with no client id must error")
	}
}
