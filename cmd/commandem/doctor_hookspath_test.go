package main

import (
	"os"
	"path/filepath"
	"testing"
)

// brokenHooksPath decides whether a repo's guardrails are silently OFF. The
// asymmetry is the whole point: a MISSING directory means git runs no hooks at
// all (the 2026-09-06 rename fallout across Commandem/Exampleapp/Samplebot), while a
// path that merely points OUTSIDE the repo is a legitimate setup (.husky/_,
// shared hook dirs) and must never be touched.
func TestBrokenHooksPath(t *testing.T) {
	repo := t.TempDir()

	// Unset: the normal case -- .git/hooks is authoritative, nothing to report.
	if brokenHooksPath(repo, "") {
		t.Fatal("an unset core.hooksPath is healthy, not broken")
	}
	if brokenHooksPath(repo, "   ") {
		t.Fatal("whitespace-only must be treated as unset")
	}

	// Absolute path that does not exist -- the exact rename-leftover shape.
	if !brokenHooksPath(repo, "/Users/x/Code/scarcrux-commandem/.git/hooks") {
		t.Fatal("a missing absolute hooksPath means NO hooks run; must be reported")
	}

	// Relative path that does not exist.
	if !brokenHooksPath(repo, "hooks-that-do-not-exist") {
		t.Fatal("a missing relative hooksPath must be reported")
	}

	// Relative path that EXISTS (the .husky/_ shape) -- legitimate, hands off.
	husky := filepath.Join(repo, ".husky", "_")
	if err := os.MkdirAll(husky, 0o755); err != nil {
		t.Fatal(err)
	}
	if brokenHooksPath(repo, ".husky/_") {
		t.Fatal("an existing relative hooksPath is a legitimate setup, never reported")
	}

	// Absolute path that EXISTS but is outside the repo -- also legitimate
	// (a deliberately shared hooks dir); only provable breakage is reported.
	shared := t.TempDir()
	if brokenHooksPath(repo, shared) {
		t.Fatal("an existing hooksPath outside the repo must not be reported")
	}

	// A FILE, not a directory: git cannot load hooks from it.
	f := filepath.Join(repo, "not-a-dir")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !brokenHooksPath(repo, f) {
		t.Fatal("a hooksPath pointing at a FILE cannot serve hooks; must be reported")
	}
}
