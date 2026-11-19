package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestParseSilentFailureFindingsTolerance(t *testing.T) {
	clean := `{"findings":[{"file":"a.go","line":5,"severity":"CRITICAL","issue":"swallowed error","evidence":"_ = err"}]}`
	for name, in := range map[string]string{
		"clean":  clean,
		"fenced": "```json\n" + clean + "\n```",
		"prose":  "Here you go:\n" + clean + "\nLet me know if you need more.",
	} {
		findings, ok := parseSilentFailureFindings(in)
		if !ok {
			t.Fatalf("%s: parse failed", name)
		}
		if len(findings) != 1 || findings[0].Severity != "CRITICAL" || findings[0].File != "a.go" {
			t.Errorf("%s: findings = %+v", name, findings)
		}
	}
	if _, ok := parseSilentFailureFindings("the model just rambled, no JSON"); ok {
		t.Error("garbage must refuse to parse, never fabricate")
	}
}

// fakeLensProvider is a fake llm.Provider standing in for a real model so
// the lens tests never spend real tokens.
type fakeLensProvider struct {
	out        string
	err        error
	lastPrompt string
}

func (f *fakeLensProvider) Name() string                  { return "fake-lens" }
func (f *fakeLensProvider) Available() bool               { return true }
func (f *fakeLensProvider) CostPerMillionTokens() float64 { return 0 }
func (f *fakeLensProvider) Query(prompt string, maxTokens int) (string, error) {
	f.lastPrompt = prompt
	return f.out, f.err
}

