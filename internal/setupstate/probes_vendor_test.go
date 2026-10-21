package setupstate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// ---- Wrangler: pure parser ----

func TestParseWranglerWhoamiAcceptsDocumentedShapes(t *testing.T) {
	for _, tc := range []struct {
		name, input, state, reason string
	}{
		{"logged_in", `{"loggedIn":true,"authType":"OAuth Token","email":"PRIVATE_CANARY@example.invalid","accounts":[{"id":"ACCOUNT_CANARY"}],"tokenPermissions":["account:read"]}`, "ok", "wrangler_whoami_logged_in"},
		{"logged_in_minimal", `{"loggedIn":true}`, "ok", "wrangler_whoami_logged_in"},
		{"logged_out", `{"loggedIn":false}`, "needs_attention", "wrangler_whoami_logged_out"},
		{"logged_out_with_reason_field", `{"loggedIn":false,"reason":"no-credentials-login-failed"}`, "needs_attention", "wrangler_whoami_logged_out"},
		{"case_alias", `{"LOGGEDIN":true}`, "ok", "wrangler_whoami_logged_in"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseWranglerWhoami([]byte(tc.input))
			if got != (WranglerStatusEvidence{State: tc.state, Reason: tc.reason}) {
				t.Fatalf("evidence=%+v", got)
			}
			data, err := json.Marshal(got)
			if err != nil || strings.Contains(string(data), "CANARY") || strings.Contains(string(data), "ACCOUNT") {
				t.Fatal("identity details leaked into evidence")
			}
		})
	}
}

