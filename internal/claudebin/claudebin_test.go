package claudebin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// EnsurePATH must PREPEND the tool dirs and preserve the rest of the
// environment + the original PATH tail (so node/claude resolve under
// a minimal GUI PATH without clobbering a richer inherited one).
func TestEnsurePATH(t *testing.T) {
	got := EnsurePATH([]string{"FOO=bar", "PATH=/usr/bin:/bin"})
	var path, foo string
	for _, kv := range got {
		if strings.HasPrefix(kv, "PATH=") {
			path = strings.TrimPrefix(kv, "PATH=")
		}
		if kv == "FOO=bar" {
			foo = kv
		}
	}
	if foo == "" {
		t.Error("non-PATH env entries must be preserved")
	}
	if !strings.HasSuffix(path, ":/usr/bin:/bin") {
		t.Errorf("original PATH tail must be preserved, got %q", path)
	}
	if !strings.Contains(path, "/opt/homebrew/bin") {
		t.Errorf("tool dirs must be prepended, got %q", path)
	}
	// No PATH in env -> one is synthesized from the tool dirs.
	g2 := EnsurePATH([]string{"X=1"})
	hasPath := false
	for _, kv := range g2 {
		if strings.HasPrefix(kv, "PATH=") {
			hasPath = true
		}
	}
	if !hasPath {
		t.Error("EnsurePATH must add a PATH when none exists")
	}
}

func fakeExe(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// First existing candidate wins (precedence order is load-bearing:
// a current homebrew claude must beat a stale ~/.local one).
func TestPathPrefersFirstExisting(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a", "claude")
	b := filepath.Join(dir, "b", "claude")
	fakeExe(t, a)
	fakeExe(t, b)

	orig := candidates
	t.Cleanup(func() { candidates = orig })
	candidates = func() []string { return []string{a, b} }
	if got := Path(); got != a {
		t.Errorf("Path() = %q, want first candidate %q", got, a)
	}

	// Non-executable / missing entries are skipped to the next.
	missing := filepath.Join(dir, "nope", "claude")
	plain := filepath.Join(dir, "plain", "claude")
	if err := os.MkdirAll(filepath.Dir(plain), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil { // not +x
		t.Fatal(err)
	}
	candidates = func() []string { return []string{missing, plain, b} }
	if got := Path(); got != b {
		t.Errorf("Path() = %q, want %q (missing/non-exec skipped)", got, b)
	}
}

// No candidates -> fall back to $PATH; none anywhere -> "".
func TestPathFallbackAndEmpty(t *testing.T) {
	orig := candidates
	t.Cleanup(func() { candidates = orig })
	candidates = func() []string { return nil }

	t.Setenv("PATH", t.TempDir()) // empty dir on PATH
	if got := Path(); got != "" {
		t.Errorf("no candidates, empty PATH: Path() = %q, want \"\"", got)
	}

	pdir := t.TempDir()
	fakeExe(t, filepath.Join(pdir, "claude"))
	t.Setenv("PATH", pdir)
	if got := Path(); got != filepath.Join(pdir, "claude") {
		t.Errorf("Path() = %q, want the $PATH fallback %q", got, filepath.Join(pdir, "claude"))
	}
}

// COMMANDEM_CLAUDE_BIN pins an explicit binary ahead of the candidate search,
// and a stale (nonexistent) override falls through instead of hard-failing.
func TestPathEnvOverride(t *testing.T) {
	orig := candidates
	t.Cleanup(func() { candidates = orig })
	// A real candidate exists, so we can prove the override BEATS it.
	cand := t.TempDir()
	fakeExe(t, filepath.Join(cand, "claude"))
	candidates = func() []string { return []string{filepath.Join(cand, "claude")} }

	// An executable override wins over the candidate list.
	pinned := filepath.Join(t.TempDir(), "claude")
	fakeExe(t, pinned)
	t.Setenv("COMMANDEM_CLAUDE_BIN", pinned)
	if got := Path(); got != pinned {
		t.Errorf("with override set: Path() = %q, want the pinned %q", got, pinned)
	}

	// A set-but-nonexistent override falls through to the candidate.
	t.Setenv("COMMANDEM_CLAUDE_BIN", filepath.Join(t.TempDir(), "does-not-exist"))
	if got := Path(); got != filepath.Join(cand, "claude") {
		t.Errorf("stale override should fall through to the candidate; Path() = %q", got)
	}
}

// CleanEnv strips the nested-session markers (a false positive for a
// headless `claude -p`) and prepends the claude search dirs to PATH. It is
// the single definition four call sites used to hand-copy.
func TestCleanEnv(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_SSE_PORT", "8080")
	// Audit H2: a repo-pointing GIT_* in the parent would hijack the agent's
	// git ops (its `git commit` would target this repo, escaping the worktree).
	t.Setenv("GIT_DIR", "/some/other/.git")
	t.Setenv("GIT_INDEX_FILE", "/some/other/.git/index")
	t.Setenv("KEEP_ME", "yes")

	env := CleanEnv()
	for _, kv := range env {
		if strings.HasPrefix(kv, "CLAUDECODE=") || strings.HasPrefix(kv, "CLAUDE_CODE_SSE_PORT=") {
			t.Errorf("nested-session marker not stripped: %q", kv)
		}
		if strings.HasPrefix(kv, "GIT_DIR=") || strings.HasPrefix(kv, "GIT_INDEX_FILE=") ||
			strings.HasPrefix(kv, "GIT_WORK_TREE=") || strings.HasPrefix(kv, "GIT_COMMON_DIR=") {
			t.Errorf("repo-pointing GIT_* not stripped (escapes worktree isolation): %q", kv)
		}
	}
	var keptFound, pathFound bool
	for _, kv := range env {
		if kv == "KEEP_ME=yes" {
			keptFound = true
		}
		if strings.HasPrefix(kv, "PATH=") {
			pathFound = true
			for _, d := range PathDirs() {
				if !strings.Contains(kv, d) {
					t.Errorf("PATH missing claude dir %q: %q", d, kv)
				}
			}
		}
	}
	if !keptFound {
		t.Error("CleanEnv dropped an unrelated var (KEEP_ME)")
	}
	if !pathFound {
		t.Error("CleanEnv produced no PATH entry")
	}
}

func TestCleanEnvAtReplacesProfileWithoutMutatingParent(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "/inherited")
	env := CleanEnvAt("/isolated")
	if os.Getenv("CLAUDE_CONFIG_DIR") != "/inherited" {
		t.Fatal("parent environment mutated")
	}
	found := false
	for _, kv := range env {
		if kv == "CLAUDE_CONFIG_DIR=/inherited" {
			t.Fatal("inherited profile leaked")
		}
		if kv == "CLAUDE_CONFIG_DIR=/isolated" {
			found = true
		}
	}
	if !found {
		t.Fatal("isolated profile missing")
	}
}
