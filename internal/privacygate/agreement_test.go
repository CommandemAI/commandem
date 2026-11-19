package privacygate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

// TestEvaluateMatchesGate pins the invariant the 2026-09-23 audit found
// broken: `privacy evaluate` reported block on a workspace walk while every
// real launch recorded allow, because the gate scanned only the prompt. Both
// surfaces now call Decide, so agreement is structural -- this test proves the
// structure by driving the preview path and the launch path over one fixture
// and comparing the decision AND the reason recorded in privacy_receipts.jsonl.
func TestEvaluateMatchesGate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	dir := t.TempDir()
	body := "name = \"fixture\"\n[privacy]\nclassification = \"confidential\"\n"
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	// A credential in a workspace FILE, not in the prompt: the exact shape the
	// prompt-only gate was blind to.
	secret := "AKIA" + strings.Repeat("7", 16)
	if err := os.WriteFile(filepath.Join(dir, "config.env"), []byte("AWS_ACCESS_KEY_ID="+secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	preview, err := Decide(Request{WorkingDir: dir, Provider: "local", Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Scope != ScopeWorkspace {
		t.Fatalf("a confidential project must be evaluated at workspace scope, got %q", preview.Scope)
	}
	if preview.Decision.Decision != privacy.DecisionBlock {
		t.Fatalf("preview should block on a workspace credential: %+v", preview.Decision)
	}

	_, launchErr := Check(Request{WorkingDir: dir, Provider: "local", Prompt: "hello", Unattended: true})
	if !IsRefusal(launchErr) {
		t.Fatalf("the launch must refuse exactly what the preview blocked, got %v", launchErr)
	}
	receipts, err := privacyreceipt.Recent(1)
	if err != nil || len(receipts) != 1 {
		t.Fatalf("read receipt: count=%d err=%v", len(receipts), err)
	}
	if receipts[0].Decision != string(preview.Decision.Decision) || receipts[0].Rule != preview.Decision.Reason {
		t.Fatalf("receipt disagrees with the preview: receipt=%s/%q preview=%s/%q",
			receipts[0].Decision, receipts[0].Rule, preview.Decision.Decision, preview.Decision.Reason)
	}
	if strings.Contains(receipts[0].Rule, secret) {
		t.Fatal("receipt leaked the matched credential")
	}
}

// A project whose classification does not authorize workspace enforcement stays
// prompt-only and SAYS so, rather than silently implying a workspace claim.
func TestDecideStaysPromptScopedForOrdinaryProjects(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name = \"fixture\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.env"), []byte("AKIA"+strings.Repeat("7", 16)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Decide(Request{WorkingDir: dir, Provider: "local", Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Scope != ScopePrompt {
		t.Fatalf("scope = %q, want prompt", result.Scope)
	}
	if result.Decision.Decision != privacy.DecisionAllow {
		t.Fatalf("an internal project must not be blocked by an unscanned file: %+v", result.Decision)
	}
}

// The workspace scan is cached per HEAD sha + classification hash so a
// multi-turn run does not re-walk the tree on every turn.
func TestWorkspaceScanCachesPerProjectState(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy := privacy.ProjectPolicy{Classification: privacy.ClassificationConfidential}
	first, err := WorkspaceScan(dir, policy)
	if err != nil {
		t.Fatal(err)
	}
	// A file added after the first scan must NOT appear: the cache key is
	// unchanged, which is the whole point of not re-walking every turn.
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("world\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := WorkspaceScan(dir, policy)
	if err != nil {
		t.Fatal(err)
	}
	if second.FilesScanned != first.FilesScanned {
		t.Fatalf("cache miss: %d then %d", first.FilesScanned, second.FilesScanned)
	}
	// A changed classification is a different key and re-scans.
	changed, err := WorkspaceScan(dir, privacy.ProjectPolicy{Classification: privacy.ClassificationRestricted})
	if err != nil {
		t.Fatal(err)
	}
	if changed.FilesScanned != 2 {
		t.Fatalf("a classification change must re-scan, got %d files", changed.FilesScanned)
	}
}
