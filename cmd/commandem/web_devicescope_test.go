package main

// TestWebHealthDiscloseDeviceScope is the RED/GREEN evidence for GET
// /api/health's new `device_scope` field (docs/design-web-client.md's
// "read-scoped devices must see actions disabled with the server's reason"
// requirement for the web client): a client needs to know ITS OWN
// effective dispatch power up front, before trying a mutating action and
// discovering a 403 per-button. RED before this field existed: the field
// was simply absent from the response, so `json:"device_scope"` decoded
// to the zero value "" for every caller, indistinguishable from an actual
// read-scoped device. GREEN now: the static token and a dispatch-scoped
// device both report "dispatch"; a read-scoped device reports "read".
import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestWebHealthDisclosesDeviceScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t) // newTestWebServer's static token is "test-web-token"
	readToken, dispatchToken := webRoutesDispatchScopeFixture(t)

	cases := []struct {
		name  string
		token string
		want  string
	}{
		{"static token", "test-web-token", "dispatch"},
		{"dispatch-scoped device", dispatchToken, "dispatch"},
		{"read-scoped device", readToken, "read"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := webReq(t, s, http.MethodGet, "/api/health", tc.token, "")
			if w.Code != http.StatusOK {
				t.Fatalf("health = %d, want 200; body=%s", w.Code, w.Body.String())
			}
			var resp struct {
				DeviceScope string `json:"device_scope"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode health response: %v; body=%s", err, w.Body.String())
			}
			if resp.DeviceScope != tc.want {
				t.Errorf("device_scope = %q, want %q (body=%s)", resp.DeviceScope, tc.want, w.Body.String())
			}
		})
	}
}

// TestWebHealthLegacyDeviceReportsDispatchScope proves the least-surprise
// back-compat rule (Device.Scope's doc comment, Mission 803) extends to
// this new field too: a device paired BEFORE per-device scoping shipped
// (Scope == "" on disk) must report "dispatch", never be silently
// downgraded to "read" by this additive health field.
func TestWebHealthLegacyDeviceReportsDispatchScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	legacyToken, _, err := mintDeviceTokenWithScope("legacy-device", "")
	if err != nil {
		t.Fatalf("mint legacy device: %v", err)
	}
	w := webReq(t, s, http.MethodGet, "/api/health", legacyToken, "")
	if w.Code != http.StatusOK {
		t.Fatalf("health = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		DeviceScope string `json:"device_scope"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode health response: %v", err)
	}
	if resp.DeviceScope != "dispatch" {
		t.Errorf("legacy device_scope = %q, want %q (least-surprise upgrade)", resp.DeviceScope, "dispatch")
	}
}
