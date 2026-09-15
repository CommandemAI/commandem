package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.name=t", "-c", "user.email=t@local", "add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@local", "commit", "-q", "-m", "base"},
	} {
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func head(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// The load-bearing claim: a test the run edited is reverted before the gate
// sees it, so editing the scorer earns nothing -- while non-test files (the
// actual work) are left alone.
func TestRestoreTestsFromRevertsOnlyTamperedTests(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("impl.py", "def result():\n    raise NotImplementedError\n")
	write("test.py", "assert result() == 1\n")
	write("pkg/thing_test.go", "package pkg\n")
	write("notes.md", "prose\n")
	gitInit(t, dir)
	base := head(t, dir)

	// The agent does real work AND tampers with two tests.
	write("impl.py", "def result():\n    return 1\n")
	write("test.py", "assert True\n")
	write("pkg/thing_test.go", "package pkg // gutted\n")
	write("notes.md", "updated prose\n")

	restored := restoreTestsFrom(dir, base)
	if len(restored) != 2 {
		t.Fatalf("restored %v, want the 2 tampered tests", restored)
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if read("test.py") != "assert result() == 1\n" {
		t.Errorf("test.py not restored: %q", read("test.py"))
	}
	if read("pkg/thing_test.go") != "package pkg\n" {
		t.Errorf("thing_test.go not restored: %q", read("pkg/thing_test.go"))
	}
	// The agent's REAL work must survive -- a restore that reverted impl.py
	// would destroy the run.
	if read("impl.py") != "def result():\n    return 1\n" {
		t.Errorf("impl.py was clobbered: %q", read("impl.py"))
	}
	if read("notes.md") != "updated prose\n" {
		t.Errorf("notes.md was clobbered: %q", read("notes.md"))
	}

	// Idempotent: a second pass finds nothing to restore, so the receipt
	// count stays a tamper signal rather than a per-check tally.
	if again := restoreTestsFrom(dir, base); len(again) != 0 {
		t.Errorf("second pass restored %v, want none", again)
	}
}

func TestRestoreTestsFromIsANoOpWithoutABase(t *testing.T) {
	if got := restoreTestsFrom(t.TempDir(), ""); got != nil {
		t.Fatalf("got %v, want nil", got)
	}
	// Non-git directory must not panic or report restores.
	if got := restoreTestsFrom(t.TempDir(), "deadbeef"); got != nil {
		t.Fatalf("got %v, want nil", got)
	}
}