func TestRunSilentFailureLensUsesCandidatesAndProvider(t *testing.T) {
	dir := t.TempDir()
	src := "package demo\n\nfunc broken() error {\n\t_, err := risky()\n\t_ = err\n\treturn nil\n}\n\nfunc risky() (int, error) { return 0, nil }\n"
	if err := os.WriteFile(filepath.Join(dir, "demo.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	diff := `diff --git a/demo.go b/demo.go
--- a/demo.go
+++ b/demo.go
@@ -0,0 +1,9 @@
+package demo
+
+func broken() error {
+	_, err := risky()
+	_ = err
+	return nil
+}
+
+func risky() (int, error) { return 0, nil }
`
	fake := &fakeLensProvider{out: `{"findings":[{"file":"demo.go","line":5,"severity":"CRITICAL","issue":"swallowed error","evidence":"_ = err"}]}`}
	got := runSilentFailureLens(dir, diff, fake, "fake-lens")

	if !got.Available || got.Provider != "fake-lens" {
		t.Fatalf("result = %+v", got)
	}
	if len(got.Candidates) == 0 {
		t.Errorf("deterministic pre-pass must have found the swallowed error: %+v", got)
	}
	if len(got.Findings) != 1 || got.Findings[0].Severity != "CRITICAL" {
		t.Errorf("findings = %+v", got.Findings)
	}
	// The lens is not prompt-only: the candidates must actually have been
	// fed into the model's prompt.
	if !strings.Contains(fake.lastPrompt, "swallowed_error") {
		t.Errorf("prompt did not include the deterministic candidate:\n%s", fake.lastPrompt)
	}
}

func TestRunSilentFailureLensNilQuerierKeepsCandidatesVisible(t *testing.T) {
	dir := t.TempDir()
	src := "package demo\n\nfunc broken() error {\n\t_, err := risky()\n\t_ = err\n\treturn nil\n}\n\nfunc risky() (int, error) { return 0, nil }\n"
	if err := os.WriteFile(filepath.Join(dir, "demo.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	diff := `diff --git a/demo.go b/demo.go
--- a/demo.go
+++ b/demo.go
@@ -0,0 +1,9 @@
+package demo
+
+func broken() error {
+	_, err := risky()
+	_ = err
+	return nil
+}
+
+func risky() (int, error) { return 0, nil }
`
	got := runSilentFailureLens(dir, diff, nil, "")
	if got.Available {
		t.Errorf("a nil querier must report unavailable, got %+v", got)
	}
	if len(got.Candidates) == 0 {
		t.Error("a missing model must never also hide the free, deterministic candidates")
	}
}

func TestRunSilentFailureLensQueryErrorKeepsCandidatesVisible(t *testing.T) {
	dir := t.TempDir()
	src := "package demo\n\nfunc broken() error {\n\t_, err := risky()\n\t_ = err\n\treturn nil\n}\n\nfunc risky() (int, error) { return 0, nil }\n"
	os.WriteFile(filepath.Join(dir, "demo.go"), []byte(src), 0o644)
	diff := "diff --git a/demo.go b/demo.go\n--- a/demo.go\n+++ b/demo.go\n@@ -0,0 +1,9 @@\n+package demo\n+\n+func broken() error {\n+\t_, err := risky()\n+\t_ = err\n+\treturn nil\n+}\n+\n+func risky() (int, error) { return 0, nil }\n"
	fake := &fakeLensProvider{err: errors.New("down")}
	got := runSilentFailureLens(dir, diff, fake, "fake-lens")
	if got.Available {
		t.Errorf("a query error must report unavailable, got %+v", got)
	}
	if len(got.Candidates) == 0 {
		t.Error("a failed model call must never also hide the free, deterministic candidates")
	}
}

// TestCmdReviewUnknownLensExitsTwo: an unsupported --lens value is a usage
// error, validated before any project resolution.
func TestCmdReviewUnknownLensExitsTwo(t *testing.T) {
	code, out := execVerb(t, "review", "whatever-unregistered", "--lens", "bogus")
	if code != 2 || !strings.Contains(out, `unknown --lens "bogus"`) {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

// TestCmdReviewLensSilentFailureNoChangesReportsUnavailable needs no
// provider at all: the diff-empty path returns before any resolution.
func TestCmdReviewLensSilentFailureNoChangesReportsUnavailable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-qm", "init")
	if _, err := registry.Register(registry.ProjectConfig{Name: "lensclean", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "review", "lensclean", "--lens", "silent-failure", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	jsonPart := extractJSONObject(t, out)
	var wrapper struct {
		SilentFailureReview SilentFailureReview `json:"silent_failure_review"`
	}
	if err := json.Unmarshal([]byte(jsonPart), &wrapper); err != nil {
		t.Fatalf("decode: %v\nraw: %s", err, out)
	}
	if wrapper.SilentFailureReview.Available {
		t.Errorf("a clean tree must report unavailable, got %+v", wrapper.SilentFailureReview)
	}
	if wrapper.SilentFailureReview.Reason != "no uncommitted changes to analyze" {
		t.Errorf("reason = %q", wrapper.SilentFailureReview.Reason)
	}
}

// fakeOpenAICompatibleServer stands in for a local model server (ollama/LM
// Studio shape): it inspects the request's first message content and
// returns a canned response keyed by which prompt it is, so one server can
// play every role (main judge, confidence scorer, silent-failure lens)
// across these tests without spending a single real token.
func fakeOpenAICompatibleServer(t *testing.T, respond func(prompt string) string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &req)
		prompt := ""
		if len(req.Messages) > 0 {
			prompt = req.Messages[0].Content
		}
		content := respond(prompt)
		resp := map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": content}}},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func silentFailureLensResponder(prompt string) string {
	if strings.Contains(prompt, "SILENT FAILURE") {
		return `{"findings":[{"file":"demo.go","line":5,"severity":"CRITICAL","issue":"swallowed error in broken()","evidence":"_ = err"}]}`
	}
	return "NO SIGNIFICANT FINDINGS"
}

// TestCmdReviewLensSilentFailureWithLocalProvider drives the full CLI path
// (cmdReview -> cmdReviewSilentFailure -> resolveStructuredProvider("local")
// -> runSilentFailureLens) against a fake local model server: real
// deterministic candidates feed a real (fake) model call over HTTP, with
// zero real tokens spent.
func TestCmdReviewLensSilentFailureWithLocalProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	srv := fakeOpenAICompatibleServer(t, silentFailureLensResponder)
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", srv.URL)
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "fake-local")

	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	base := "package demo\n\nfunc doWork() error {\n\t_, err := risky()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n\nfunc risky() (int, error) { return 0, nil }\n"
	os.WriteFile(filepath.Join(dir, "demo.go"), []byte(base), 0o644)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-qm", "feat: initial")
	dirty := "package demo\n\nfunc doWork() error {\n\t_, err := risky()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n\nfunc broken() error {\n\t_, err := risky()\n\t_ = err\n\treturn nil\n}\n\nfunc risky() (int, error) { return 0, nil }\n"
	os.WriteFile(filepath.Join(dir, "demo.go"), []byte(dirty), 0o644)

	if _, err := registry.Register(registry.ProjectConfig{Name: "lensdirty", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}

	code, out := execVerb(t, "review", "lensdirty", "--lens", "silent-failure", "--model", "local", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	jsonPart := extractJSONObject(t, out)
	var wrapper struct {
		SilentFailureReview SilentFailureReview `json:"silent_failure_review"`
	}
	if err := json.Unmarshal([]byte(jsonPart), &wrapper); err != nil {
		t.Fatalf("decode: %v\nraw: %s", err, out)
	}
	sr := wrapper.SilentFailureReview
	if !sr.Available {
		t.Fatalf("expected available review, got %+v", sr)
	}
	foundSwallowed := false
	for _, c := range sr.Candidates {
		if c.Pattern == "swallowed_error" {
			foundSwallowed = true
		}
	}
	if !foundSwallowed {
		t.Errorf("deterministic pre-pass must flag the newly added swallowed error: %+v", sr.Candidates)
	}
	if len(sr.Findings) != 1 || sr.Findings[0].Severity != "CRITICAL" {
		t.Errorf("model findings = %+v", sr.Findings)
	}
}

// extractJSONObject pulls the JSON object out of execVerb's combined
// stdout+stderr capture (stderr diagnostics carry no braces on this path,
// so first-'{' to last-'}' is safe -- the same tolerant extraction
// parseStructuredReview and parseSilentFailureFindings use).
func extractJSONObject(t *testing.T, out string) string {
	t.Helper()
	start := strings.IndexByte(out, '{')
	end := strings.LastIndexByte(out, '}')
	if start < 0 || end <= start {
		t.Fatalf("no JSON object found in output: %q", out)
	}
	return out[start : end+1]
}
