package main

// Mission 803: scoped pairing tokens (read vs dispatch), enforced
// server-side on every mutating /api route. These tests are the acceptance
// evidence for that gate:
//
//   - TestWebDispatchScopeCoversEveryMutatingRoute iterates webRoutes (the
//     SAME table ServeHTTP dispatches through), proving a read-scoped
//     device is 403'd on every mutating route and never scope-blocked on a
//     read route -- generated from the mux, not a hand-maintained parallel
//     list, so a new route can't be missed.
//   - TestWebDispatchScopeDispatchDeviceBehavesLikeStaticToken proves a
//     dispatch-scoped device's behavior is UNCHANGED from the static
//     --token-file token across a representative set of mutating routes
//     (the "dispatch tokens unchanged" + "the static token keeps dispatch
//     power" requirements).
//   - TestLegacyDeviceWithEmptyScopeKeepsDispatchPower is the explicit
//     least-surprise back-compat case: a device paired before this feature
//     shipped (Scope == "" on disk) must not be silently downgraded to
//     read-only by an upgrade.
//   - The remaining tests cover the CLI (`pair --scope`), `pair --list`,
//     and the new GET /api/pair/devices endpoint.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// webRoutesDispatchScopeFixture mints a fresh read-scoped and a fresh
// dispatch-scoped device for ONE route under test. Fresh per call (never
// shared across routes) because DELETE /api/pair/current revokes whichever
// token calls it -- a shared token would make later routes in the same loop
// see an unexpectedly-revoked device.
func webRoutesDispatchScopeFixture(t *testing.T) (readToken, dispatchToken string) {
	t.Helper()
	var err error
	readToken, _, err = mintDeviceTokenWithScope("read-device", deviceScopeRead)
	if err != nil {
		t.Fatalf("mint read-scoped device: %v", err)
	}
	dispatchToken, _, err = mintDeviceTokenWithScope("dispatch-device", deviceScopeDispatch)
	if err != nil {
		t.Fatalf("mint dispatch-scoped device: %v", err)
	}
	return readToken, dispatchToken
}

// webReadRoutesExpectingPlainOK are the GET routes that succeed with NO
// query parameters or fixture data -- for these the table test asserts a
// literal 200, honoring the acceptance criterion's "200 on reads" directly.
// The remaining read routes need project/session/branch fixtures their OWN
// handler tests already cover; this test's job is the scope boundary, not
// re-proving every handler's happy path, so those are asserted only as
// "never scope-blocked" (see webRouteBlockedByScope).
// GET /api/status is deliberately NOT here even though it needs no query
// params: it 500s on a completely empty registry (registrysrc.Available()
// requires >=1 registered project, a pre-existing, pre-803 contract this
// test doesn't re-litigate), so it is asserted only as "never scope-blocked"
// below, same as /api/project.
var webReadRoutesExpectingPlainOK = map[string]bool{
	"GET /api/push/key":                     true,
	"GET /api/queue":                        true,
	"GET /api/roadmap":                      true,
	"GET /api/planning-sync":                true,
	"GET /api/collaboration":                true,
	"GET /api/collaboration/recovery-inbox": true,
	"GET /api/groups":                       true,
	"GET /api/themes":                       true,
	"GET /api/pair/devices":                 true,
	"GET /api/health":                       true,
	"GET /api/approvals":                    true,
	"GET /api/inbox":                        true,
	"GET /api/steps":                        true,
	"GET /api/chat/options":                 true,
}

// webRouteBlockedByScope reports whether w was rejected specifically by the
// per-device dispatch-scope gate (deviceScopeBlocksMutation), as opposed to
// any other reason a handler might 403 (AllowDispatch off, a
// paired-device-only endpoint like /api/comments, ...). The stable marker
// text makes the two distinguishable.
func webRouteBlockedByScope(w *httptest.ResponseRecorder) bool {
	return w.Code == http.StatusForbidden && strings.Contains(w.Body.String(), deviceScopeDeniedMessage)
}

