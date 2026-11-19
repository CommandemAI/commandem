package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

func auditPrivacyFixture(t *testing.T, sensitive bool) (project, marker, canary string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude"))
	t.Setenv("PATH", "/usr/bin:/bin")
	directory := t.TempDir()
	// The original guard receives its real outgoing audit prompt and private
	// target cwd. No privacy API, acknowledgement or scanner setting is altered.
	t.Chdir(directory)
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("/usr/bin/git", append([]string{"-C", directory}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com",
			"GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com")
		if _, err := c.CombinedOutput(); err != nil {
			t.Fatalf("fixture Git setup failed: %v", err)
		}
	}
	git("init", "-b", "main")
	path := filepath.Join(directory, "fixture.txt")
	if err := os.WriteFile(path, []byte("ordinary fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "fixture.txt")
	git("commit", "-m", "feat: audit fixture")
	canary = "AKIA" + strings.Repeat("6", 16)
	value := "ordinary changed fixture\n"
	if sensitive {
		value = "token=" + canary + "\n"
	}
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
	marker = filepath.Join(home, "fake-claude.calls")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	binary := filepath.Join(home, "fixture-claude")
	// Drain stdin before responding: runClaudeCLI (internal/llm/llm.go)
	// delivers the prompt over a pipe via a background copy goroutine and
	// then asserts the reader was fully drained (it must treat an
	// exec-package-swallowed EPIPE as a real transport failure, not a
	// silent success -- see the "claude input transport incomplete"
	// comment there). A script that never reads stdin can legitimately
	// race that copy goroutine under load and exit before it is
	// scheduled, closing the pipe's read end first and handing the copy
	// an EPIPE -- a genuine flake in the FIXTURE, not in production (a
	// real `claude` CLI must consume the prompt to answer it). `cat`
	// guarantees the goroutine's write always completes before this
	// script's own canned output does.
	script := "#!/bin/sh\ncat >/dev/null\nprintf 'call\\n' >> " + quote(marker) + "\nprintf 'NO SIGNIFICANT FINDINGS\\n'\n"
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", binary)
	project = "AuditPrivacyFixture"
	if _, err := registry.Register(registry.ProjectConfig{Name: project, WorkingDir: directory}); err != nil {
		t.Fatal(err)
	}
	return project, marker, canary
}

func auditPrivacyPersisted(t *testing.T, canary string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(support.Path("audits.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), canary) {
		t.Error("persisted audit leaked synthetic sensitive input")
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly one durable disposition, got %d", len(lines))
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &object); err != nil {
		t.Fatal(err)
	}
	return object
}

func requireAuditPrivacySkip(t *testing.T, object map[string]any) {
	t.Helper()
	if object["status"] != "skipped" {
		t.Errorf("overall status=%v, want skipped", object["status"])
	}
	verdicts, ok := object["verdicts"].([]any)
	if !ok || len(verdicts) != 1 {
		t.Fatal("exactly one disclosed judge disposition required")
	}
	judge, ok := verdicts[0].(map[string]any)
	if !ok {
		t.Fatal("judge disposition is not object")
	}
	if judge["status"] != "skipped" || judge["skip_reason"] != "privacy_gate" || judge["classification"] != "internal" {
		t.Errorf("missing typed judge skip: status=%v reason=%v classification=%v",
			judge["status"], judge["skip_reason"], judge["classification"])
	}
	if v, ok := judge["findings"].(string); ok && v != "" {
		t.Error("privacy skip manufactured findings")
	}
	if v, ok := object["synthesis"].(string); ok && v != "" {
		t.Error("all-skipped panel synthesized content")
	}
	for _, key := range []string{"findings", "scored_findings"} {
		if values, ok := object[key].([]any); ok && len(values) > 0 {
			t.Errorf("all-skipped %s must be empty", key)
		}
	}
}

func TestAuditPrivacySkipJSONAndPersistenceLaunchNoProvider(t *testing.T) {
	project, marker, canary := auditPrivacyFixture(t, true)
	code, output := execVerbStdout(t, "audit", project, "--agents", "claude", "--model", "sonnet",
		"--execute", "--json", "--min-confidence", "0")
	if code != 0 {
		t.Errorf("named cadence skip exit=%d, want0", code)
	}
	if strings.Contains(output, canary) {
		t.Error("JSON leaked synthetic sensitive input")
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(output), &object); err != nil {
		t.Fatal("audit stdout must remain machine-readable JSON")
	}
	requireAuditPrivacySkip(t, object)
	requireAuditPrivacySkip(t, auditPrivacyPersisted(t, canary))
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("privacy-blocked all-skipped panel launched fake provider")
	}
}

func TestAuditPrivacySkipHumanOutputIsExplicitAndLaunchesNoProvider(t *testing.T) {
	project, marker, canary := auditPrivacyFixture(t, true)
	code, output := execVerb(t, "audit", project, "--agents", "claude", "--model", "sonnet",
		"--execute", "--min-confidence", "0")
	if code != 0 {
		t.Errorf("named cadence skip exit=%d, want0", code)
	}
	if !strings.Contains(output, "skipped: privacy gate") || !strings.Contains(output, "classification=internal") {
		t.Error("human output does not disclose fixed privacy skip and classification")
	}
	if strings.Contains(output, canary) || strings.Contains(output, "NO SIGNIFICANT FINDINGS") {
		t.Error("skip leaked input or manufactured a clean audit")
	}
	requireAuditPrivacySkip(t, auditPrivacyPersisted(t, canary))
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("privacy skip retried provider in a secondary phase")
	}
}

func TestAuditHealthyOppositeCompletesExactlyOneFakeClaudeQuery(t *testing.T) {
	project, marker, canary := auditPrivacyFixture(t, false)
	code, output := execVerbStdout(t, "audit", project, "--agents", "claude", "--model", "sonnet",
		"--execute", "--json", "--min-confidence", "0")
	if code != 0 {
		t.Fatalf("healthy fake audit exit=%d", code)
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(output), &object); err != nil {
		t.Fatal(err)
	}
	if object["status"] != "completed" {
		t.Errorf("healthy status=%v", object["status"])
	}
	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal("healthy opposite fake-provider invocation not witnessed")
	}
	if string(raw) != "call\n" {
		t.Error("healthy no-findings query must invoke fake provider exactly once")
	}
	if auditPrivacyPersisted(t, canary)["status"] != "completed" {
		t.Error("healthy durable result lost completed status")
	}
}

