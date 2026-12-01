package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/theme"
)

func TestMobileInteractionImportRequiresPairedDeviceAndKeepsContentFreeOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t)
	token, _, err := mintDeviceToken("test phone")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	body := fmt.Sprintf(`{"events":[
		{"schema_version":1,"event_id":"mob-chat-1","family":"mobile","stage":"chat_stream_finished","outcome":"success","observed_at":%q,"elapsed_ms":20,"session_id":"session-1","turn_id":"turn-1","device_id":"ios-device-1","producer":"ios_app","redaction":"content-free","text":"SECRET-CANARY"},
		{"schema_version":1,"event_id":"mob-chat-1","family":"mobile","stage":"chat_send_started","observed_at":%q,"session_id":"session-1","turn_id":"turn-1","device_id":"ios-device-1","producer":"ios_app","redaction":"content-free"}
	]}`, now.Add(time.Second).Format(time.RFC3339), now.Format(time.RFC3339))
	if w := webReq(t, s, http.MethodPost, "/api/interaction-events", "test-web-token", body); w.Code != http.StatusForbidden {
		t.Fatalf("static token import = %d, want 403: %s", w.Code, w.Body.String())
	}
	w := webReq(t, s, http.MethodPost, "/api/interaction-events", token, body)
	if w.Code != http.StatusOK {
		t.Fatalf("paired import = %d: %s", w.Code, w.Body.String())
	}
	path := filepath.Join(home, "interaction_ios_import.jsonl")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "SECRET-CANARY") {
		t.Fatalf("unknown content field reached journal: %s", raw)
	}
	events, stats := interactionevents.ReadBounded(path, interactionevents.DefaultReadOptions(now.Add(2*time.Second)))
	if stats.Invalid != 0 || len(events) != 2 || events[0].Stage != "chat_send_started" || events[1].Stage != "chat_stream_finished" {
		t.Fatalf("ordered import = %+v stats=%+v", events, stats)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("journal mode = %v err=%v", info, err)
	}
}

func TestMobileInteractionImportRejectsUnredactedBatchAtomically(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t)
	token, _, err := mintDeviceToken("test phone")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	body := fmt.Sprintf(`{"events":[
		{"schema_version":1,"event_id":"valid","family":"mobile","stage":"pair_finished","observed_at":%q,"device_id":"ios-device-1","producer":"ios_app","redaction":"content-free"},
		{"schema_version":1,"event_id":"invalid","family":"mobile","stage":"pair_finished","observed_at":%q,"device_id":"ios-device-1","producer":"ios_app","redaction":"raw"}
	]}`, now, now)
	if w := webReq(t, s, http.MethodPost, "/api/interaction-events", token, body); w.Code != http.StatusBadRequest {
		t.Fatalf("unredacted import = %d, want 400: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(home, "interaction_ios_import.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("rejected batch wrote journal: %v", err)
	}
}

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
	// A device-bearer-authenticated request triggers a fire-and-forget
	// last-seen flush (devices.go, lastSeenFlusher) that outlives the
	// request/response. Without waiting for it here, a test whose t.TempDir()
	// cleanup races that goroutine sees either a flaky extra file in an
	// exact-tree comparison or a "directory not empty" cleanup error (the
	// background write still mid-flight when RemoveAll runs). t.Cleanup runs
	// LIFO, and every caller creates its temp HOME before calling this
	// constructor, so registering here runs BEFORE that directory's removal.
	t.Cleanup(waitForLastSeenFlushes)
	// Same reasoning, same pattern, for the OTHER fire-and-forget background
	// goroutine a webServer can spawn: handleStatus's stale-while-revalidate
	// refresh (see statusRefreshInFlight in web.go). Without this, a refresh
	// still running when this test returns can race a LATER test's own
	// t.Setenv'd HOME and write into that test's cache file.
	t.Cleanup(waitForStatusRefreshes)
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
	// Brand assertion, updated with the Polaris -> Commandem rename. The
	// manifest/title are what a phone shows on the home screen, so a stale
	// brand here is user-visible, not cosmetic-internal.
	if !strings.Contains(w.Body.String(), "Commandem") {
		t.Error("HTML page should contain 'Commandem'")
	}
	if strings.Contains(w.Body.String(), "<title>Polaris") {
		t.Error("pre-rename brand leaked back into the shell title")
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
		{"GET", "/api/project/diff"},
		{"GET", "/api/queue"},
		{"GET", "/api/roadmap"},
		{"GET", "/api/comments"},
		{"POST", "/api/comments"},
		{"GET", "/api/planning-sync"},
		{"GET", "/api/themes"},
		{"GET", "/api/approvals"},
		{"GET", "/api/inbox"},
		{"POST", "/api/dispatch"},
		{"POST", "/api/approvals/decision"},
		{"POST", "/api/inbox/decision"},
		{"GET", "/api/steps"},
		{"POST", "/api/steps/answer"},
		{"POST", "/api/steps/done"},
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

func TestWebPlanningSyncUsesVersionedProviderNeutralEnvelope(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/planning-sync", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var got planningSyncResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != planningsync.SurfaceSchemaVersion || got.Action != "contract" {
		t.Fatalf("envelope = version %d action %q", got.SchemaVersion, got.Action)
	}
	if got.PlanningSync == nil || got.PlanningSync.Capability != "planning_sync" {
		t.Fatalf("planning_sync = %#v", got.PlanningSync)
	}
	if len(got.PlanningSync.Availability) != 7 {
		t.Fatalf("availability = %d entries, want 7", len(got.PlanningSync.Availability))
	}
}

