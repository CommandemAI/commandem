package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func isolateWebDispatchErrorState(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "synthetic-dispatch-private-state")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal("construct synthetic web support directory")
	}
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	return root
}

func TestWebDispatchSubprocessErrorsKeepMutationEnvelopePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a Unix executable")
	}
	root := isolateWebDispatchErrorState(t)
	marker := strings.Repeat("synthetic", 4)
	t.Setenv("COMMANDEM_WEB_DISPATCH_FIXTURE_MARKER", marker)
	t.Setenv("COMMANDEM_WEB_DISPATCH_FIXTURE_PATH", root)
	failing := filepath.Join(root, "fixture-failing")
	script := "#!/bin/sh\nprintf 'Authorization: Basic %s %s\\n' " +
		"\"$COMMANDEM_WEB_DISPATCH_FIXTURE_MARKER\" \"$COMMANDEM_WEB_DISPATCH_FIXTURE_PATH\" >&2\nexit 21\n"
	if err := os.WriteFile(failing, []byte(script), 0o700); err != nil {
		t.Fatal("construct failing subprocess fixture")
	}
	successful := filepath.Join(root, "fixture-successful")
	if err := os.WriteFile(successful, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal("construct successful subprocess fixture")
	}
	missing := filepath.Join(root, "fixture-missing")
	for _, endpoint := range []struct {
		name, path, body, safe string
		failureStatus          int
	}{
		{"dispatch", "/api/dispatch", `{"action":"ack","project":"fixture"}`,
			"Commandem hit an error while answering.", http.StatusOK},
		{"inbox decision", "/api/inbox/decision", `{"kind":"plan","ref":"1751-abc","decision":"approve"}`,
			"Could not apply the plan decision. Refresh Needs You to check whether it is still pending.", http.StatusConflict},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			for _, bin := range []string{failing, missing, successful} {
				s := newTestWebServer(t, func(c *webConfig) { c.BinPath = bin })
				w := webReq(t, s, http.MethodPost, endpoint.path, "test-web-token", endpoint.body)
				wantStatus := endpoint.failureStatus
				if bin == successful {
					wantStatus = http.StatusOK
				}
				if w.Code != wantStatus {
					t.Fatalf("HTTP status = %d, want %d", w.Code, wantStatus)
				}
				if strings.Contains(w.Body.String(), marker) || strings.Contains(w.Body.String(), filepath.Base(root)) {
					t.Error("mutation response reflected synthetic subprocess detail")
				}
				var body map[string]json.RawMessage
				if json.Unmarshal(w.Body.Bytes(), &body) != nil {
					t.Fatal("decode frozen mutation envelope")
				}
				if bin == successful {
					if len(body) != 1 || string(body["ok"]) != "true" {
						t.Error("success response keys or action outcome changed")
					}
					continue
				}
				var message string
				if len(body) != 2 || string(body["ok"]) != "false" ||
					json.Unmarshal(body["error"], &message) != nil || message != endpoint.safe {
					t.Error("failure response did not preserve ok/error keys and safe wording")
				}
			}
		})
	}
}

func TestWebDispatchValidationKeepsHintWithoutReflectingInput(t *testing.T) {
	isolateWebDispatchErrorState(t)
	marker := "synthetic-unknown-action-marker"
	w := webReq(t, newTestWebServer(t), http.MethodPost, "/api/dispatch", "test-web-token",
		`{"action":"`+marker+`","project":"fixture"}`)
	var body webDispatchResponse
	if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &body) != nil ||
		body.OK || !strings.Contains(body.Error, "unknown action") {
		t.Fatal("unknown action did not return its existing validation hint")
	}
	if strings.Contains(w.Body.String(), marker) {
		t.Error("4xx validation reflected the invalid action")
	}
}

func TestWebProjectReadersWithholdColdRegistryFailure(t *testing.T) {
	root := isolateWebDispatchErrorState(t)
	if err := os.WriteFile(filepath.Join(root, "projects"), nil, 0o600); err != nil {
		t.Fatal("construct unreadable fixture project registry")
	}
	s := newTestWebServer(t)
	for _, path := range []string{"/api/status", "/api/project?name=fixture"} {
		w := webReq(t, s, http.MethodGet, path, "test-web-token", "")
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("HTTP status = %d, want 500", w.Code)
		}
		if strings.Contains(w.Body.String(), filepath.Base(root)) {
			t.Error("project reader reflected a synthetic registry path")
		}
		var body map[string]string
		if json.Unmarshal(w.Body.Bytes(), &body) != nil ||
			body["code"] != "server" || body["error"] != "Commandem hit an error while answering." {
			t.Error("read error failed the shared HTTP contract")
		}
	}
}
