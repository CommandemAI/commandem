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