func TestWebInboxDecisionArgv(t *testing.T) {
	tests := []struct {
		name string
		body webInboxDecision
		want []string
		bad  bool
	}{
		{"approve plan", webInboxDecision{Kind: "plan", Ref: "1751-abc", Decision: "approve"}, []string{"approve", "--run", "1751-abc"}, false},
		{"deny plan", webInboxDecision{Kind: "plan", Ref: "1751-abc", Decision: "deny"}, []string{"kill", "--run", "1751-abc"}, false},
		{"no arbitrary item action", webInboxDecision{Kind: "review", Ref: "42", Decision: "approve"}, nil, true},
		{"no option injection", webInboxDecision{Kind: "plan", Ref: "--all", Decision: "deny"}, nil, true},
		{"known decision only", webInboxDecision{Kind: "plan", Ref: "1751-abc", Decision: "merge"}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, message := webInboxDecisionArgv(tt.body)
			if tt.bad {
				if message == "" {
					t.Fatalf("accepted: %v", got)
				}
				return
			}
			if message != "" {
				t.Fatal(message)
			}
			if strings.Join(got, " ") != strings.Join(tt.want, " ") {
				t.Fatalf("argv = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWebInboxDecisionGatedAndDispatched(t *testing.T) {
	disabled := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	body := `{"kind":"plan","ref":"1751-abc","decision":"approve"}`
	if got := webReq(t, disabled, "POST", "/api/inbox/decision", "test-web-token", body).Code; got != http.StatusForbidden {
		t.Fatalf("disabled status = %d, want 403", got)
	}

	enabled := newTestWebServer(t)
	if got := webReq(t, enabled, "POST", "/api/inbox/decision", "test-web-token", body).Code; got != http.StatusOK {
		t.Fatalf("enabled status = %d, want 200", got)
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
		"/", "/pair", "/manifest.json", "/sw.js", "/app.js", "/app.css",
		"/icon-192.png", "/icon-512.png", "/apple-touch-icon.png",
	} {
		w := webReq(t, s, "GET", path, "", "") // no token
		if w.Code != http.StatusOK {
			t.Errorf("%s (no token): status = %d, want 200 (public)", path, w.Code)
		}
	}
}

// "/pair" is the web-native pairing landing page's path (docs/design-web-
// client.md section 4.2): it must serve the SAME SPA shell "/" does (the
// client-side router reads ?c= itself), not a 404 or a distinct document --
// that's what lets `commandem pair --web`'s QR encode a plain https:// URL
// a bare phone camera can open.
func TestWebPairPathServesSameShellAsRoot(t *testing.T) {
	s := newTestWebServer(t)
	root := webReq(t, s, "GET", "/", "", "")
	pair := webReq(t, s, "GET", "/pair?c=123456789", "", "")
	if pair.Code != http.StatusOK {
		t.Fatalf("GET /pair?c=... = %d, want 200", pair.Code)
	}
	if ct := pair.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("/pair Content-Type = %q, want text/html", ct)
	}
	if pair.Body.String() != root.Body.String() {
		t.Error("/pair served a different document than / -- it must be the identical embedded SPA shell")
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
// spawned `commandem <verb>`).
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
	// "enqueue" is included here deliberately: it's the exact action
	// ShareScreen.tsx calls to STAGE a shared URL/title/text as a queued
	// task (Mission m-0dc26132). The share flow adds no new privilege --
	// staging a share must be refused by the SAME --allow-dispatch gate as
	// every other mutating dispatch action, never a bypass.
	for _, action := range []string{"ack", "snooze", "open", "run", "stop", "kill", "enqueue", "op-start"} {
		w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
			`{"action":"`+action+`","project":"foo","flags":{"task":"look into this"}}`)
		if w.Code != http.StatusForbidden {
			t.Errorf("action %q: status = %d, want 403 (dispatch disabled)", action, w.Code)
		}
	}
	// kill's project-optional shapes are gated too: the 403 fires before
	// any validation or argv construction.
	for _, body := range []string{
		`{"action":"kill","flags":{"run":"123-abc"}}`,
		`{"action":"kill","flags":{"all":"true"}}`,
	} {
		w := webReq(t, s, "POST", "/api/dispatch", "test-web-token", body)
		if w.Code != http.StatusForbidden {
			t.Errorf("body %s: status = %d, want 403 (dispatch disabled)", body, w.Code)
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
	if m["name"] != "Commandem" {
		t.Errorf("name = %v, want Commandem", m["name"])
	}
	if m["short_name"] != "Commandem" {
		t.Errorf("short_name = %v, want Commandem", m["short_name"])
	}
	if m["display"] != "standalone" {
		t.Errorf("display = %v, want standalone", m["display"])
	}
	if m["start_url"] != "/" {
		t.Errorf("start_url = %v, want /", m["start_url"])
	}
}

// TestWebManifestInstallCriteriaFields pins Chrome's installability bar
// (developer.chrome.com/blog/update-install-criteria): name/short_name,
// a non-empty icons array including a 512x512 entry, start_url,
// display standalone-or-fullscreen, and (checked by TestWebServiceWorker
// below) a registered service worker with a fetch handler. A future
// manifest regression (a dropped icon size, a flipped display mode) fails
// here instead of silently reappearing -- see Mission m-0dc26132's note
// on Mission 360's "all six sites still said Polaris" precedent: tested,
// not read-code-and-assumed.
func TestWebManifestInstallCriteriaFields(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/manifest.json", "", "")
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest not valid JSON: %v", err)
	}
	if m["name"] == "" || m["short_name"] == "" {
		t.Errorf("name/short_name must be non-empty: %v", m)
	}
	if d, _ := m["display"].(string); d != "standalone" && d != "fullscreen" {
		t.Errorf("display = %v, want standalone or fullscreen", m["display"])
	}
	if su, _ := m["start_url"].(string); su == "" {
		t.Error("start_url must be non-empty")
	}
	icons, _ := m["icons"].([]any)
	var has512 bool
	for _, ic := range icons {
		row, _ := ic.(map[string]any)
		if row["sizes"] == "512x512" {
			has512 = true
		}
	}
	if !has512 {
		t.Errorf("manifest icons missing a 512x512 entry: %v", icons)
	}
}

// TestWebManifestShortcuts pins the three app-shortcut targets (Mission
// m-0dc26132): each must route to a hash the NavTabs sidebar/tab bar
// actually renders (Status, Needs You, Fleet), so a future rename of one
// of those tabs is forced to update this too, rather than leaving a
// shortcut pointing at a now-unlabeled screen.
func TestWebManifestShortcuts(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/manifest.json", "", "")
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest not valid JSON: %v", err)
	}
	shortcuts, _ := m["shortcuts"].([]any)
	if len(shortcuts) == 0 {
		t.Fatal("manifest shortcuts array is empty")
	}
	wantURLs := map[string]bool{"/#/status": false, "/#/inbox": false, "/#/queue": false}
	for _, sc := range shortcuts {
		row, _ := sc.(map[string]any)
		url, _ := row["url"].(string)
		if row["name"] == "" || url == "" {
			t.Errorf("shortcut missing name/url: %v", row)
		}
		if _, ok := wantURLs[url]; ok {
			wantURLs[url] = true
		}
	}
	for url, seen := range wantURLs {
		if !seen {
			t.Errorf("shortcuts missing expected target %q", url)
		}
	}
}

// TestWebManifestShareTarget pins the manifest's share_target member
// (Mission m-0dc26132) -- a GET action (no new write surface) with the
// three fields the Web Share Target spec allows commandem to request.
func TestWebManifestShareTarget(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/manifest.json", "", "")
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest not valid JSON: %v", err)
	}
	st, _ := m["share_target"].(map[string]any)
	if st == nil {
		t.Fatal("manifest has no share_target member")
	}
	if st["action"] != "/share-target" {
		t.Errorf("share_target.action = %v, want /share-target", st["action"])
	}
	if st["method"] != "GET" {
		t.Errorf("share_target.method = %v, want GET (no new write surface)", st["method"])
	}
	params, _ := st["params"].(map[string]any)
	for _, field := range []string{"title", "text", "url"} {
		if params[field] != field {
			t.Errorf("share_target.params[%q] = %v, want %q", field, params[field], field)
		}
	}
}

// ---- Web Share Target (Mission m-0dc26132): /share-target is a bare,
// unauthenticated, GET-only REDIRECT into the client-side router. It must
// never stage, enqueue, or dispatch anything server-side -- the shared
// content only becomes a queued task if the signed-in user explicitly
// does so inside the SPA (ShareScreen.tsx), through the existing
// token-gated POST /api/dispatch.

func TestShareTargetRedirectPathEncodesAllThreeFields(t *testing.T) {
	q := url.Values{"title": {"Cool repo"}, "text": {"check this out"}, "url": {"https://example.com"}}
	got := shareTargetRedirectPath(q)
	want := "/#/share?" + url.Values{"text": {"check this out"}, "title": {"Cool repo"}, "url": {"https://example.com"}}.Encode()
	if got != want {
		t.Errorf("shareTargetRedirectPath = %q, want %q", got, want)
	}
}

func TestShareTargetRedirectPathOmitsEmptyFields(t *testing.T) {
	got := shareTargetRedirectPath(url.Values{"title": {""}, "url": {"https://example.com"}})
	if got != "/#/share?url=https%3A%2F%2Fexample.com" {
		t.Errorf("shareTargetRedirectPath = %q", got)
	}
}

func TestShareTargetRedirectPathWithNothingSharedOmitsTheQueryEntirely(t *testing.T) {
	if got := shareTargetRedirectPath(url.Values{}); got != "/#/share" {
		t.Errorf("shareTargetRedirectPath(empty) = %q, want /#/share", got)
	}
}

// TestShareTargetHTTPRedirect proves the end-to-end route: an unauthenticated
// GET to the manifest's declared action redirects to the hash route the SPA
// router understands, WITHOUT requiring a bearer token (the OS share sheet
// cannot attach one) and WITHOUT writing or dispatching anything -- the
// handler is a pure 302, never a POST to the dispatch/enqueue path.
func TestShareTargetHTTPRedirect(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/share-target?title=Cool+repo&text=look&url=https%3A%2F%2Fexample.com", "", "")
	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", w.Code)
	}
	loc := w.Header().Get("Location")
	if !strings.HasPrefix(loc, "/#/share?") {
		t.Errorf("Location = %q, want a /#/share? hash route", loc)
	}
	if !strings.Contains(loc, "title=Cool+repo") || !strings.Contains(loc, "text=look") ||
		!strings.Contains(loc, "url=https%3A%2F%2Fexample.com") {
		t.Errorf("Location = %q, missing one of the shared fields", loc)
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
	for _, a := range []string{"ack", "snooze", "open", "run", "stop", "kill"} {
		if !webAllowedActions[a] {
			t.Errorf("action %q should be allowed", a)
		}
	}
	for _, a := range []string{"ask", "approve", "chat", "remove"} {
		if webAllowedActions[a] {
			t.Errorf("action %q should NOT be allowed", a)
		}
	}
}

// ---- /api/queue: enriched run fields (iOS fleet monitor contract) ----

// The queue payload carries the additive per-run fields the iOS fleet view
// decodes: kind, err, out_tokens, started_at (RFC3339). Seed a store fixture
// under an isolated HOME and assert the raw JSON keys.
func TestWebQueueEnrichedRunFields(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 7, 1, 12, 30, 0, 0, time.UTC)
	if err := store.PutRun(&agents.AgentRun{
		RunID: "1000-aaaaaa", Project: "alpha", Task: "refactor the frobnicator",
		Phase: agents.Executing, Kind: "orchestrate", Account: "work", OutTokens: 1234,
		EnqueuedAt: started.Add(-time.Minute), StartedAt: started,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{
		RunID: "1001-bbbbbb", Project: "beta", Task: "doomed task",
		Phase: agents.Failed, Err: "exit status 1",
		EnqueuedAt: started,
	}); err != nil {
		t.Fatal(err)
	}

	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/queue", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp struct {
		Runs []map[string]any `json:"runs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Runs) != 2 {
		t.Fatalf("runs = %d, want 2", len(resp.Runs))
	}
	byID := map[string]map[string]any{}
	for _, r := range resp.Runs {
		byID[r["run_id"].(string)] = r
	}
	exec := byID["1000-aaaaaa"]
	if exec == nil {
		t.Fatal("executing run missing from payload")
	}
	if exec["kind"] != "orchestrate" {
		t.Errorf("kind = %v, want orchestrate", exec["kind"])
	}
	if exec["account"] != "work" {
		t.Errorf("account = %v, want work", exec["account"])
	}
	if got := exec["out_tokens"]; got != float64(1234) {
		t.Errorf("out_tokens = %v, want 1234", got)
	}
	if exec["started_at"] != "2026-07-01T12:30:00Z" {
		t.Errorf("started_at = %v, want RFC3339 2026-07-01T12:30:00Z", exec["started_at"])
	}
	if exec["phase"] != "executing" {
		t.Errorf("phase = %v, want executing", exec["phase"])
	}
	failed := byID["1001-bbbbbb"]
	if failed == nil {
		t.Fatal("failed run missing from payload")
	}
	if failed["err"] != "exit status 1" {
		t.Errorf("err = %v, want 'exit status 1'", failed["err"])
	}
	// omitempty: zero fields stay absent (additive contract, no nulls).
	for _, key := range []string{"kind", "out_tokens", "started_at", "live"} {
		if _, present := failed[key]; present {
			t.Errorf("failed run: key %q should be omitted when zero", key)
		}
	}
	// live is only ever set for in-flight runs; with no registry/session
	// fixture it must be absent, never an empty-string key.
	if _, present := exec["live"]; present {
		t.Errorf("live should be omitted when there is no fresh session")
	}
}

func TestWebQueueReportsProviderReadinessSeparatelyFromReachability(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	ended := time.Date(2026, 9, 26, 14, 0, 0, 0, time.UTC)
	if err := store.PutRun(&agents.AgentRun{
		RunID: "outpost-auth-failure", Agent: "claude", Project: "alpha",
		Task: "remote check", Phase: agents.Failed,
		Err:        "OAuth session expired and could not be refreshed",
		EnqueuedAt: ended.Add(-time.Minute), StartedAt: ended.Add(-30 * time.Second), EndedAt: ended,
	}); err != nil {
		t.Fatal(err)
	}

	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/queue", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp struct {
		Readiness fleet.Readiness `json:"readiness"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Readiness.Status != fleet.ReadinessBlocked || resp.Readiness.Provider != "claude" {
		t.Fatalf("readiness = %+v, want blocked claude", resp.Readiness)
	}
}

// ---- /api/queue perf fix: err cap, terminal-run paging, counts/total ----

// A run's captured err text is NOT rendered by any client (the web page's
// renderQueue only shows phase/project/task; iOS's RunRow never reads
// run.err) but was shipped uncapped -- a real registry run carried a
// 109KB captured-output err, more than a third of the whole payload on its
// own. webQueueErrCap bounds it like the existing Task cap.
func TestWebQueueCapsErrLength(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	huge := strings.Repeat("x", 5000)
	if err := store.PutRun(&agents.AgentRun{
		RunID: "huge-err", Project: "alpha", Task: "doomed",
		Phase: agents.Failed, Err: huge,
		EnqueuedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/queue", "test-web-token", "")
	var resp struct {
		Runs []map[string]any `json:"runs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(resp.Runs))
	}
	gotErr, _ := resp.Runs[0]["err"].(string)
	if len(gotErr) >= len(huge) {
		t.Fatalf("err length = %d, want capped well below the original %d", len(gotErr), len(huge))
	}
	// shorten() appends "..." to a truncated string, so the wire length is
	// webQueueErrCap plus that 3-char suffix minus the 1 rune it trims to
	// make room -- i.e. webQueueErrCap+2, matching the existing Task cap's
	// same convention. Assert the generous, still-tight bound rather than
	// hand-deriving shorten's exact off-by-N.
	if len(gotErr) > webQueueErrCap+3 {
		t.Errorf("err length = %d, want <= webQueueErrCap+3 (%d)", len(gotErr), webQueueErrCap+3)
	}
}

// /api/queue used to return every run ever recorded (local test fixtures
// aside, a real registry reached 227 -- 200 terminal plus 27 in-flight --
// at 305KB). The default response now caps TERMINAL (done/failed/killed)
// runs to webQueueDefaultLimit, most-recent-first, while keeping every
// in-flight run and reporting the true total + per-phase counts so a
// client can still show "227 runs (200 done)" without paying to receive
// all 200.
func TestWebQueueCapsTerminalRunsButKeepsInFlightAndCounts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	const numDone = webQueueDefaultLimit + 20 // comfortably over the default cap
	for i := 0; i < numDone; i++ {
		if err := store.PutRun(&agents.AgentRun{
			RunID: fmt.Sprintf("done-%03d", i), Project: "alpha", Task: "finished work",
			Phase:      agents.Done,
			EnqueuedAt: base.Add(time.Duration(i) * time.Minute), // ascending: higher i = more recent
			EndedAt:    base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	// One old in-flight run, enqueued BEFORE every "done" run above -- it
	// must still appear even though a naive top-N-by-recency cap would
	// drop it; in-flight runs are never capped.
	if err := store.PutRun(&agents.AgentRun{
		RunID: "stuck-queued", Project: "beta", Task: "still waiting",
		Phase:      agents.Queued,
		EnqueuedAt: base.Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/queue", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Runs   []map[string]any `json:"runs"`
		Total  int              `json:"total"`
		Counts map[string]int   `json:"counts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	wantSent := webQueueDefaultLimit + 1 // capped "done" + the one always-included "queued"
	if len(resp.Runs) != wantSent {
		t.Fatalf("runs sent = %d, want %d (capped done + the in-flight run)", len(resp.Runs), wantSent)
	}
	if resp.Total != numDone+1 {
		t.Errorf("total = %d, want %d (uncapped)", resp.Total, numDone+1)
	}
	if resp.Counts["done"] != numDone {
		t.Errorf("counts[done] = %d, want %d (uncapped)", resp.Counts["done"], numDone)
	}
	if resp.Counts["queued"] != 1 {
		t.Errorf("counts[queued] = %d, want 1", resp.Counts["queued"])
	}
	var sawStuck bool
	var doneSeen int
	for _, r := range resp.Runs {
		if r["run_id"] == "stuck-queued" {
			sawStuck = true
		}
		if r["phase"] == "done" {
			doneSeen++
		}
	}
	if !sawStuck {
		t.Error("the old in-flight run was dropped by the terminal-run cap; in-flight runs must never be capped")
	}
	if doneSeen != webQueueDefaultLimit {
		t.Errorf("done runs sent = %d, want exactly the cap (%d)", doneSeen, webQueueDefaultLimit)
	}
	// Most-recent-first: the sent "done" runs must be the highest-numbered
	// (most recently enqueued), not an arbitrary prefix.
	var minDoneNum = -1
	for _, r := range resp.Runs {
		if r["phase"] != "done" {
			continue
		}
		var n int
		fmt.Sscanf(r["run_id"].(string), "done-%d", &n)
		if minDoneNum == -1 || n < minDoneNum {
			minDoneNum = n
		}
	}
	if minDoneNum < numDone-webQueueDefaultLimit {
		t.Errorf("oldest sent done run was done-%03d, want only the most recent %d kept", minDoneNum, webQueueDefaultLimit)
	}
}

// ?limit= overrides the default cap (clamped to webQueueMaxLimit, floored
// to the default on a non-positive/invalid value) -- queueLimitFromRequest
// is the pure parser so this is tested without a request.
func TestQueueLimitFromRequest(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"", webQueueDefaultLimit},
		{"0", webQueueDefaultLimit},
		{"-5", webQueueDefaultLimit},
		{"not-a-number", webQueueDefaultLimit},
		{"10", 10},
		{fmt.Sprint(webQueueMaxLimit + 1000), webQueueMaxLimit},
	}
	for _, c := range cases {
		if got := queueLimitFromRequest(c.raw); got != c.want {
			t.Errorf("queueLimitFromRequest(%q) = %d, want %d", c.raw, got, c.want)
		}
	}
}

// A registered-but-unreachable fleet node must cost at most one pull per
// fleetPullInterval across however many /api/queue requests land in that
// window -- not one pull per request. Proven with a counting fake node
// server: five requests inside the window must see exactly one hit.
func TestWebQueueCachesDeadFleetNodePull(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var hits int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusUnauthorized) // "dead" from this node's perspective: never authenticates
	}))
	t.Cleanup(fake.Close)
	if err := fleet.Add(fleet.Node{Name: "outpost-rehearsal", BaseURL: fake.URL, Token: "wrong-token"}); err != nil {
		t.Fatal(err)
	}

	s := newTestWebServer(t)
	for i := 0; i < 5; i++ {
		w := webReq(t, s, "GET", "/api/queue", "test-web-token", "")
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d", i, w.Code)
		}
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Errorf("fake node hits = %d, want exactly 1 (cached across the fleetPullInterval window)", got)
	}
}

