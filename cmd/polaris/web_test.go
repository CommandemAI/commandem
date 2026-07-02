package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestWebServer(t *testing.T, opts ...func(*webConfig)) *webServer {
	t.Helper()
	cfg := webConfig{
		Token:    "test-web-token",
		BinPath:  "/usr/bin/true",
		Interval: 5 * time.Second,
		Rate:     600,
		// Default-on so the existing dispatch-behavior tests exercise the
		// endpoint; the gating itself is covered by TestWebDispatchGated.
		AllowDispatch: true,
	}
	for _, o := range opts {
		o(&cfg)
	}
	return newWebServer(cfg)
}

func webReq(t *testing.T, s *webServer, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.RemoteAddr = "127.0.0.1:50000"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

// ---- HTML page served on / ----

func TestWebRootServesHTML(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	ct := w.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
	if !strings.Contains(w.Body.String(), "Polaris") {
		t.Error("HTML page should contain 'Polaris'")
	}
}

// ---- Auth required for the /api/* data + dispatch surface (401 without
// token). The static PWA shell (/, manifest, sw, icons) is deliberately
// public -- see TestWebPublicAssetsNoToken -- so it's not in this list.

func TestWebAuthRequired(t *testing.T) {
	s := newTestWebServer(t)
	paths := []struct {
		method string
		path   string
	}{
		{"GET", "/api/status"},
		{"GET", "/api/project"},
		{"GET", "/api/queue"},
		{"GET", "/api/roadmap"},
		{"POST", "/api/dispatch"},
	}
	for _, p := range paths {
		t.Run(p.method+" "+p.path, func(t *testing.T) {
			w := webReq(t, s, p.method, p.path, "", "")
			if w.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401 (no token)", w.Code)
			}
		})
	}
}

func TestWebWrongToken(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/status", "wrong-token", "")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 (wrong token)", w.Code)
	}
}

// ---- The PWA shell + install assets must be reachable WITHOUT a bearer
// token (the browser fetches the manifest/sw with no Authorization header;
// gating them breaks "Add to Home Screen" install). None carry project data.

func TestWebPublicAssetsNoToken(t *testing.T) {
	s := newTestWebServer(t)
	for _, path := range []string{
		"/", "/manifest.json", "/sw.js",
		"/icon-192.png", "/icon-512.png", "/apple-touch-icon.png",
	} {
		w := webReq(t, s, "GET", path, "", "") // no token
		if w.Code != http.StatusOK {
			t.Errorf("%s (no token): status = %d, want 200 (public)", path, w.Code)
		}
	}
}

// The generated icons must be real PNGs (valid magic) and the manifest must
// reference them (non-empty icons array) so the install is not iconless.
func TestWebIconsArePNG(t *testing.T) {
	s := newTestWebServer(t)
	pngMagic := []byte{0x89, 0x50, 0x4e, 0x47} // "\x89PNG"
	for _, path := range []string{"/icon-192.png", "/icon-512.png", "/apple-touch-icon.png"} {
		w := webReq(t, s, "GET", path, "", "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", path, w.Code)
		}
		if ct := w.Header().Get("Content-Type"); ct != "image/png" {
			t.Errorf("%s: Content-Type = %q, want image/png", path, ct)
		}
		if b := w.Body.Bytes(); len(b) < 4 || !bytes.Equal(b[:4], pngMagic) {
			t.Errorf("%s: body is not a PNG (magic %v)", path, w.Body.Bytes()[:min(4, len(w.Body.Bytes()))])
		}
	}

	w := webReq(t, s, "GET", "/manifest.json", "", "")
	var m map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest not valid JSON: %v", err)
	}
	icons, _ := m["icons"].([]interface{})
	if len(icons) == 0 {
		t.Error("manifest icons array is empty; install would be iconless")
	}
}

// ---- Healthz is unauthenticated ----

func TestWebHealthzUnauthenticated(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/healthz", "", "")
	if w.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", w.Code)
	}
}

// ---- Dispatch endpoint validates action ----

func TestWebDispatchMissingAction(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
		`{"project":"foo"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (missing action)", w.Code)
	}
}

func TestWebDispatchMissingProject(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
		`{"action":"ack"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (missing project)", w.Code)
	}
}

// A flag-like project name must be rejected before it reaches the argv
// (argument injection: it would otherwise be parsed as an option by the
// spawned `polaris <verb>`).
func TestWebDispatchRejectsFlagLikeProject(t *testing.T) {
	s := newTestWebServer(t)
	for _, proj := range []string{"--code", "-rf", "--clear"} {
		w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
			`{"action":"ack","project":"`+proj+`"}`)
		if w.Code != http.StatusBadRequest {
			t.Errorf("project %q: status = %d, want 400 (flag-like rejected)", proj, w.Code)
		}
	}
}

// Dispatch is opt-in: with AllowDispatch off, every mutating action is
// rejected with 403 before any argv is built, so the default LAN surface
// is status-only.
func TestWebDispatchGated(t *testing.T) {
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	for _, action := range []string{"ack", "snooze", "open", "run", "stop"} {
		w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
			`{"action":"`+action+`","project":"foo"}`)
		if w.Code != http.StatusForbidden {
			t.Errorf("action %q: status = %d, want 403 (dispatch disabled)", action, w.Code)
		}
	}
}

