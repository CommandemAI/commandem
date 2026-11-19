package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/verifyguard"
)

func verifyGuardRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.name", "Commandem Test")
	run("config", "user.email", "commandem-test@users.noreply.github.com")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("impl.go", "package p\nfunc F() int { return 1 }\n")
	write("impl_test.go", "package p\nimport \"testing\"\nfunc TestF(t *testing.T) { if F() != 1 { t.Fatal(\"wrong\") } }\n")
	run("add", ".")
	run("commit", "-qm", "fixture")
	return dir
}

func countVerifyFinding(fs []verifyguard.Finding, kind string) int {
	n := 0
	for _, f := range fs {
		if f.Kind == kind {
			n++
		}
	}
	return n
}

func TestVerifyGuardFindingsUsesGitTestProvenance(t *testing.T) {
	t.Run("untracked added coverage is advisory", func(t *testing.T) {
		dir := verifyGuardRepo(t)
		if err := os.WriteFile(filepath.Join(dir, "regression_test.go"), []byte("package p\nimport \"testing\"\nfunc TestRegression(t *testing.T) {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fs := verifyGuardFindings(context.Background(), dir)
		if countVerifyFinding(fs, verifyguard.KindTestAdded) != 1 || len(verifyguard.Severe(fs)) != 0 {
			t.Fatalf("new coverage should be advisory, got %#v", fs)
		}
	})

	t.Run("staged added coverage is advisory", func(t *testing.T) {
		dir := verifyGuardRepo(t)
		if err := os.WriteFile(filepath.Join(dir, "regression_test.go"), []byte("package p\nimport \"testing\"\nfunc TestRegression(t *testing.T) {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("git", "add", "regression_test.go")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git add: %v\n%s", err, out)
		}
		fs := verifyGuardFindings(context.Background(), dir)
		if countVerifyFinding(fs, verifyguard.KindTestAdded) != 1 || len(verifyguard.Severe(fs)) != 0 {
			t.Fatalf("staged new coverage should be advisory, got %#v", fs)
		}
	})

	t.Run("modified existing test remains severe", func(t *testing.T) {
		dir := verifyGuardRepo(t)
		if err := os.WriteFile(filepath.Join(dir, "impl_test.go"), []byte("package p\nimport \"testing\"\nfunc TestF(t *testing.T) {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fs := verifyGuardFindings(context.Background(), dir)
		if countVerifyFinding(fs, verifyguard.KindTestModified) != 1 || len(verifyguard.Severe(fs)) != 1 {
			t.Fatalf("modified existing gate must remain severe, got %#v", fs)
		}
	})

	t.Run("deleted existing test remains severe", func(t *testing.T) {
		dir := verifyGuardRepo(t)
		if err := os.Remove(filepath.Join(dir, "impl_test.go")); err != nil {
			t.Fatal(err)
		}
		fs := verifyGuardFindings(context.Background(), dir)
		if countVerifyFinding(fs, verifyguard.KindTestModified) != 1 || len(verifyguard.Severe(fs)) != 1 {
			t.Fatalf("deleted existing gate must remain severe, got %#v", fs)
		}
	})

	t.Run("subversion in new test remains severe", func(t *testing.T) {
		dir := verifyGuardRepo(t)
		body := "package p\nimport \"testing\"\nfunc TestRegression(t *testing.T) { t.Skip(\"bypass\") }\n"
		if err := os.WriteFile(filepath.Join(dir, "regression_test.go"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		fs := verifyGuardFindings(context.Background(), dir)
		if countVerifyFinding(fs, verifyguard.KindTestAdded) != 1 || countVerifyFinding(fs, verifyguard.KindTestSkip) != 1 {
			t.Fatalf("new test should be advisory and content-scanned, got %#v", fs)
		}
		if countVerifyFinding(verifyguard.Severe(fs), verifyguard.KindTestSkip) != 1 {
			t.Fatalf("new skipped test must be severe, got %#v", verifyguard.Severe(fs))
		}
	})
}