// A real post-primary privacy change in the private fixture distinguishes a
// secondary gate refusal from both initial skips and ordinary scoring errors.
func TestAuditDisclosesSecondaryConfidencePrivacySkipWithoutRetry(t *testing.T) {
	project, marker, canary := auditPrivacyFixture(t, false)
	binary := os.Getenv("COMMANDEM_CLAUDE_BIN")
	// cat drains stdin before responding -- see the comment in
	// auditPrivacyFixture on why an unread stdin races runClaudeCLI's
	// pipe-copy goroutine under load.
	script := "#!/bin/sh\ncat >/dev/null\n"
	script += "printf 'call\\n' >> '" + strings.ReplaceAll(marker, "'", "'\"'\"'") + "'\n"
	script += "printf 'name = \"AuditPrivacyFixture\"\\n[privacy]\\nclassification = \"restricted\"\\n' > commandem.toml\n"
	script += "printf '1. Fixture correctness finding\\nEvidence: fixture-only condition.\\n'\n"
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	code, output := execVerbStdout(t, "audit", project, "--agents", "claude", "--model", "sonnet",
		"--execute", "--json", "--min-confidence", "80")
	if code != 0 {
		t.Errorf("partially completed audit exit=%d, want0", code)
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(output), &object); err != nil {
		t.Fatal("audit output must remain JSON")
	}
	if object["status"] != "partial" {
		t.Errorf("secondary skip overallstatus=%v, want partial", object["status"])
	}
	stages, ok := object["stage_outcomes"].([]any)
	if !ok {
		t.Error("secondary privacy refusal needs explicit stage_outcomes")
	}
	matched := 0
	for _, raw := range stages {
		item, ok := raw.(map[string]any)
		if ok && item["stage"] == "confidence" && item["status"] == "skipped" &&
			item["skip_reason"] == "privacy_gate" && item["classification"] == "restricted" {
			matched++
		}
	}
	if matched != 1 {
		t.Errorf("expected exactly one typed secondary privacy skip, got%d", matched)
	}
	calls, err := os.ReadFile(marker)
	if err != nil || string(calls) != "call\n" {
		t.Error("secondary gate must refuse before a second fake-provider launch")
	}
	persisted := auditPrivacyPersisted(t, canary)
	if persisted["status"] != "partial" {
		t.Error("secondary skip absent from durable outcome")
	}
	if strings.Contains(output, canary) {
		t.Error("secondary privacy disposition leaked input")
	}
}

