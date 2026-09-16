package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// TestIsGitRepoLocalSearch covers both git layouts: .git directory
// AND .git file (used by worktrees + the commandem iCloud-hygiene
// pattern). Anything else (regular file, missing) reports false so
// the search verb skips it cleanly.
func TestIsGitRepoLocalSearch(t *testing.T) {
	// Empty input.
	if isGitRepo("") {
		t.Error("empty path should not be a git repo")
	}
	// Real .git dir.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isGitRepo(dir) {
		t.Errorf(".git directory should be detected")
	}
	// .git file (worktree / gitdir pointer).
	dir2 := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(dir2, ".git"), []byte("gitdir: /tmp/x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isGitRepo(dir2) {
		t.Errorf(".git pointer file should be detected")
	}
	// No .git at all.
	dir3 := t.TempDir()
	if isGitRepo(dir3) {
		t.Errorf("empty dir should not be a git repo")
	}
}

func TestSearchReplaceRequiresPreviewAndRejectsStalePlan(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("old old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	if _, err := registry.Register(registry.ProjectConfig{Name: "repl", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}

	code, out := execVerb(t, "search", "--in", "repl", "--replace", "new", "--json", "old")
	if code != 0 {
		t.Fatalf("preview code=%d out=%q", code, out)
	}
	var preview searchReplaceResponse
	if err := json.Unmarshal([]byte(out), &preview); err != nil {
		t.Fatalf("decode preview: %v\n%s", err, out)
	}
	if preview.Files != 1 || preview.Replacements != 2 || preview.PlanHash == "" || preview.Applied {
		t.Fatalf("preview = %+v", preview)
	}
	if got, _ := os.ReadFile(path); string(got) != "old old\n" {
		t.Fatalf("preview wrote the file: %q", got)
	}

	code, out = execVerb(t, "search", "--in", "repl", "--replace", "new", "--apply", "--json", "old")
	if code != 2 || !strings.Contains(out, "requires --expect") {
		t.Fatalf("unreviewed apply code=%d out=%q", code, out)
	}
	code, out = execVerb(t, "search", "--in", "repl", "--replace", "new",
		"--apply", "--expect", preview.PlanHash, "--json", "old")
	if code != 0 {
		t.Fatalf("apply code=%d out=%q", code, out)
	}
	if got, _ := os.ReadFile(path); string(got) != "new new\n" {
		t.Fatalf("applied content = %q", got)
	}

	if err := os.WriteFile(path, []byte("old changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out = execVerb(t, "search", "--in", "repl", "--replace", "new",
		"--apply", "--expect", preview.PlanHash, "old")
	if code != 1 || !strings.Contains(out, "stale") {
		t.Fatalf("stale apply code=%d out=%q", code, out)
	}
}

// TestGitGrepReturnsParsedMatches exercises gitGrep end-to-end against
// a real temp git repo. Pins the path:line:text decoding contract:
// the SplitN(3) handling, the line-number parse, and the empty-output
// (zero matches, git grep exits 1) graceful path.
func TestGitGrepReturnsParsedMatches(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	// Bootstrap a tiny git repo with two tracked files.
	run := func(args ...string) {
		t.Helper()
		c := exec.Command(args[0], args[1:]...)
		c.Dir = dir
		if err := c.Run(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	run("git", "init", "-q")
	run("git", "config", "user.email", "t@example.com")
	run("git", "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"),
		[]byte("hello world\nsecond line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"),
		[]byte("nothing of interest\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("git", "add", "-A")
	run("git", "commit", "-q", "-m", "init")

	matches, trunc := gitGrep(context.Background(), dir, "hello", "", 0, false)
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d (%v)", len(matches), matches)
	}
	if matches[0].File != "a.txt" || matches[0].Line != 1 ||
		matches[0].Text != "hello world" {
		t.Errorf("match parse wrong: %+v", matches[0])
	}
	if trunc {
		t.Error("should not be truncated with maxPer=0")
	}

	// Zero matches: gitGrep returns empty, not error.
	empty, _ := gitGrep(context.Background(), dir, "xyzzy", "", 0, false)
	if len(empty) != 0 {
		t.Errorf("no-match query should yield empty, got %v", empty)
	}

	// Truncation: capped at 1.
	if err := os.WriteFile(filepath.Join(dir, "many.txt"),
		[]byte("foo\nfoo\nfoo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("git", "add", "-A")
	run("git", "commit", "-q", "-m", "more")
	limited, ltrunc := gitGrep(context.Background(), dir, "foo", "", 1, false)
	if len(limited) != 1 || !ltrunc {
		t.Errorf("max=1 should give 1 match + truncated; got %d, trunc=%v",
			len(limited), ltrunc)
	}
}