// ---- kill dispatch: argv shapes + run-id validation ----

func TestWebDispatchKillArgv(t *testing.T) {
	cases := []struct {
		name string
		req  webDispatchRequest
		want []string
	}{
		{"by run id",
			webDispatchRequest{Action: "kill", Flags: map[string]string{"run": "1751500000-a1b2c3"}},
			[]string{"kill", "--run", "1751500000-a1b2c3"}},
		{"all",
			webDispatchRequest{Action: "kill", Flags: map[string]string{"all": "true"}},
			[]string{"kill", "--all"}},
		{"by project",
			webDispatchRequest{Action: "kill", Project: "alpha"},
			[]string{"kill", "alpha"}},
		{"run wins over all",
			webDispatchRequest{Action: "kill", Flags: map[string]string{"run": "1-a", "all": "true"}},
			[]string{"kill", "--run", "1-a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			argv, errMsg := webDispatchArgv(c.req)
			if errMsg != "" {
				t.Fatalf("unexpected error %q", errMsg)
			}
			if strings.Join(argv, " ") != strings.Join(c.want, " ") {
				t.Errorf("argv = %v, want %v", argv, c.want)
			}
		})
	}
}

// A run id is interpolated into argv, so it must never be able to smuggle
// an option: reject anything not matching ^[A-Za-z0-9][A-Za-z0-9._-]*$.
func TestWebDispatchKillRunIDValidation(t *testing.T) {
	for _, id := range []string{"--all-injection", "-r", "", ".hidden", "a b", "x;y", "id\n--all"} {
		_, errMsg := webDispatchArgv(webDispatchRequest{
			Action: "kill", Flags: map[string]string{"run": id},
		})
		if errMsg == "" {
			t.Errorf("run id %q: accepted, want rejection", id)
		}
	}
	// And over HTTP: a flag-like run id is a 400, never an argv.
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
		`{"action":"kill","flags":{"run":"--all-injection"}}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (invalid run id)", w.Code)
	}
}

// The project-optional carve-out is kill-only: every other action still
// requires a project even when flags.run/flags.all ride along -- and a
// kill with NO target at all is rejected too.
func TestWebDispatchProjectRequiredExceptTargetedKill(t *testing.T) {
	for _, action := range []string{"ack", "snooze", "open", "run", "stop"} {
		_, errMsg := webDispatchArgv(webDispatchRequest{
			Action: action, Flags: map[string]string{"run": "1-a", "all": "true"},
		})
		if errMsg == "" {
			t.Errorf("action %q without project: accepted, want rejection", action)
		}
	}
	if _, errMsg := webDispatchArgv(webDispatchRequest{Action: "kill"}); errMsg == "" {
		t.Error("kill with no run/all/project: accepted, want rejection")
	}
	// The flag-like project rejection holds for kill like every action.
	if _, errMsg := webDispatchArgv(webDispatchRequest{Action: "kill", Project: "--clear"}); errMsg == "" {
		t.Error("kill with flag-like project: accepted, want rejection")
	}
}

// Happy path over HTTP: a well-formed kill dispatch reaches the subprocess
// (BinPath=/usr/bin/true) and reports ok.
func TestWebDispatchKillHTTP(t *testing.T) {
	s := newTestWebServer(t)
	for _, body := range []string{
		`{"action":"kill","flags":{"run":"1751500000-a1b2c3"}}`,
		`{"action":"kill","flags":{"all":"true"}}`,
		`{"action":"kill","project":"alpha"}`,
	} {
		w := webReq(t, s, "POST", "/api/dispatch", "test-web-token", body)
		if w.Code != http.StatusOK {
			t.Errorf("body %s: status = %d, want 200", body, w.Code)
			continue
		}
		var resp webDispatchResponse
		if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
			t.Fatal(err)
		}
		if !resp.OK {
			t.Errorf("body %s: ok = false, error = %q", body, resp.Error)
		}
	}
}

// TestWebDispatchEnqueueArgv pins the phone's "push new work" rung: enqueue
// STAGES a task (no execution) with the task text carried in flags.task.
func TestWebDispatchEnqueueArgv(t *testing.T) {
	cases := []struct {
		name    string
		req     webDispatchRequest
		want    []string
		wantErr bool
	}{
		{"happy path",
			webDispatchRequest{Action: "enqueue", Project: "alpha",
				Flags: map[string]string{"task": "add tests for the parser"}},
			[]string{"enqueue", "alpha", "add tests for the parser"}, false},
		{"task with flag-like inner text is fine (argv, not shell)",
			webDispatchRequest{Action: "enqueue", Project: "alpha",
				Flags: map[string]string{"task": "run go test --count=1 and fix failures"}},
			[]string{"enqueue", "alpha", "run go test --count=1 and fix failures"}, false},
		{"missing task", webDispatchRequest{Action: "enqueue", Project: "alpha"}, nil, true},
		{"blank task",
			webDispatchRequest{Action: "enqueue", Project: "alpha",
				Flags: map[string]string{"task": "   "}}, nil, true},
		{"flag-injection task",
			webDispatchRequest{Action: "enqueue", Project: "alpha",
				Flags: map[string]string{"task": "--force"}}, nil, true},
		{"missing project",
			webDispatchRequest{Action: "enqueue",
				Flags: map[string]string{"task": "do a thing"}}, nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			argv, errMsg := webDispatchArgv(c.req)
			if c.wantErr {
				if errMsg == "" {
					t.Fatalf("want error, got argv %v", argv)
				}
				return
			}
			if errMsg != "" {
				t.Fatalf("unexpected error: %s", errMsg)
			}
			if len(argv) != len(c.want) {
				t.Fatalf("argv = %v, want %v", argv, c.want)
			}
			for i := range argv {
				if argv[i] != c.want[i] {
					t.Fatalf("argv = %v, want %v", argv, c.want)
				}
			}
		})
	}
}

// TestWebDispatchOpStartArgv pins the Mac/phone-triggered remote op-start
// surface (theater synergy #6, DESIGN.md option B, owner decision
// 2026-10-29): the request carries ONLY an operation id -- no project, no
// goal/task text -- and the node ALWAYS forces --execute --yes --detach
// server-side, never a plain synchronous `op start`, because op start
// --execute runs a real stage-by-stage dispatch+integrate loop that can
// outlast the dispatch handler's bounded HTTP timeout (web.go's 30s
// context). An op id that doesn't match operation.IsID's shape is rejected
// before it ever reaches argv -- this is the ONLY validation standing
// between the request body and a subprocess argv, so it must be strict.
func TestWebDispatchOpStartArgv(t *testing.T) {
	cases := []struct {
		name    string
		req     webDispatchRequest
		want    []string
		wantErr bool
	}{
		{"happy path",
			webDispatchRequest{Action: "op-start", Flags: map[string]string{"op": "op-1700000000-aabbccddeeff"}},
			[]string{"op", "start", "op-1700000000-aabbccddeeff", "--execute", "--yes", "--detach"}, false},
		{"no project needed (op-start is not project-scoped)",
			webDispatchRequest{Action: "op-start", Flags: map[string]string{"op": "op-1700000000-aabbccddeeff"}},
			[]string{"op", "start", "op-1700000000-aabbccddeeff", "--execute", "--yes", "--detach"}, false},
		{"missing op id", webDispatchRequest{Action: "op-start"}, nil, true},
		{"blank op id", webDispatchRequest{Action: "op-start", Flags: map[string]string{"op": "   "}}, nil, true},
		{"malformed op id (not operation.IsID)",
			webDispatchRequest{Action: "op-start", Flags: map[string]string{"op": "op-not-an-id"}}, nil, true},
		{"flag-injection op id",
			webDispatchRequest{Action: "op-start", Flags: map[string]string{"op": "--force"}}, nil, true},
		{"prefix of a valid id is still rejected (must be the FULL id)",
			webDispatchRequest{Action: "op-start", Flags: map[string]string{"op": "op-1700000000"}}, nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			argv, errMsg := webDispatchArgv(c.req)
			if c.wantErr {
				if errMsg == "" {
					t.Fatalf("want error, got argv %v", argv)
				}
				return
			}
			if errMsg != "" {
				t.Fatalf("unexpected error: %s", errMsg)
			}
			if strings.Join(argv, " ") != strings.Join(c.want, " ") {
				t.Fatalf("argv = %v, want %v", argv, c.want)
			}
		})
	}
}

// TestWebDispatchOpStartHTTP is the happy-path round trip over the real
// handler: a well-formed op-start request reaches the (faked) subprocess
// and reports ok, same shape as the kill/enqueue HTTP tests.
func TestWebDispatchOpStartHTTP(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/dispatch", "test-web-token",
		`{"action":"op-start","flags":{"op":"op-1700000000-aabbccddeeff"}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var resp webDispatchResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK {
		t.Errorf("ok = false, error = %q", resp.Error)
	}
}

// TestWebConductArgv pins the conduct-from-phone argv contract: /plan takes a
// goal + optional group; /execute additionally REQUIRES the previewed plan as
// assigns (plan-binding -- a phone can never trigger "decompose and run
// whatever"), all fields validated as argv elements.
func TestWebConductArgv(t *testing.T) {
	t.Run("scope shapes", func(t *testing.T) {
		argv, msg := webConductScopeArgv(webConductRequest{Goal: "tighten test coverage"})
		if msg != "" || strings.Join(argv, " ") != "conduct tighten test coverage --all" {
			t.Errorf("all-scope argv = %v (%s)", argv, msg)
		}
		argv, msg = webConductScopeArgv(webConductRequest{Goal: "g", Group: "Personal"})
		if msg != "" || strings.Join(argv, " ") != "conduct g --group Personal" {
			t.Errorf("group-scope argv = %v (%s)", argv, msg)
		}
	})
	t.Run("scope validation", func(t *testing.T) {
		for name, req := range map[string]webConductRequest{
			"empty goal":      {Goal: "   "},
			"flag-like goal":  {Goal: "--force rm"},
			"flag-like group": {Goal: "g", Group: "-g"},
		} {
			if _, msg := webConductScopeArgv(req); msg == "" {
				t.Errorf("%s: want error", name)
			}
		}
	})
	t.Run("execute is plan-bound", func(t *testing.T) {
		if _, msg := webConductExecuteArgv(webConductRequest{Goal: "g"}); msg == "" {
			t.Error("execute without assigns must be refused")
		}
		argv, msg := webConductExecuteArgv(webConductRequest{
			Goal:    "g",
			Assigns: []webConductAssign{{Project: "alpha", Task: "add tests"}, {Project: "beta", Task: "fix lint"}},
		})
		if msg != "" {
			t.Fatalf("unexpected error: %s", msg)
		}
		want := "conduct g --all --execute --yes --json --assign alpha=add tests --assign beta=fix lint"
		if strings.Join(argv, " ") != want {
			t.Errorf("argv = %v", argv)
		}
	})
	t.Run("execute assign validation", func(t *testing.T) {
		for name, as := range map[string][]webConductAssign{
			"empty project":     {{Project: " ", Task: "x"}},
			"empty task":        {{Project: "p", Task: ""}},
			"flag-like project": {{Project: "-p", Task: "x"}},
			"flag-like task":    {{Project: "p", Task: "--force"}},
		} {
			if _, msg := webConductExecuteArgv(webConductRequest{Goal: "g", Assigns: as}); msg == "" {
				t.Errorf("%s: want error", name)
			}
		}
	})
}

// TestWebConductGated: both conduct endpoints refuse without --allow-dispatch
// (planning spends LLM quota; executing dispatches agents -- both opt-in).
func TestWebConductGated(t *testing.T) {
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	for _, path := range []string{"/api/conduct/plan", "/api/conduct/execute"} {
		w := webReq(t, s, "POST", path, "test-web-token", `{"goal":"g"}`)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s without allow-dispatch: status = %d, want 403", path, w.Code)
		}
	}
}