func TestParseWranglerWhoamiRejectsInvalidShapes(t *testing.T) {
	for _, tc := range []struct{ name, input string }{
		{"empty", ""}, {"null_root", "null"}, {"array_root", "[]"}, {"empty_object", "{}"},
		{"missing_loggedin", `{"authType":"OAuth Token"}`},
		{"non_bool", `{"loggedIn":"true"}`},
		{"null_value", `{"loggedIn":null}`},
		{"duplicate", `{"loggedIn":true,"loggedIn":false}`},
		{"case_duplicate", `{"loggedIn":true,"LOGGEDIN":false}`},
		{"trailing_junk", `{"loggedIn":true}` + "broken"},
		{"malformed", `{"loggedIn":`},
		{"invalid_utf8", string([]byte{'{', '"', 0xff, '"', ':', 't', 'r', 'u', 'e', '}'})},
		{"oversized", strings.Repeat(" ", maxProbeOutput+1) + `{"loggedIn":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseWranglerWhoami([]byte(tc.input)); got != wranglerUnknown("wrangler_status_invalid") {
				t.Fatalf("evidence=%+v", got)
			}
		})
	}
}

// ---- Wrangler: process runner ----

type wranglerFake777 struct {
	runner  WranglerProbeRunner
	receipt string
}

func makeWranglerFake777(t *testing.T, script string) wranglerFake777 {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Unix fake process instrument; no Windows runtime claim")
	}
	root := t.TempDir()
	bin, receipt := filepath.Join(root, "wrangler"), filepath.Join(root, "argv")
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return wranglerFake777{receipt: receipt, runner: WranglerProbeRunner{Binary: bin, Env: []string{"WRANGLER_FAKE_ARGV=" + receipt}}}
}

func TestWranglerProbeExactCommandAndOutcome(t *testing.T) {
	for _, tc := range []struct {
		name, script, state, reason string
	}{
		{"logged_in", "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$WRANGLER_FAKE_ARGV\"\nprintf '{\"loggedIn\":true}'\n", "ok", "wrangler_whoami_logged_in"},
		{"logged_out_nonzero", "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$WRANGLER_FAKE_ARGV\"\nprintf '{\"loggedIn\":false}'\nexit 1\n", "needs_attention", "wrangler_whoami_logged_out"},
		{"nonzero_no_body", "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$WRANGLER_FAKE_ARGV\"\nexit 1\n", "unknown", "wrangler_probe_failed"},
		{"zero_malformed", "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$WRANGLER_FAKE_ARGV\"\nprintf 'not json'\n", "unknown", "wrangler_status_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := makeWranglerFake777(t, tc.script)
			got := f.runner.Probe(context.Background())
			if got != (WranglerStatusEvidence{State: tc.state, Reason: tc.reason}) {
				t.Fatalf("evidence=%+v", got)
			}
			raw, err := os.ReadFile(f.receipt)
			if err != nil || string(raw) != "whoami\n--json\n" {
				t.Fatal("instrument invalid: exact argv not delivered (never login, never show-token)")
			}
		})
	}
}

func TestWranglerProbeUnavailableAndPrecancelledNeverLaunch(t *testing.T) {
	f := makeWranglerFake777(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$WRANGLER_FAKE_ARGV\"\nprintf '{\"loggedIn\":true}'\n")
	for _, tc := range []struct {
		name string
		edit func(*WranglerProbeRunner)
	}{
		{"empty_binary", func(r *WranglerProbeRunner) { r.Binary = "" }},
		{"relative_binary", func(r *WranglerProbeRunner) { r.Binary = "wrangler" }},
		{"nil_environment", func(r *WranglerProbeRunner) { r.Env = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := f.runner
			tc.edit(&r)
			if got := r.Probe(context.Background()); got != wranglerUnknown("wrangler_probe_unavailable") {
				t.Fatalf("evidence=%+v", got)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := f.runner.Probe(ctx); got != wranglerUnknown("wrangler_probe_cancelled") {
		t.Fatalf("evidence=%+v", got)
	}
	if _, err := os.Stat(f.receipt); !os.IsNotExist(err) {
		t.Fatal("unavailable or pre-cancelled runner launched the fake")
	}
}

func TestWranglerProbeDeadline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix fake process instrument; no Windows runtime claim")
	}
	f := makeWranglerFake777(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$WRANGLER_FAKE_ARGV\"\nwhile :; do :; done\n")
	f.runner.Timeout = 200 * time.Millisecond
	got := f.runner.Probe(context.Background())
	if got != wranglerUnknown("wrangler_probe_timeout") {
		t.Fatalf("evidence=%+v", got)
	}
	if _, err := os.Stat(f.receipt); err != nil {
		t.Fatal("instrument invalid: deadline preceded child start")
	}
}

// ---- Notion ----

func TestNotionProbeNotConfiguredNeverRequests(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer server.Close()
	r := NotionProbeRunner{BaseURL: server.URL, Token: ""}
	if got := r.Probe(context.Background()); got != (NotionStatusEvidence{State: "not_configured", Reason: "notion_token_not_configured"}) {
		t.Fatalf("evidence=%+v", got)
	}
	if called {
		t.Fatal("an unconfigured token must never issue a request")
	}
}

func TestNotionProbeOutcomes(t *testing.T) {
	const canaryToken = "secret_SYNTHETIC_NOTION_TOKEN_CANARY"
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		timeout time.Duration
		state   string
		reason  string
	}{
		{"ok", func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+canaryToken {
				w.WriteHeader(http.StatusTeapot)
				return
			}
			if r.Header.Get("Notion-Version") == "" {
				w.WriteHeader(http.StatusTeapot)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"object":"user","id":"SYNTHETIC_USER_ID_CANARY","type":"bot"}`))
		}, 0, "ok", "notion_users_me_ok"},
		{"unauthorized", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"object":"error","status":401,"code":"unauthorized"}`))
		}, 0, "needs_attention", "notion_unauthorized"},
		{"forbidden", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}, 0, "needs_attention", "notion_unauthorized"},
		{"server_error", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}, 0, "unknown", "notion_unexpected_status"},
		{"ok_status_wrong_shape", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"object":"page"}`))
		}, 0, "unknown", "notion_response_invalid"},
		{"timeout", func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(300 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		}, 50 * time.Millisecond, "unknown", "notion_probe_timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()
			r := NotionProbeRunner{BaseURL: server.URL, Token: canaryToken, Timeout: tc.timeout}
			got := r.Probe(context.Background())
			if got != (NotionStatusEvidence{State: tc.state, Reason: tc.reason}) {
				t.Fatalf("evidence=%+v", got)
			}
			data, _ := json.Marshal(got)
			if strings.Contains(string(data), canaryToken) || strings.Contains(string(data), "CANARY") {
				t.Fatal("token or response identity leaked into evidence")
			}
		})
	}
}

func TestNotionProbeCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	r := NotionProbeRunner{BaseURL: server.URL, Token: "t"}
	if got := r.Probe(ctx); got != (NotionStatusEvidence{State: "unknown", Reason: "notion_probe_cancelled"}) {
		t.Fatalf("evidence=%+v", got)
	}
}

// ---- Linear ----

func TestLinearProbeNotConfiguredNeverRequests(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer server.Close()
	r := LinearProbeRunner{BaseURL: server.URL, APIKey: ""}
	if got := r.Probe(context.Background()); got != (LinearStatusEvidence{State: "not_configured", Reason: "linear_api_key_not_configured"}) {
		t.Fatalf("evidence=%+v", got)
	}
	if called {
		t.Fatal("an unconfigured API key must never issue a request")
	}
}

func TestLinearProbeOutcomes(t *testing.T) {
	const canaryKey = "lin_api_SYNTHETIC_CANARY"
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		timeout time.Duration
		state   string
		reason  string
	}{
		{"ok", func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != canaryKey || strings.Contains(r.Header.Get("Authorization"), "Bearer") {
				w.WriteHeader(http.StatusTeapot)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":{"viewer":{"id":"SYNTHETIC_VIEWER_ID_CANARY"}}}`))
		}, 0, "ok", "linear_viewer_ok"},
		{"unauthorized", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"errors":[{"message":"Authentication required"}]}`))
		}, 0, "needs_attention", "linear_unauthorized"},
		{"bad_request", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
		}, 0, "unknown", "linear_unexpected_status"},
		{"ok_but_errors_present", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":{"viewer":{"id":"X"}},"errors":[{"message":"partial"}]}`))
		}, 0, "unknown", "linear_response_invalid"},
		{"ok_empty_viewer", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":{"viewer":{"id":""}}}`))
		}, 0, "unknown", "linear_response_invalid"},
		{"timeout", func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(300 * time.Millisecond)
		}, 50 * time.Millisecond, "unknown", "linear_probe_timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.handler)
			defer server.Close()
			r := LinearProbeRunner{BaseURL: server.URL, APIKey: canaryKey, Timeout: tc.timeout}
			got := r.Probe(context.Background())
			if got != (LinearStatusEvidence{State: tc.state, Reason: tc.reason}) {
				t.Fatalf("evidence=%+v", got)
			}
			data, _ := json.Marshal(got)
			if strings.Contains(string(data), canaryKey) || strings.Contains(string(data), "CANARY") {
				t.Fatal("key or response identity leaked into evidence")
			}
		})
	}
}

func TestLinearProbeCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	r := LinearProbeRunner{BaseURL: server.URL, APIKey: "k"}
	if got := r.Probe(ctx); got != (LinearStatusEvidence{State: "unknown", Reason: "linear_probe_cancelled"}) {
		t.Fatalf("evidence=%+v", got)
	}
}

func TestVendorProbesNeverFollowRedirect(t *testing.T) {
	credentialServerHit := false
	credServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { credentialServerHit = true }))
	defer credServer.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, credServer.URL+"/steal", http.StatusFound)
	}))
	defer redirector.Close()
	nr := NotionProbeRunner{BaseURL: redirector.URL, Token: "t"}
	if got := nr.Probe(context.Background()); got.State != "unknown" {
		t.Fatalf("redirect must not be treated as success: %+v", got)
	}
	lr := LinearProbeRunner{BaseURL: redirector.URL, APIKey: "k"}
	if got := lr.Probe(context.Background()); got.State != "unknown" {
		t.Fatalf("redirect must not be treated as success: %+v", got)
	}
	if credentialServerHit {
		t.Fatal("credential-bearing request followed a redirect to a second host")
	}
}
