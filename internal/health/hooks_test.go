package health

import (
	"os"
	"path/filepath"
	"strings"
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

	r := checkRoadmapPushBinding(dir, defaultPosture())
	if r.Status != StatusFail || !r.Fixable {
		t.Fatalf("missing hook: got status=%s fixable=%v, want fail/fixable", r.Status, r.Fixable)
	}
	if !ApplyFix("proj", dir, &r) {
		t.Fatal("ApplyFix failed on a plain repo")
	}
	if r2 := checkRoadmapPushBinding(dir, defaultPosture()); r2.Status != StatusPass {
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
	rf := checkRoadmapPushBinding(foreign, defaultPosture())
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
	r := checkMemoryCaptureHook(dir, defaultPosture())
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
	if r2 := checkMemoryCaptureHook(dir, defaultPosture()); r2.Status != StatusPass {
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
	rf := checkMemoryCaptureHook(foreign, defaultPosture())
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
	rp := checkMemoryCaptureHook(ptr, defaultPosture())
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
	if r := checkRoadmapPushBinding(dir, defaultPosture()); r.Status != StatusSkip {
		t.Fatalf("pre-push on non-git: got %s, want skip", r.Status)
	}
	if r := checkMemoryCaptureHook(dir, defaultPosture()); r.Status != StatusSkip {
		t.Fatalf("post-commit on non-git: got %s, want skip", r.Status)
	}
}

// An installed copy that carries our marker but differs from the current
// embedded script is "outdated": fixable, and apply UPDATES IN PLACE -- this
// is how a fleet sweep rolls out hook changes (the content compare IS the
// version check; no stamp to drift).
func TestManagedHookOutdatedUpdatesInPlace(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	hookPath := filepath.Join(dir, ".git", "hooks", "pre-push")
	stale := "#!/usr/bin/env bash\n# commandem pre-push: OLD VERSION\nexit 0\n"
	if err := os.WriteFile(hookPath, []byte(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	r := checkRoadmapPushBinding(dir, defaultPosture())
	if r.Status != StatusFail || !r.Fixable || !strings.Contains(r.Message, "outdated") {
		t.Fatalf("stale marked copy: got status=%s fixable=%v msg=%q, want fail/fixable/outdated", r.Status, r.Fixable, r.Message)
	}
	if !ApplyFix("proj", dir, &r) {
		t.Fatal("ApplyFix refused to update our own stale copy")
	}
	after, err := os.ReadFile(hookPath)
	if err != nil || string(after) != prePushHookScript {
		t.Fatalf("update-in-place did not land the current script")
	}
	if r2 := checkRoadmapPushBinding(dir, defaultPosture()); r2.Status != StatusPass {
		t.Fatalf("after update: got %s, want pass", r2.Status)
	}
}

// The ticket-stamp prepare-commit-msg hook rides the same managed-hook
// contract: missing -> fixable install; foreign -> refused, never clobbered.
func TestTicketStampCheckAndFix(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := checkTicketStampHook(dir, defaultPosture())
	if r.Status != StatusFail || !r.Fixable {
		t.Fatalf("missing hook: got status=%s fixable=%v, want fail/fixable", r.Status, r.Fixable)
	}
	if !ApplyFix("proj", dir, &r) {
		t.Fatal("ApplyFix failed on a plain repo")
	}
	data, err := os.ReadFile(filepath.Join(dir, ".git", "hooks", "prepare-commit-msg"))
	if err != nil || string(data) != prepareMsgHookScript {
		t.Fatalf("installed prepare-commit-msg is not the embedded script: %v", err)
	}
	if r2 := checkTicketStampHook(dir, defaultPosture()); r2.Status != StatusPass {
		t.Fatalf("after apply: got %s, want pass", r2.Status)
	}

	foreign := t.TempDir()
	if err := os.MkdirAll(filepath.Join(foreign, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	fh := filepath.Join(foreign, ".git", "hooks", "prepare-commit-msg")
	if err := os.WriteFile(fh, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rf := checkTicketStampHook(foreign, defaultPosture())
	if rf.Status != StatusFail || rf.Fixable {
		t.Fatalf("foreign hook: got status=%s fixable=%v, want fail/not-fixable", rf.Status, rf.Fixable)
	}
	if applyFixTicketStampHook(foreign, &rf) {
		t.Fatal("applyFix clobbered a foreign prepare-commit-msg hook")
	}
	after, _ := os.ReadFile(fh)
	if string(after) != "#!/bin/sh\necho mine\n" {
		t.Fatalf("foreign hook bytes changed: %q", after)
	}
}
