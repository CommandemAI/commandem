package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/audit"
	"github.com/CommandemAI/commandem/internal/registry"
)

// TestFilterVerdictsForSynthesisDropsHiddenFindings is the Mission-841
// synthesis-ordering requirement: the committee report must be built from
// only the VISIBLE findings, so a low-confidence nitpick never pollutes
// consensus/disagreement naming -- while the original verdicts (tested
// separately) stay unfiltered for honesty.
func TestFilterVerdictsForSynthesisDropsHiddenFindings(t *testing.T) {
	verdicts := []audit.Verdict{
		{Judge: "claude", Findings: "1. real bug\n2. pre-existing nit"},
		{Judge: "local", Err: "down"},
	}
	scored := []audit.ScoredFinding{
		{Judge: "claude", Text: "1. real bug", Confidence: 90, Hidden: false},
		{Judge: "claude", Text: "2. pre-existing nit", Confidence: 30, Hidden: true},
	}
	out := filterVerdictsForSynthesis(verdicts, scored)
	if len(out) != 2 {
		t.Fatalf("out = %+v", out)
	}
	if out[0].Findings != "1. real bug" {
		t.Errorf("claude's synthesis input must drop the hidden nitpick, got %q", out[0].Findings)
	}
	if strings.Contains(out[0].Findings, "pre-existing nit") {
		t.Errorf("hidden finding leaked into the synthesis input: %q", out[0].Findings)
	}
	if out[1].Err != "down" || out[1].Findings != "" {
		t.Errorf("an abstained judge must be passed through unchanged: %+v", out[1])
	}
}

func TestFilterVerdictsForSynthesisAllHiddenYieldsExplicitNote(t *testing.T) {
	verdicts := []audit.Verdict{{Judge: "claude", Findings: "1. nitpick"}}
	scored := []audit.ScoredFinding{{Judge: "claude", Text: "1. nitpick", Confidence: 10, Hidden: true}}
	out := filterVerdictsForSynthesis(verdicts, scored)
	if out[0].Findings != "NO FINDINGS ABOVE THE CONFIDENCE THRESHOLD" {
		t.Errorf("all-hidden judge must say so explicitly, not render empty: %q", out[0].Findings)
	}
}

func TestVisibleFindingsFiltersHidden(t *testing.T) {
	scored := []audit.ScoredFinding{
		{Judge: "a", Text: "x", Hidden: false},
		{Judge: "a", Text: "y", Hidden: true},
	}
	got := visibleFindings(scored)
	if len(got) != 1 || got[0].Text != "x" {
		t.Errorf("visibleFindings = %+v", got)
	}
}