// The bearer-token length floor: a hard minimum always, a stronger one
// when dispatch is enabled.
func TestValidateWebToken(t *testing.T) {
	cases := []struct {
		name          string
		token         string
		allowDispatch bool
		wantErr       bool
	}{
		{"too short", "short", false, true},
		{"ok status-only", "0123456789abcdef0123", false, false},  // 20 chars >= 16
		{"weak for dispatch", "0123456789abcdef0123", true, true}, // 20 < 32
		{"strong for dispatch", strings.Repeat("a", 32), true, false},
		{"empty", "", false, true},
	}
	for _, c := range cases {
		err := validateWebToken(c.token, c.allowDispatch)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: validateWebToken(%q, %v) err=%v, wantErr=%v",
				c.name, c.token, c.allowDispatch, err, c.wantErr)
		}
	}
}

// ---- Unknown action returns error ----

func TestWebDispatchUnknownAction(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
		`{"action":"destroy","project":"foo"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (unknown action)", w.Code)
	}
	var resp webDispatchResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp.Error, "unknown action") {
		t.Errorf("error = %q, want mention of 'unknown action'", resp.Error)
	}
}

func TestWebDispatchInvalidJSON(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
		`{not json}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (bad JSON)", w.Code)
	}
}

// ---- Rate limiting ----

func TestWebRateLimitTrips(t *testing.T) {
	s := newTestWebServer(t, func(c *webConfig) { c.Rate = 2 })
	for i := 0; i < 3; i++ {
		w := webReq(t, s, "GET", "/", "test-web-token", "")
		if i < 2 && w.Code != http.StatusOK {
			t.Errorf("req %d: status = %d, want 200", i, w.Code)
		}
		if i == 2 && w.Code != http.StatusTooManyRequests {
			t.Errorf("req %d: status = %d, want 429", i, w.Code)
		}
	}
}

func TestWebRateLimitPerIPIsolation(t *testing.T) {
	s := newTestWebServer(t, func(c *webConfig) { c.Rate = 1 })
	// Exhaust from one IP.
	r1 := httptest.NewRequest("GET", "/", nil)
	r1.Header.Set("Authorization", "Bearer test-web-token")
	r1.RemoteAddr = "10.0.0.1:1"
	w1 := httptest.NewRecorder()
	s.ServeHTTP(w1, r1)
	if w1.Code != http.StatusOK {
		t.Fatalf("first req: status = %d, want 200", w1.Code)
	}
	// Second from same IP should be rate limited.
	r2 := httptest.NewRequest("GET", "/", nil)
	r2.Header.Set("Authorization", "Bearer test-web-token")
	r2.RemoteAddr = "10.0.0.1:2"
	w2 := httptest.NewRecorder()
	s.ServeHTTP(w2, r2)
	if w2.Code != http.StatusTooManyRequests {
		t.Errorf("second req same IP: status = %d, want 429", w2.Code)
	}
	// Different IP should succeed.
	r3 := httptest.NewRequest("GET", "/", nil)
	r3.Header.Set("Authorization", "Bearer test-web-token")
	r3.RemoteAddr = "10.0.0.2:1"
	w3 := httptest.NewRecorder()
	s.ServeHTTP(w3, r3)
	if w3.Code != http.StatusOK {
		t.Errorf("different IP: status = %d, want 200", w3.Code)
	}
}

// ---- 404 for unknown routes ----

func TestWebUnknownRoute(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/nonexistent", "test-web-token", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

// ---- Web Push endpoints ----

func TestWebPushKeyEndpoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // isolate the lazily-generated VAPID keypair
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/push/key", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var m map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m["key"] == "" {
		t.Error("push key endpoint returned no VAPID public key")
	}
}

func TestWebPushRequiresAuth(t *testing.T) {
	s := newTestWebServer(t)
	// The push data/subscription endpoints stay behind the bearer gate.
	for _, p := range []struct{ method, path string }{
		{"GET", "/api/push/key"},
		{"POST", "/api/push/subscribe"},
	} {
		w := webReq(t, s, p.method, p.path, "", "")
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without token = %d, want 401", p.method, p.path, w.Code)
		}
	}
}

// ---- PWA manifest ----

func TestWebManifestJSON(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/manifest.json", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	ct := w.Header().Get("Content-Type")
	if ct != "application/manifest+json" {
		t.Errorf("Content-Type = %q, want application/manifest+json", ct)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest is not valid JSON: %v", err)
	}
	if m["name"] != "Polaris" {
		t.Errorf("name = %v, want Polaris", m["name"])
	}
	if m["display"] != "standalone" {
		t.Errorf("display = %v, want standalone", m["display"])
	}
	if m["start_url"] != "/" {
		t.Errorf("start_url = %v, want /", m["start_url"])
	}
}

// ---- PWA service worker ----

func TestWebServiceWorkerJS(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/sw.js", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	ct := w.Header().Get("Content-Type")
	if ct != "application/javascript" {
		t.Errorf("Content-Type = %q, want application/javascript", ct)
	}
	body := w.Body.String()
	if !strings.Contains(body, "addEventListener") {
		t.Error("service worker should contain addEventListener")
	}
	if !strings.Contains(body, "fetch") {
		t.Error("service worker should contain fetch")
	}
}

// ---- Allowed actions list ----

func TestWebAllowedActions(t *testing.T) {
	for _, a := range []string{"ack", "snooze", "open", "run", "stop"} {
		if !webAllowedActions[a] {
			t.Errorf("action %q should be allowed", a)
		}
	}
	for _, a := range []string{"kill", "ask", "approve", "chat", "remove"} {
		if webAllowedActions[a] {
			t.Errorf("action %q should NOT be allowed", a)
		}
	}
}
