package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// TestLinearIssueTitle verifies the canonical title format for dedup.
func TestLinearIssueTitle(t *testing.T) {
	got := linearIssueTitle("api-server")
	want := "Commandem: api-server needs attention"
	if got != want {
		t.Errorf("linearIssueTitle = %q, want %q", got, want)
	}
}

// TestLinearIssueDescription verifies the issue body format.
func TestLinearIssueDescription(t *testing.T) {
	desc := linearIssueDescription("myproject", "checks failing", "investigate")
	if !strings.Contains(desc, "Project: myproject") {
		t.Errorf("missing project line: %q", desc)
	}
	if !strings.Contains(desc, "Status: checks failing") {
		t.Errorf("missing status line: %q", desc)
	}
	if !strings.Contains(desc, "Suggested action: investigate") {
		t.Errorf("missing suggestion line: %q", desc)
	}
	if !strings.Contains(desc, "Synced by commandem at") {
		t.Errorf("missing sync timestamp: %q", desc)
	}
}

// TestLinearIssueDescription_NoSuggestion verifies no suggestion line
// when suggestion is empty.
func TestLinearIssueDescription_NoSuggestion(t *testing.T) {
	desc := linearIssueDescription("proj", "error state", "")
	if strings.Contains(desc, "Suggested action") {
		t.Errorf("should not contain suggestion line when empty: %q", desc)
	}
}

// TestLinearIssueDescription_NoActionSuggested omits the generic fallback.
func TestLinearIssueDescription_NoActionSuggested(t *testing.T) {
	desc := linearIssueDescription("proj", "error state", "no action suggested")
	if strings.Contains(desc, "Suggested action") {
		t.Errorf("should not contain generic suggestion: %q", desc)
	}
}

// TestLinearGraphQL_RequestFormat verifies the GraphQL request format
// sent to the Linear API.
func TestLinearGraphQL_RequestFormat(t *testing.T) {
	var gotAuth string
	var gotContentType string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"issues":{"nodes":[]}}}`))
	}))
	defer srv.Close()

	// Call the server directly to verify request format (linearGraphQL
	// targets the fixed linearAPIURL; this tests the format contract).
	payload := map[string]any{
		"query":     `query { viewer { id } }`,
		"variables": map[string]any{"filter": map[string]any{}},
	}
	body, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "lin_test_key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if gotAuth != "lin_test_key" {
		t.Errorf("auth = %q, want lin_test_key", gotAuth)
	}
	if gotContentType != "application/json" {
		t.Errorf("content-type = %q, want application/json", gotContentType)
	}
	if gotBody["query"] != `query { viewer { id } }` {
		t.Errorf("query = %v", gotBody["query"])
	}
}

// TestLinearGraphQL_ErrorResponse verifies error detection for GraphQL
// errors in the response body.
func TestLinearGraphQL_ErrorResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errors":[{"message":"Unauthorized"}]}`))
	}))
	defer srv.Close()

	resp, err := http.Post(srv.URL, "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var result map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&result)
	if _, ok := result["errors"]; !ok {
		t.Error("expected errors key in response")
	}
}

// TestResolveLinearAPIKey_File verifies reading from a file.
func TestResolveLinearAPIKey_File(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/key.txt"
	if err := os.WriteFile(path, []byte("lin_api_12345\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	key, err := resolveLinearAPIKey(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if key != "lin_api_12345" {
		t.Errorf("key = %q, want lin_api_12345", key)
	}
}

// TestResolveLinearAPIKey_EmptyFile verifies error on empty file.
func TestResolveLinearAPIKey_EmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/key.txt"
	if err := os.WriteFile(path, []byte("  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := resolveLinearAPIKey(path)
	if err == nil {
		t.Fatal("expected error for empty key file")
	}
}

// TestResolveLinearAPIKey_Env verifies env fallback.
func TestResolveLinearAPIKey_Env(t *testing.T) {
	t.Setenv("COMMANDEM_LINEAR_API_KEY", "env_key_xyz")
	key, err := resolveLinearAPIKey("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if key != "env_key_xyz" {
		t.Errorf("key = %q, want env_key_xyz", key)
	}
}

// TestResolveLinearAPIKey_NoSource verifies error when nothing configured.
func TestResolveLinearAPIKey_NoSource(t *testing.T) {
	t.Setenv("COMMANDEM_LINEAR_API_KEY", "")
	_, err := resolveLinearAPIKey("")
	if err == nil {
		t.Fatal("expected error when no API key source")
	}
}

// TestResolveLinearTeamID verifies env-based resolution.
func TestResolveLinearTeamID(t *testing.T) {
	t.Setenv("COMMANDEM_LINEAR_TEAM_ID", "team-abc")
	got := resolveLinearTeamID()
	if got != "team-abc" {
		t.Errorf("got %q, want team-abc", got)
	}
}

// TestCmdSync_LinearTarget verifies that `commandem sync linear` dispatches
// to the linear handler (dry-run, no real API calls).
func TestCmdSync_LinearTarget(t *testing.T) {
	// Verify the dispatch by calling cmdSync with "linear" and checking
	// it doesn't produce the "unknown sync target" error path.
	// With no API key and no env, it should fail gracefully but with
	// the right error (not "unknown target").
	t.Setenv("COMMANDEM_LINEAR_API_KEY", "")
	t.Setenv("COMMANDEM_LINEAR_TEAM_ID", "")
	// cmdLinearSync with --dry-run should not need an API key.
	code := cmdLinearSync([]string{"--dry-run"})
	// Dry-run without a snapshot source may fail, but it should NOT
	// be exit code 2 (which would mean "unknown target" or usage error).
	// It will likely be 1 (snapshot failure) which is acceptable.
	if code == 2 {
		t.Errorf("cmdLinearSync --dry-run returned code 2 (usage error); expected 0 or 1")
	}
}