// TestAuditUnknownLensExitsTwo validates --lens before any project
// resolution, matching the review verb's same contract.
func TestAuditUnknownLensExitsTwo(t *testing.T) {
	code, out := execVerb(t, "audit", "whatever-unregistered", "--lens", "bogus")
	if code != 2 || !strings.Contains(out, `unknown --lens "bogus"`) {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

// TestAuditConfidenceFilterAndSilentFailureLensIntegration is the
// Mission-841 + Mission-842 end-to-end acceptance test: one free ("local")
// judge produces one high-confidence real bug and one low-confidence
// nitpick; the nitpick must survive in the raw judge output but be marked
// Hidden (never dropped) in scored_findings, absent from the final
// "findings" view, counted in filtered_count -- and because the panel's
// only seated judge is free, the silent-failure lens folds in
// automatically ("if cheap") and reports the deterministic pre-pass's
// swallowed-error candidate plus the model's verification.
func TestAuditConfidenceFilterAndSilentFailureLensIntegration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)

	srv := fakeOpenAICompatibleServer(t, func(prompt string) string {
		switch {
		case strings.Contains(prompt, "scoring code-review findings"):
			return "[92, 40]"
		case strings.Contains(prompt, "SILENT FAILURE"):
			return `{"findings":[{"file":"demo.go","line":5,"severity":"CRITICAL","issue":"swallowed error in broken()","evidence":"_ = err"}]}`
		case strings.Contains(prompt, "independent judge on a multi-model audit committee"):
			return "1. real race condition on shared map\n2. pre-existing style nit, already present elsewhere"
		default:
			return "NO SIGNIFICANT FINDINGS"
		}
	})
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

	if _, err := registry.Register(registry.ProjectConfig{Name: "auditconf", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}

	code, out := execVerb(t, "audit", "auditconf", "--agents", "local", "--execute", "--json", "--min-confidence", "80")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	jsonPart := extractJSONObject(t, out)
	var rec struct {
		Verdicts       []audit.Verdict       `json:"verdicts"`
		ScoredFindings []audit.ScoredFinding `json:"scored_findings"`
		Findings       []audit.ScoredFinding `json:"findings"`
		FilteredCount  int                   `json:"filtered_count"`
		MinConfidence  int                   `json:"min_confidence"`
		SilentFailure  *SilentFailureReview  `json:"silent_failure"`
	}
	if err := json.Unmarshal([]byte(jsonPart), &rec); err != nil {
		t.Fatalf("decode: %v\nraw: %s", err, out)
	}

	// 1. The raw judge output (never filtered) still carries the nitpick.
	if len(rec.Verdicts) != 1 || !strings.Contains(rec.Verdicts[0].Findings, "pre-existing style nit") {
		t.Fatalf("raw verdicts must keep the nitpick verbatim: %+v", rec.Verdicts)
	}

	// 2. scored_findings marks everything -- never silently dropped.
	if len(rec.ScoredFindings) != 2 {
		t.Fatalf("scored_findings = %+v, want 2 (never dropped)", rec.ScoredFindings)
	}
	var sawHighConfidence, sawLowConfidenceHidden bool
	for _, sf := range rec.ScoredFindings {
		if sf.Confidence == 92 && !sf.Hidden {
			sawHighConfidence = true
		}
		if sf.Confidence == 40 && sf.Hidden {
			sawLowConfidenceHidden = true
		}
	}
	if !sawHighConfidence || !sawLowConfidenceHidden {
		t.Errorf("scored_findings = %+v, want one visible 92 and one hidden 40", rec.ScoredFindings)
	}

	// 3. The final "findings" view excludes the hidden nitpick.
	if len(rec.Findings) != 1 || strings.Contains(rec.Findings[0].Text, "pre-existing style nit") {
		t.Errorf("findings (final view) = %+v, must exclude the hidden nitpick", rec.Findings)
	}

	// 4. filtered_count discloses the hidden count.
	if rec.FilteredCount != 1 {
		t.Errorf("filtered_count = %d, want 1", rec.FilteredCount)
	}
	if rec.MinConfidence != 80 {
		t.Errorf("min_confidence = %d, want 80", rec.MinConfidence)
	}

	// 5. The silent-failure lens folded in automatically (the only seated
	// judge is free) and reports the deterministic candidate + the model's
	// verified finding.
	if rec.SilentFailure == nil || !rec.SilentFailure.Available {
		t.Fatalf("silent_failure lens must fold in when the only judge is free: %+v", rec.SilentFailure)
	}
	foundSwallowed := false
	for _, c := range rec.SilentFailure.Candidates {
		if c.Pattern == "swallowed_error" {
			foundSwallowed = true
		}
	}
	if !foundSwallowed {
		t.Errorf("silent_failure candidates = %+v, want a swallowed_error hit", rec.SilentFailure.Candidates)
	}
	if len(rec.SilentFailure.Findings) != 1 || rec.SilentFailure.Findings[0].Severity != "CRITICAL" {
		t.Errorf("silent_failure findings = %+v", rec.SilentFailure.Findings)
	}

	// Human-readable mode: the disclosure line names the hidden count, and
	// the committee section surfaces the lens.
	_, humanOut := execVerb(t, "audit", "auditconf", "--agents", "local", "--execute", "--min-confidence", "80")
	if !strings.Contains(humanOut, "1 low-confidence finding(s) hidden") {
		t.Errorf("human output missing the disclosure line:\n%s", humanOut)
	}
	if !strings.Contains(humanOut, "silent-failure lens") {
		t.Errorf("human output missing the silent-failure lens section:\n%s", humanOut)
	}
}

// TestAuditMinConfidenceZeroShowsEverythingInHumanOutput proves the
// documented escape hatch end-to-end: --min-confidence 0 must print the
// nitpick instead of hiding it.
func TestAuditMinConfidenceZeroShowsEverythingInHumanOutput(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)

	srv := fakeOpenAICompatibleServer(t, func(prompt string) string {
		switch {
		case strings.Contains(prompt, "scoring code-review findings"):
			return "[92, 40]"
		case strings.Contains(prompt, "independent judge on a multi-model audit committee"):
			return "1. real race condition on shared map\n2. pre-existing style nit"
		default:
			return "NO SIGNIFICANT FINDINGS"
		}
	})
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", srv.URL)
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "fake-local")

	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-qm", "feat: first")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	if _, err := registry.Register(registry.ProjectConfig{Name: "auditzero", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}

	_, out := execVerb(t, "audit", "auditzero", "--agents", "local", "--execute", "--min-confidence", "0")
	if !strings.Contains(out, "pre-existing style nit") {
		t.Errorf("--min-confidence 0 must show the low-confidence finding, got:\n%s", out)
	}
	if strings.Contains(out, "finding(s) hidden") {
		t.Errorf("--min-confidence 0 must hide nothing, got:\n%s", out)
	}
}
