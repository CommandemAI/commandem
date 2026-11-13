package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func testedTreeScript(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "tested-tree.sh"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// tt runs tested-tree.sh in dir and returns (stdout+stderr, exit code).
func tt(t *testing.T, home, dir string, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{testedTreeScript(t)}, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}, env...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run: %v", err)
	}
	return string(out), code
}

// Recorded tree skips; a one-byte change does not; any doubt (dirty tree,
// different toolchain, forced run, missing record, another suite) runs.
func TestTestedTreeSkipsOnlyTheExactRecordedCleanTree(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "treeproj", "")
	tc := []string{"COMMANDEM_TESTED_TREE_TOOLCHAIN=go-test-toolchain-1"}

	if out, code := tt(t, home, work, tc, "check", "go"); code == 0 {
		t.Fatalf("no record yet but check said skip: %s", out)
	}
	if out, code := tt(t, home, work, tc, "record", "go"); code != 0 {
		t.Fatalf("record on a clean tree failed (%d): %s", code, out)
	}

	out, code := tt(t, home, work, tc, "check", "go")
	if code != 0 || !strings.Contains(out, "recorded pass") {
		t.Fatalf("recorded clean tree must skip and say why (code %d): %s", code, out)
	}

	// Different suite name: no record.
	if _, code := tt(t, home, work, tc, "check", "swift-full"); code == 0 {
		t.Fatal("a go pass must not satisfy the swift-full suite")
	}
	// Forced run.
	if _, code := tt(t, home, work, append([]string{"COMMANDEM_FORCE_TESTS=1"}, tc...), "check", "go"); code == 0 {
		t.Fatal("COMMANDEM_FORCE_TESTS=1 must force the run")
	}
	// Different toolchain.
	if _, code := tt(t, home, work, []string{"COMMANDEM_TESTED_TREE_TOOLCHAIN=go-test-toolchain-2"}, "check", "go"); code == 0 {
		t.Fatal("a different toolchain must not reuse the record")
	}
	// Dirty working tree (tracked edit, then untracked file).
	writeF(t, filepath.Join(work, "main.go"), "package main\nfunc main() {}\n// x\n")
	if out, code := tt(t, home, work, tc, "check", "go"); code == 0 {
		t.Fatalf("a dirty tree must run the tests: %s", out)
	}
	if out, code := tt(t, home, work, tc, "record", "go"); code == 0 {
		t.Fatalf("recording must refuse a dirty tree: %s", out)
	}
	mustHookGit(t, home, work, "checkout", "--", "main.go")
	writeF(t, filepath.Join(work, "new_test.go"), "package main\n")
	if _, code := tt(t, home, work, tc, "check", "go"); code == 0 {
		t.Fatal("an untracked file must count as dirty")
	}
	if err := os.Remove(filepath.Join(work, "new_test.go")); err != nil {
		t.Fatal(err)
	}
	if _, code := tt(t, home, work, tc, "check", "go"); code != 0 {
		t.Fatal("clean again: the record must apply again")
	}

	// A ONE-BYTE change, committed, is a different tree: no skip.
	commitFile(t, home, work, "main.go", "package main\nfunc main() {}\n//\n", "chore: one byte")
	if out, code := tt(t, home, work, tc, "check", "go"); code == 0 {
		t.Fatalf("a changed tree reused an old record: %s", out)
	}
}

// pre-push must skip ONLY go-test-all, only for a recorded clean tree, and
// must record a pass after the tests really ran.
func TestPrePushSkipsGoTestsForRecordedTreeAndRecordsAfterARun(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "skipproj", "")

	// The hook finds the helper in the pushing worktree's scripts/git-hooks.
	hooks := filepath.Join(work, "scripts", "git-hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(testedTreeScript(t))
	if err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(hooks, "tested-tree.sh"), string(src))
	writeF(t, filepath.Join(work, ".pre-commit-config.yaml"),
		"repos:\n  - repo: local\n    hooks:\n      - id: go-test-all\n        name: go test\n        entry: true\n        language: system\n        stages: [pre-push]\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: hooks")

	// A fake pre-commit that records the SKIP it was given.
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	seen := filepath.Join(home, "skip-seen")
	writeF(t, filepath.Join(bin, "pre-commit"), "#!/bin/sh\necho \"SKIP=${SKIP:-}\" >> "+seen+"\nexit 0\n")
	if err := os.Chmod(filepath.Join(bin, "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-1"}
	lastSkip := func() string {
		raw, _ := os.ReadFile(seen)
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		return lines[len(lines)-1]
	}

	// First push: no record, so the tests run (no SKIP) and a pass is recorded.
	if out, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("push refused (%d)\n%s\n%s", code, out, errb)
	}
	if got := lastSkip(); got != "SKIP=" {
		t.Fatalf("first push must run go-test-all, saw %q", got)
	}

	// Second push of the same tree (a new branch name): skipped, and said why.
	_, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main:refs/heads/again")
	if code != 0 {
		t.Fatalf("second push refused (%d): %s", code, errb)
	}
	if got := lastSkip(); got != "SKIP=go-test-all" {
		t.Fatalf("recorded tree must skip go-test-all, saw %q", got)
	}
	if !strings.Contains(errb, "skipping go test") {
		t.Fatalf("the skip must be announced on stderr: %s", errb)
	}

	// One-byte change: runs again.
	commitFile(t, home, work, "main.go", "package main\nfunc main() {}\n//\n", "chore: one byte")
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("push refused (%d): %s", code, errb)
	}
	if got := lastSkip(); got != "SKIP=" {
		t.Fatalf("a changed tree must run go-test-all, saw %q", got)
	}

	// Forced run on a recorded tree.
	if _, errb, code := hookGit(t, home, work, append([]string{"COMMANDEM_FORCE_TESTS=1"}, env...), "push", "-q", "origin", "main:refs/heads/forced"); code != 0 {
		t.Fatalf("forced push refused (%d): %s", code, errb)
	}
	if got := lastSkip(); got != "SKIP=" {
		t.Fatalf("COMMANDEM_FORCE_TESTS=1 must run go-test-all, saw %q", got)
	}
}