// TestWebConductPlanHTTP drives the plan endpoint against a stub binary that
// emits a real dry-run payload, asserting the strict parse-and-relay.
func TestWebConductPlanHTTP(t *testing.T) {
	stub := filepath.Join(t.TempDir(), "polaris-stub")
	script := "#!/bin/sh\necho '{\"plan\":[{\"project\":\"alpha\",\"task\":\"add tests\"}],\"dry_run\":true}'\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t, func(c *webConfig) { c.BinPath = stub })
	w := webReq(t, s, "POST", "/api/conduct/plan", "test-web-token", `{"goal":"improve tests"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var resp webConductPlanResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error != "" || len(resp.Plan) != 1 || resp.Plan[0].Project != "alpha" || !resp.DryRun {
		t.Errorf("plan response = %+v", resp)
	}
}

// TestWebConductExecuteHTTP: a plan-bound execute detaches and reports ok; a
// bare goal is a 400.
func TestWebConductExecuteHTTP(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/conduct/execute", "test-web-token",
		`{"goal":"g","assigns":[{"project":"alpha","task":"add tests"}]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var resp webDispatchResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK {
		t.Errorf("ok = false, error = %q", resp.Error)
	}
	if w := webReq(t, s, "POST", "/api/conduct/execute", "test-web-token", `{"goal":"g"}`); w.Code != http.StatusBadRequest {
		t.Errorf("bare-goal execute: status = %d, want 400", w.Code)
	}
}

// TestWebGroupsEndpoint: the read-only group list backing the phone's scope
// picker (name/emoji/member count; no dispatch gate -- status tier).
func TestWebGroupsEndpoint(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	dir := filepath.Join(home, "state", "groups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/personal.toml",
		[]byte("name = \"Personal\"\nemoji = \"⭐\"\nmembers = [\"polaris\", \"beacon\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/groups", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var resp struct {
		Groups []struct {
			Name     string `json:"name"`
			Projects int    `json:"projects"`
		} `json:"groups"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Groups) != 1 || resp.Groups[0].Name != "Personal" || resp.Groups[0].Projects != 2 {
		t.Errorf("groups = %+v", resp.Groups)
	}
}

func TestWebThemesEndpointReturnsMobilePaletteSubset(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/themes", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Active string `json:"active"`
		Themes []struct {
			ID, Name, Appearance, Background, Foreground, Accent, Source string
			Status                                                       map[string]string
			Surfaces                                                     map[string]string
		} `json:"themes"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Themes) != len(theme.Builtins()) {
		t.Fatalf("themes = %d, want %d built-ins", len(resp.Themes), len(theme.Builtins()))
	}
	first := resp.Themes[0]
	if first.ID == "" || first.Name == "" || first.Appearance == "" ||
		first.Background == "" || first.Foreground == "" || first.Accent == "" ||
		first.Status["good"] == "" || first.Surfaces["surface"] == "" {
		t.Fatalf("incomplete mobile theme: %+v", first)
	}
	if strings.Contains(w.Body.String(), "terminal_background") || strings.Contains(w.Body.String(), "syntax") {
		t.Fatal("desktop-only editor/terminal tokens leaked into the mobile contract")
	}
}

// TestWebConductPlanRateLimited: the tighter per-endpoint bucket -- every plan
// call spends an LLM decompose, so a leaked token must not be a quota drain.
func TestWebConductPlanRateLimited(t *testing.T) {
	stub := filepath.Join(t.TempDir(), "polaris-stub")
	script := "#!/bin/sh\necho '{\"plan\":[{\"project\":\"a\",\"task\":\"t\"}],\"dry_run\":true}'\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t, func(c *webConfig) { c.BinPath = stub })
	limited := false
	for i := 0; i < 8; i++ {
		w := webReq(t, s, "POST", "/api/conduct/plan", "test-web-token", `{"goal":"g"}`)
		if w.Code == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Error("8 rapid plan calls never hit the 6/min limiter")
	}
}

// ---- Web client bundle: /app.js + /app.css are embedded via web.FS and
// served with gzip negotiation (serveWebClientAsset). ----

func TestWebClientAssetsServeContentAndGzipNegotiation(t *testing.T) {
	s := newTestWebServer(t)

	// No Accept-Encoding: gzip -- uncompressed bytes, correct content type.
	r := httptest.NewRequest("GET", "/app.js", nil)
	r.RemoteAddr = "127.0.0.1:50000"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("/app.js status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/javascript") {
		t.Errorf("/app.js Content-Type = %q, want application/javascript", ct)
	}
	if enc := w.Header().Get("Content-Encoding"); enc != "" {
		t.Errorf("/app.js without Accept-Encoding: gzip got Content-Encoding %q, want none", enc)
	}
	if w.Body.Len() == 0 {
		t.Error("/app.js body is empty")
	}

	// With Accept-Encoding: gzip -- the pre-compressed sibling, decompresses
	// to the SAME content.
	r2 := httptest.NewRequest("GET", "/app.js", nil)
	r2.Header.Set("Accept-Encoding", "gzip")
	r2.RemoteAddr = "127.0.0.1:50000"
	w2 := httptest.NewRecorder()
	s.ServeHTTP(w2, r2)
	if w2.Code != http.StatusOK {
		t.Fatalf("/app.js (gzip) status = %d, want 200", w2.Code)
	}
	if enc := w2.Header().Get("Content-Encoding"); enc != "gzip" {
		t.Errorf("/app.js (gzip) Content-Encoding = %q, want gzip", enc)
	}
	gz, err := gzip.NewReader(bytes.NewReader(w2.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	decompressed, err := io.ReadAll(gz)
	if err != nil {
		t.Fatalf("gzip decode: %v", err)
	}
	if string(decompressed) != w.Body.String() {
		t.Error("gzip-decoded /app.js does not match the uncompressed body")
	}

	// /app.css: same contract, different content type.
	w3 := webReq(t, s, "GET", "/app.css", "", "")
	if w3.Code != http.StatusOK {
		t.Fatalf("/app.css status = %d, want 200", w3.Code)
	}
	if ct := w3.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("/app.css Content-Type = %q, want text/css", ct)
	}
}

// The shell references the built bundle (not inline script/style) -- this
// is the structural assertion that webDashboardHTML actually wires in the
// React client rather than silently reverting to the old inline-JS page.
func TestWebRootReferencesBuiltBundle(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/", "", "")
	body := w.Body.String()
	if !strings.Contains(body, `src="/app.js"`) {
		t.Error("shell HTML does not reference /app.js")
	}
	if !strings.Contains(body, `href="/app.css"`) {
		t.Error("shell HTML does not reference /app.css")
	}
	if !strings.Contains(body, `id="root"`) {
		t.Error("shell HTML does not contain the #root mount point")
	}
	if strings.Contains(body, "<script>") {
		t.Error("shell HTML still contains inline <script> -- the old inline-JS dashboard was supposed to be fully replaced")
	}
}
