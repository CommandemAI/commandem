package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/errleak"
	"github.com/CommandemAI/commandem/internal/registry"
)

// webLeakRoutes are the web/mobile API routes (the phone and the Outpost node
// share these handlers). The sweep drives each with malformed and hostile
// input and asserts no response body carries a path, a trace, a token or a raw
// Go error string.
var webLeakRoutes = []string{
	"/api/admiral", "/api/admiral/say", "/api/approvals", "/api/approvals/decision", "/api/bots", "/api/bridge",
	"/api/chat", "/api/chat/decision", "/api/chat/options", "/api/chat/steer", "/api/collaboration",
	"/api/collaboration/recovery-inbox", "/api/comments", "/api/conduct/execute", "/api/conduct/plan",
	"/api/dispatch", "/api/groups", "/api/health", "/api/inbox", "/api/inbox/decision", "/api/interaction-events",
	"/api/link/challenge", "/api/link/poll", "/api/link/request", "/api/pair", "/api/pair/current",
	"/api/pair/devices", "/api/pair/preflight", "/api/planning-sync", "/api/project", "/api/project/diff",
	"/api/project/news", "/api/projects", "/api/push/key", "/api/push/subscribe", "/api/push/test",
	"/api/push/unsubscribe", "/api/queue", "/api/roadmap", "/api/run/diff", "/api/session", "/api/session/archive",
	"/api/sessions", "/api/status", "/api/steps", "/api/steps/answer", "/api/steps/done", "/api/swarm",
	"/api/swarms", "/api/themes",
}

func TestWebAPIResponsesNeverLeakInternalErrors(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "CFFIXED_USER_HOME"} {
		t.Setenv(key, root)
	}
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	// Corrupt state where the handlers expect files: a directory in place of a
	// registry file makes reads fail with an OS error that names the path.
	_ = os.MkdirAll(filepath.Join(root, "support", "projects.json"), 0o700)
	// Registered projects that cannot be read: a manifest that is a directory
	// (the OS error names its path), a corrupt manifest, and a folder that is
	// gone. Handlers that aggregate projects must not echo any of that.
	for name, setup := range map[string]func(dir string){
		"leakdir": func(dir string) { _ = os.MkdirAll(filepath.Join(dir, registry.ManifestName), 0o700) },
		"leakcorrupt": func(dir string) {
			_ = os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte("[[mission\nid = "), 0o600)
		},
		"leakgone": func(dir string) { _ = os.RemoveAll(dir) },
	} {
		dir := filepath.Join(root, "projects", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		setup(dir)
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatal(err)
		}
	}
	s := newTestWebServer(t)
	bodies := []string{
		``, `{`, `{"a":`, `null`, `[]`, `"x"`, `{"project":"../../etc/passwd"}`,
		`{"project":"nope","id":"nope","session":"../../x","run":"nope","action":"kill"}`,
		strings.Repeat("x", 4096),
	}
	var findings []string
	for _, route := range webLeakRoutes {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
			for _, body := range bodies {
				for _, query := range []string{"", "?project=nope&id=nope&session=../../x&run=nope"} {
					var r *http.Request
					if body == "" {
						r = httptest.NewRequest(method, route+query, nil)
					} else {
						r = httptest.NewRequest(method, route+query, strings.NewReader(body))
						r.Header.Set("Content-Type", "application/json")
					}
					r.Header.Set("Authorization", "Bearer test-web-token")
					r.RemoteAddr = "127.0.0.1:50000"
					w := httptest.NewRecorder()
					func() {
						defer func() {
							if p := recover(); p != nil {
								findings = append(findings, method+" "+route+query+": handler panicked")
							}
						}()
						s.ServeHTTP(w, r)
					}()
					for _, f := range errleak.Check(w.Body.String(), root, "test-web-token") {
						if !strings.Contains(w.Header().Get("Content-Type"), "text/event-stream") {
							findings = append(findings, method+" "+route+query+" body="+clipLeak(body)+" -> "+f+" | "+clipLeak(w.Body.String()))
						}
					}
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, f := range findings {
		key := f
		if i := strings.Index(f, " body="); i > 0 {
			key = f[:strings.Index(f, "?")+0]
			if j := strings.Index(f, " -> "); j > 0 {
				key = f[:i] + f[j:]
			}
		}
		if !seen[key] {
			seen[key] = true
			t.Error(f)
		}
	}
}

func clipLeak(s string) string {
	if len(s) > 90 {
		return s[:90] + "..."
	}
	return s
}

// The roadmap aggregate answers 503 when a project's roadmap cannot be read.
// The roadmap package already words each cause without the path (seen in the
// 2026-12-04 sweep: no leak found here), so this pins that: the 503 keeps its
// error and source_errors keys, names the failing project, and carries no
// path, trace or raw Go error.
func TestWebRoadmapSourceErrorsHidePaths(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "CFFIXED_USER_HOME"} {
		t.Setenv(key, root)
	}
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	dir := filepath.Join(root, "projects", "leakdir")
	if err := os.MkdirAll(filepath.Join(dir, registry.ManifestName), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "leakdir", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	w := webReq(t, newTestWebServer(t), http.MethodGet, "/api/roadmap", "test-web-token", "")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("fixture did not reach the source-error path: status %d body %s", w.Code, w.Body.String())
	}
	if f := errleak.Check(w.Body.String(), root); len(f) != 0 {
		t.Fatalf("roadmap 503 leaks %v: %s", f, w.Body.String())
	}
	var body struct {
		Error        string            `json:"error"`
		SourceErrors map[string]string `json:"source_errors"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error == "" || len(body.SourceErrors) != 1 || body.SourceErrors["leakdir"] == "" {
		t.Fatalf("503 must keep error and source_errors and name the failing project: %s", w.Body.String())
	}
}