func TestWebDispatchScopeCoversEveryMutatingRoute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t) // AllowDispatch: true, so only scope decides these cases

	if len(webRoutes) == 0 {
		t.Fatal("webRoutes is empty; the route table is the source of truth this test enumerates")
	}

	for _, rt := range webRoutes {
		rt := rt
		t.Run(rt.Method+" "+rt.Path, func(t *testing.T) {
			readToken, dispatchToken := webRoutesDispatchScopeFixture(t)

			readResp := webReq(t, s, rt.Method, rt.Path, readToken, "")

			if rt.requiresDispatchScope() {
				if !webRouteBlockedByScope(readResp) {
					t.Errorf("read-scoped device on a MUTATING route: status=%d body=%s, want 403 %q",
						readResp.Code, readResp.Body.String(), deviceScopeDeniedMessage)
				}
			} else {
				if webRouteBlockedByScope(readResp) {
					t.Errorf("read-scoped device scope-blocked on a READ (non-mutating) route: %s", readResp.Body.String())
				}
				key := rt.Method + " " + rt.Path
				if webReadRoutesExpectingPlainOK[key] && readResp.Code != http.StatusOK {
					t.Errorf("%s: status = %d, want 200 (no fixture required for this route)", key, readResp.Code)
				}
			}

			// A dispatch-scoped device and the static token must never be
			// scope-blocked, on ANY route -- mutating or not. They may still
			// fail for an unrelated, pre-existing reason (missing body
			// fields, a paired-device-only endpoint like /api/comments);
			// only the SCOPE gate's specific denial is asserted against here.
			for _, tok := range []string{dispatchToken, s.cfg.Token} {
				resp := webReq(t, s, rt.Method, rt.Path, tok, "")
				if webRouteBlockedByScope(resp) {
					t.Errorf("token %q should have dispatch power, got scope-blocked: %s", tok, resp.Body.String())
				}
			}
		})
	}
}

// TestWebDispatchScopeDispatchDeviceBehavesLikeStaticToken is the explicit
// "dispatch tokens unchanged" + "the static token keeps dispatch power"
// acceptance case: for a representative set of mutating routes, a
// dispatch-scoped device and the static --token-file token must produce the
// IDENTICAL status code for the identical request -- proving the new scope
// gate adds nothing new for either of them.
func TestWebDispatchScopeDispatchDeviceBehavesLikeStaticToken(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	dispatchToken, _, err := mintDeviceTokenWithScope("dispatch-device", deviceScopeDispatch)
	if err != nil {
		t.Fatalf("mint dispatch-scoped device: %v", err)
	}

	// /api/comments and /api/interaction-events are deliberately absent: both
	// ALREADY require a paired-device token specifically and reject the
	// static token outright (handleAddLocalComment, handleMobileInteraction-
	// Events -- see TestMobileInteractionImportRequiresPairedDeviceAndKeeps
	// ContentFreeOrder), a pre-803 asymmetry this test doesn't re-litigate.
	// TestWebDispatchScopeCoversEveryMutatingRoute still proves neither is
	// scope-blocked for a dispatch-scoped device or the static token.
	cases := []struct {
		method, path, body string
	}{
		{"POST", "/api/dispatch", `{"action":"bogus","project":"foo"}`},
		{"POST", "/api/approvals/decision", `{}`},
		{"POST", "/api/inbox/decision", `{}`},
		{"POST", "/api/steps/answer", `{}`},
		{"POST", "/api/steps/done", `{}`},
		{"POST", "/api/chat/decision", `{}`},
		{"POST", "/api/chat/steer", `{}`},
		{"POST", "/api/conduct/plan", `{}`},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			staticResp := webReq(t, s, c.method, c.path, s.cfg.Token, c.body)
			deviceResp := webReq(t, s, c.method, c.path, dispatchToken, c.body)
			if staticResp.Code != deviceResp.Code {
				t.Errorf("status differs: static token = %d (%s), dispatch device = %d (%s)",
					staticResp.Code, staticResp.Body.String(), deviceResp.Code, deviceResp.Body.String())
			}
		})
	}
}

// TestLegacyDeviceWithEmptyScopeKeepsDispatchPower is the back-compat case
// recorded in the Mission 803 commit: a device paired BEFORE per-device
// scoping shipped has Scope == "" on disk. An in-place server upgrade must
// not silently downgrade it to read-only -- it keeps whatever power it had,
// which (pre-803) was full dispatch power whenever the server ran with
// --allow-dispatch.
func TestLegacyDeviceWithEmptyScopeKeepsDispatchPower(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)

	// Mint normally, then hand-clear Scope to simulate a pre-803 devices.json
	// entry (mintDeviceToken itself now always writes an explicit scope).
	token, name, err := mintDeviceTokenWithScope("legacy-iPad", "")
	if err != nil {
		t.Fatalf("mint legacy device: %v", err)
	}
	ds, err := loadDevices()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for i := range ds.Devices {
		if ds.Devices[i].Name == name {
			ds.Devices[i].Scope = "" // the pre-803 shape: the field didn't exist
			found = true
		}
	}
	if !found {
		t.Fatalf("minted device %q not found in devices.json", name)
	}
	if err := saveDevices(ds); err != nil {
		t.Fatal(err)
	}

	w := webReq(t, s, "POST", "/api/dispatch", token, `{"action":"ack","project":"foo"}`)
	if webRouteBlockedByScope(w) {
		t.Fatalf("legacy (empty-scope) device was scope-blocked: %d %s", w.Code, w.Body.String())
	}
	// (the request may still fail downstream for unrelated reasons -- e.g. no
	// "foo" project registered -- that's fine; only the scope gate matters here)
}

