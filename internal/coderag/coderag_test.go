package coderag

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestSearchTermOverlapRanks builds a tiny git repo and confirms the
// term-overlap fallback (nil embed) ranks the topically-relevant file first.
func TestSearchTermOverlapRanks(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)

	write(t, dir, "lock.go", "package agents\n// Acquire serializes concurrent agent runs with a mutex lock\nfunc Acquire() {}\n")
	write(t, dir, "parser.go", "package parse\n// recursive descent parser building grammar tokens from source\nfunc Parse() {}\n")
	gitAdd(t, dir)

	results, st, err := Search(context.Background(), "proj", dir, "concurrent mutex lock for agent runs", 5, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Semantic {
		t.Error("nil embed must use the term-overlap fallback, not semantic")
	}
	if st.Files != 2 {
		t.Errorf("indexed %d files, want 2", st.Files)
	}
	if len(results) == 0 {
		t.Fatal("no results")
	}
	if results[0].File != "lock.go" {
		t.Errorf("top result = %s, want lock.go (the lock-relevant file)", results[0].File)
	}
}

func TestSearchSkipsNonGit(t *testing.T) {
	// A non-git dir: git ls-files errors -> Search surfaces it.
	if _, _, err := Search(context.Background(), "p", t.TempDir(), "anything", 5, nil, false); err == nil {
		t.Error("expected an error for a non-git directory")
	}
}

func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "t"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func gitAdd(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "add", "-A")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
}

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
