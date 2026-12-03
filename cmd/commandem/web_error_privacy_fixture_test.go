package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
)

func webErrorPrivacyState(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "synthetic-private-error-marker")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal("construct isolated state")
	}
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	return root
}

func requireWebErrorPrivacy(t *testing.T, w *httptest.ResponseRecorder, status int, code string, markers ...string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("HTTP status = %d, want %d", w.Code, status)
	}
	for _, marker := range markers {
		if strings.Contains(w.Body.String(), marker) {
			t.Error("remote body contains synthetic internal or request data")
		}
	}
	var response map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response["error"] == "" {
		t.Fatal("response no longer has a JSON error string")
	}
	if code != "" && response["code"] != code {
		t.Error("response is missing the shared failure kind")
	}
	if code == "server" && response["error"] != "Commandem hit an error while answering." {
		t.Error("server error does not use the shared public wording")
	}
}

func TestWebProjectDiffRegistryFailureKeepsLocalDetailsPrivate(t *testing.T) {
	root := webErrorPrivacyState(t)
	if err := os.WriteFile(filepath.Join(root, "projects"), nil, 0o600); err != nil {
		t.Fatal("construct unreadable registry directory")
	}
	w := webReq(t, newTestWebServer(t), http.MethodGet, "/api/project/diff?name=fixture", "test-web-token", "")
	requireWebErrorPrivacy(t, w, http.StatusInternalServerError, "server", root, "synthetic-private-error-marker")
}

func TestWebProjectDiffGitFailureKeepsLocalDetailsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a Unix executable with a missing interpreter")
	}
	root := webErrorPrivacyState(t)
	bin := t.TempDir()
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal("construct synthetic git project")
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "fixture", WorkingDir: repo}); err != nil {
		t.Fatal("register synthetic git project")
	}
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/commandem-fixture-no-such-interpreter\n"), 0o700); err != nil {
		t.Fatal("construct fake git executable")
	}
	t.Setenv("PATH", bin)
	w := webReq(t, newTestWebServer(t), http.MethodGet, "/api/project/diff?name=fixture", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("HTTP status = %d, want preserved 200 diff contract", w.Code)
	}
	var response contract.ProjectDiffResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal("decode project diff envelope")
	}
	if response.Error != "Commandem hit an error while answering." || response.Dirty || len(response.Files) != 0 {
		t.Error("failed diff must retain its error field without exposing subprocess detail")
	}
	var shape map[string]json.RawMessage
	if json.Unmarshal(w.Body.Bytes(), &shape) != nil {
		t.Fatal("decode diff response keys")
	}
	for _, key := range []string{"project", "working_dir", "dirty", "files", "error"} {
		if _, ok := shape[key]; !ok {
			t.Error("failed diff lost an existing response key")
		}
	}
	if _, ok := shape["code"]; ok {
		t.Error("HTTP 200 diff gained the standalone HTTP error shape")
	}
	if strings.Contains(response.Error, bin) || strings.Contains(response.Error, root) {
		t.Error("project diff error exposes a private execution path")
	}
}

func TestWebSessionErrorsDoNotEchoPathsOrInvalidInputs(t *testing.T) {
	root := webErrorPrivacyState(t)
	dir := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "fixture", WorkingDir: dir}); err != nil {
		t.Fatal("register synthetic chat project")
	}
	s := newTestWebServer(t)
	const requestToken = "synthetic-request-token-fixture"
	marker := "Bearer " + requestToken
	for _, tc := range []struct {
		name  string
		query string
		code  string
		http  int
	}{
		{"session list", "/api/sessions?project=fixture&provider=" + url.QueryEscape(marker), "server", http.StatusInternalServerError},
		{"session paging", "/api/session?project=fixture&id=gone&limit=" + url.QueryEscape(marker), "", http.StatusBadRequest},
		{"missing session", "/api/session?project=fixture&provider=local&id=gone", "", http.StatusNotFound},
		{"unsupported transcript backend", "/api/session?project=fixture&id=gone&provider=" + url.QueryEscape(marker), "unknown", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := webReq(t, s, http.MethodGet, tc.query, "test-web-token", "")
			requireWebErrorPrivacy(t, w, tc.http, tc.code, root, "synthetic-private-error-marker", requestToken)
		})
	}
}

func TestWebApprovalAndDeviceReadErrorsDoNotEchoPaths(t *testing.T) {
	root := webErrorPrivacyState(t)
	if err := os.WriteFile(filepath.Join(root, "approvals"), nil, 0o600); err != nil {
		t.Fatal("construct unreadable approval directory")
	}
	if err := os.Mkdir(filepath.Join(root, "devices.json"), 0o700); err != nil {
		t.Fatal("construct unreadable device store")
	}
	s := newTestWebServer(t)
	for _, path := range []string{"/api/approvals", "/api/pair/devices"} {
		w := webReq(t, s, http.MethodGet, path, "test-web-token", "")
		requireWebErrorPrivacy(t, w, http.StatusInternalServerError, "server", root, "synthetic-private-error-marker")
	}
}

func TestWebChatReturnedStorageFailureDoesNotEchoPath(t *testing.T) {
	root, providerStarted := webPrivacyErrorFixture(t, "classification = \"internal\"\n")
	if err := os.WriteFile(filepath.Join(root, "state", "incognito"), nil, 0o600); err != nil {
		t.Fatal("construct unreadable incognito state")
	}
	events := webPrivacyErrorRequest(t, newTestWebServer(t), `{"project":"web-privacy-fixture","message":"fixture","agent":"claude","privacy_mode":"incognito","incognito":true}`)
	if _, err := os.Stat(providerStarted); !os.IsNotExist(err) {
		t.Fatal("synthetic startup failure must happen before provider launch")
	}
	if len(events) != 1 || webPrivacyErrorString(t, events[0], "event") != "error" {
		t.Fatal("storage failure did not produce the ordinary NDJSON fallback")
	}
	message := webPrivacyErrorString(t, events[0], "message")
	if strings.Contains(message, root) {
		t.Error("NDJSON fallback exposed the private fixture path")
	}
	if message != "Commandem hit an error while answering." {
		t.Error("NDJSON fallback does not use the shared public wording")
	}
	if len(events[0]) != 2 {
		t.Error("NDJSON fallback unexpectedly changed its wire keys")
	}
}