// TestWebUnpairCurrentExemptFromScopeGate confirms the one deliberate
// exemption: DELETE /api/pair/current always succeeds for ANY authenticated
// device regardless of scope, because self-revoke only ever reduces
// privilege.
func TestWebUnpairCurrentExemptFromScopeGate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	token, _, err := mintDeviceTokenWithScope("read-only-phone", deviceScopeRead)
	if err != nil {
		t.Fatal(err)
	}
	w := webReq(t, s, "DELETE", "/api/pair/current", token, "")
	if w.Code != http.StatusOK {
		t.Fatalf("read-scoped device self-unpair = %d, want 200: %s", w.Code, w.Body.String())
	}
}

// --- CLI: `commandem pair --scope` -----------------------------------------

func newPairCmd(serverURL, scope string) *cobra.Command {
	cmd := &cobra.Command{}
	cmd.Flags().Bool("list", false, "")
	cmd.Flags().String("revoke", "", "")
	cmd.Flags().String("name", "iPhone", "")
	cmd.Flags().String("url", serverURL, "")
	cmd.Flags().Bool("json", true, "")
	cmd.Flags().Bool("show-url", false, "")
	cmd.Flags().String("scope", scope, "")
	return cmd
}

func TestCmdPairScopeFlagDefaultsToRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(newWebServer(webConfig{Rate: webDefaultRate}))
	defer server.Close()
	cmd := newPairCmd(server.URL, "") // not set -> default

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	rc := cmdPair(cmd, nil)
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	if rc != 0 {
		t.Fatalf("cmdPair rc = %d, out = %s", rc, out)
	}

	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if m["scope"] != deviceScopeRead {
		t.Errorf("scope = %v, want %q (the least-surprise default for a NEW pairing)", m["scope"], deviceScopeRead)
	}
}

func TestCmdPairScopeFlagExplicitDispatch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(newWebServer(webConfig{Rate: webDefaultRate}))
	defer server.Close()
	cmd := newPairCmd(server.URL, "dispatch")

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	rc := cmdPair(cmd, nil)
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	if rc != 0 {
		t.Fatalf("cmdPair rc = %d, out = %s", rc, out)
	}

	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if m["scope"] != deviceScopeDispatch {
		t.Errorf("scope = %v, want %q", m["scope"], deviceScopeDispatch)
	}
}

func TestCmdPairScopeFlagRejectsUnknownValue(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cmd := newPairCmd("http://127.0.0.1:1", "superuser")

	oldErr := os.Stderr
	errR, errW, _ := os.Pipe()
	os.Stderr = errW
	rc := cmdPair(cmd, nil)
	_ = errW.Close()
	os.Stderr = oldErr
	errOut, _ := io.ReadAll(errR)

	if rc != 2 {
		t.Fatalf("rc = %d, want 2 (usage error)", rc)
	}
	if !strings.Contains(string(errOut), "--scope must be") {
		t.Fatalf("error lacks cause: %s", errOut)
	}
}

// --- `pair --list` / --json show scope --------------------------------------

func TestPairListShowsScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, _, err := mintDeviceTokenWithScope("watch", deviceScopeRead); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mintDeviceTokenWithScope("laptop-bridge", deviceScopeDispatch); err != nil {
		t.Fatal(err)
	}
	out := capturePairListJSON(t)
	var m struct {
		Devices []struct {
			Name  string `json:"name"`
			Scope string `json:"scope"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("pair --list --json output is not JSON: %v\n%s", err, out)
	}
	got := map[string]string{}
	for _, d := range m.Devices {
		got[d.Name] = d.Scope
	}
	if got["watch"] != deviceScopeRead {
		t.Errorf("watch scope = %q, want %q", got["watch"], deviceScopeRead)
	}
	if got["laptop-bridge"] != deviceScopeDispatch {
		t.Errorf("laptop-bridge scope = %q, want %q", got["laptop-bridge"], deviceScopeDispatch)
	}
}

// --- GET /api/pair/devices --------------------------------------------------

func TestHandlePairDevicesEndpoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	readToken, _, err := mintDeviceTokenWithScope("phone-a", deviceScopeRead)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mintDeviceTokenWithScope("phone-b", deviceScopeDispatch); err != nil {
		t.Fatal(err)
	}

	// Reachable even for a read-scoped device: it's status data, not a write.
	w := webReq(t, s, "GET", "/api/pair/devices", readToken, "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "token_hash") {
		t.Fatal("GET /api/pair/devices leaked a token hash field")
	}
	var resp struct {
		Devices []struct {
			Name  string `json:"name"`
			Scope string `json:"scope"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	scopeOf := map[string]string{}
	for _, d := range resp.Devices {
		scopeOf[d.Name] = d.Scope
	}
	if scopeOf["phone-a"] != deviceScopeRead || scopeOf["phone-b"] != deviceScopeDispatch {
		t.Errorf("scopes = %+v", scopeOf)
	}
}