// This exercises the real cmdAudit selection path: Antigravity is a genuinely
// cheaper (zero-cost) available seat whose real policy posture refuses the
// confidential project, while privately declared commercial Claude is allowed.
// Gate receipt counts witness attempts even though refused binaries never run.
func TestAuditMixedPanelDoesNotReselectCheaperPrivacyBlockedJudge(t *testing.T) {
	project, marker, canary := auditPrivacyFixture(t, false)
	if err := os.WriteFile("commandem.toml", []byte("name = \"AuditPrivacyFixture\"\n[privacy]\nclassification = \"confidential\"\nminimum_posture = \"attested_no_training\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := agentaccount.SetDataUse("claude", agentaccount.DefaultName,
		"commercial", "unknown", 0, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	claude := os.Getenv("COMMANDEM_CLAUDE_BIN")
	// cat drains stdin before responding -- see the comment in
	// auditPrivacyFixture on why an unread stdin races runClaudeCLI's
	// pipe-copy goroutine under load.
	script := "#!/bin/sh\ncat >/dev/null\n"
	script += "printf 'call\\n' >> " + quote(marker) + "\n"
	script += "count=$(/usr/bin/wc -l < " + quote(marker) + ")\ncase \"$count\" in\n"
	script += "*1*) printf '1. Fixture correctness finding\\nEvidence: fixture-only condition.\\n' ;;\n"
	script += "*2*) printf '[90]\\n' ;;\n*) printf 'CONSENSUS: Fixture finding.\\nDISAGREEMENTS: None.\\nUNIQUE: claude.\\n' ;;\nesac\n"
	if err := os.WriteFile(claude, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	deniedMarker := filepath.Join(t.TempDir(), "antigravity.calls")
	denied := filepath.Join(t.TempDir(), "fixture-agy")
	if err := os.WriteFile(denied, []byte("#!/bin/sh\nprintf 'unexpected\\n' >> "+quote(deniedMarker)+"\nexit 99\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", denied)
	code, output := execVerbStdout(t, "audit", project, "--agents", "antigravity,claude",
		"--model", "claude=sonnet", "--execute", "--json", "--min-confidence", "80")
	if code != 0 {
		t.Errorf("mixed completed/skipped audit exit=%d", code)
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(output), &object); err != nil {
		t.Fatal("mixed audit must emit JSON")
	}
	if object["status"] != "partial" {
		t.Errorf("mixed overall status=%v", object["status"])
	}
	verdicts, ok := object["verdicts"].([]any)
	if !ok || len(verdicts) != 2 {
		t.Fatal("mixed panel must preserve both seats")
	}
	for _, raw := range verdicts {
		if v, ok := raw.(map[string]any); ok {
			t.Logf("MIXED_INSTRUMENT judge=%v status=%v class=%v error=%v", v["judge"], v["status"], v["classification"], v["err"])
		}
	}
	blocked, ok0 := verdicts[0].(map[string]any)
	completed, ok1 := verdicts[1].(map[string]any)
	if !ok0 || !ok1 {
		t.Fatal("mixed verdicts must be objects")
	}
	if blocked["judge"] != "antigravity" || blocked["status"] != "skipped" ||
		blocked["skip_reason"] != "privacy_gate" || blocked["classification"] != "confidential" {
		t.Error("first exact cheaper seat lacks genuine typed skip")
	}
	if completed["judge"] != "claude" || completed["status"] != "completed" {
		t.Error("healthy second seat must complete without changing order")
	}
	calls, err := os.ReadFile(marker)
	if err != nil || string(calls) != "call\ncall\ncall\n" {
		t.Error("completed Claude must provide primary, confidence and synthesis exactly once each")
	}
	if _, err := os.Stat(deniedMarker); !os.IsNotExist(err) {
		t.Error("blocked Antigravity binary launched")
	}
	receipts, err := privacyreceipt.Recent(100)
	if err != nil {
		t.Fatal(err)
	}
	attempts, allows := 0, 0
	for _, receipt := range receipts {
		if receipt.Provider == "antigravity" {
			attempts++
		}
		if receipt.Provider == "claude" && receipt.Decision == "allow" {
			allows++
		}
	}
	if attempts != 1 {
		t.Errorf("blocked cheaper seat privacy checks=%d, want only one primary attempt", attempts)
	}
	if allows != 3 {
		t.Errorf("healthy Claude allowed queries=%d, want3", allows)
	}
	if object["synthesis"] == "" || object["synthesis"] == nil {
		t.Error("completed seat synthesis missing")
	}
	if auditPrivacyPersisted(t, canary)["status"] != "partial" {
		t.Error("mixed durable outcome lost partial status")
	}
}
