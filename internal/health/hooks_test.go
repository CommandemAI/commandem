package health

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPrePushHookLockstep pins the embedded distribution copy byte-identical
// to the canonical scripts/git-hooks/pre-push. go:embed cannot reach outside
// the package dir, so the copy exists on purpose -- this test is what makes
// the duplication safe (edit the canonical script, `cp` it here, or this
// fails).
func TestPrePushHookLockstep(t *testing.T) {
	canonical, err := os.ReadFile(filepath.Join("..", "..", "scripts", "git-hooks", "pre-push"))
	if err != nil {
		t.Fatalf("read canonical hook: %v", err)
	}
	if string(canonical) != prePushHookScript {
		t.Fatalf("internal/health/prepush_hook.sh has drifted from scripts/git-hooks/pre-push; re-copy it (cp scripts/git-hooks/pre-push internal/health/prepush_hook.sh)")
	}
}

// The check + fix pair for the roadmap-binding pre-push hook: missing ->
// fixable fail; apply installs; re-check passes; a FOREIGN hook is reported
// non-fixable and never clobbered (apply-time re-verify included).
func TestRoadmapPushBindingCheckAndFix(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}

	r := checkRoadmapPushBinding(dir)
	if r.Status != StatusFail || !r.Fixable {
		t.Fatalf("missing hook: got status=%s fixable=%v, want fail/fixable", r.Status, r.Fixable)
	}
	if !ApplyFix("proj", dir, &r) {
		t.Fatal("ApplyFix failed on a plain repo")
	}
	if r2 := checkRoadmapPushBinding(dir); r2.Status != StatusPass {
		t.Fatalf("after apply: got %s (%s), want pass", r2.Status, r2.Message)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".git", "hooks", "pre-push"))
	if err != nil || len(data) == 0 {
		t.Fatalf("installed hook unreadable: %v", err)
	}

	// Foreign hook: reported, not fixable, not clobbered.
	foreign := t.TempDir()
	if err := os.MkdirAll(filepath.Join(foreign, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	foreignHook := filepath.Join(foreign, ".git", "hooks", "pre-push")
	if err := os.WriteFile(foreignHook, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rf := checkRoadmapPushBinding(foreign)
	if rf.Status != StatusFail || rf.Fixable {
		t.Fatalf("foreign hook: got status=%s fixable=%v, want fail/not-fixable", rf.Status, rf.Fixable)
	}
	// Even a direct apply call must refuse (apply-time re-verify).
	if applyFixRoadmapPushBinding(foreign, &rf) {
		t.Fatal("applyFix clobbered a foreign pre-push hook")
	}
	after, _ := os.ReadFile(foreignHook)
	if string(after) != "#!/bin/sh\necho mine\n" {
		t.Fatalf("foreign hook bytes changed: %q", after)
	}
}

// The memory-capture pair: missing -> fixable; apply creates the capture-only
// script; a foreign post-commit is APPENDED to (compose semantics), with the
// foreign content preserved; a gitdir-pointer repo resolves to the real dir.
func TestMemoryCaptureCheckAndFix(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := checkMemoryCaptureHook(dir)
	if r.Status != StatusFail || !r.Fixable {
		t.Fatalf("missing hook: got status=%s fixable=%v, want fail/fixable", r.Status, r.Fixable)
	}
	if !ApplyFix("proj", dir, &r) {
		t.Fatal("ApplyFix failed on a plain repo")
	}
	data, err := os.ReadFile(filepath.Join(dir, ".git", "hooks", "post-commit"))
	if err != nil {
		t.Fatal(err)
	}
	// Capture-only: the installed script must NOT carry the rebuild half.
	if got := string(data); got != "#!/bin/sh\n"+captureLine {
		t.Fatalf("installed script not capture-only: %q", got)
	}
	if r2 := checkMemoryCaptureHook(dir); r2.Status != StatusPass {
		t.Fatalf("after apply: got %s, want pass", r2.Status)
	}

	// Foreign post-commit: append, preserve, pass.
	foreign := t.TempDir()
	if err := os.MkdirAll(filepath.Join(foreign, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(foreign, ".git", "hooks", "post-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rf := checkMemoryCaptureHook(foreign)
	if rf.Status != StatusFail || !rf.Fixable {
		t.Fatalf("foreign hook: got status=%s fixable=%v, want fail/fixable (append semantics)", rf.Status, rf.Fixable)
	}
	if !ApplyFix("proj", foreign, &rf) {
		t.Fatal("ApplyFix failed on a foreign post-commit")
	}
	after, _ := os.ReadFile(hook)
	if got := string(after); got != "#!/bin/sh\necho mine\n"+captureLine {
		t.Fatalf("append did not preserve foreign content: %q", got)
	}

	// gitdir pointer repo (iCloud hygiene layout).
	ptr := t.TempDir()
	real := filepath.Join(ptr, ".git.nosync")
	if err := os.MkdirAll(filepath.Join(real, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ptr, ".git"), []byte("gitdir: .git.nosync\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rp := checkMemoryCaptureHook(ptr)
	if rp.Status != StatusFail || !rp.Fixable {
		t.Fatalf("pointer repo: got status=%s fixable=%v", rp.Status, rp.Fixable)
	}
	if !ApplyFix("proj", ptr, &rp) {
		t.Fatal("ApplyFix failed on a gitdir-pointer repo")
	}
	if _, err := os.Stat(filepath.Join(real, "hooks", "post-commit")); err != nil {
		t.Fatalf("hook not written through the gitdir pointer: %v", err)
	}
}

// A non-git dir skips both checks (fleet safety: health must not fail on
// registry entries that aren't repos).
func TestHookChecksSkipNonGit(t *testing.T) {
	dir := t.TempDir()
	if r := checkRoadmapPushBinding(dir); r.Status != StatusSkip {
		t.Fatalf("pre-push on non-git: got %s, want skip", r.Status)
	}
	if r := checkMemoryCaptureHook(dir); r.Status != StatusSkip {
		t.Fatalf("post-commit on non-git: got %s, want skip", r.Status)
	}
}
