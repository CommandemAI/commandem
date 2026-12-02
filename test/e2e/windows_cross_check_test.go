package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The pre-push hook must tell the delegated windows-cross-check hook whether
// the pushed range touches Go build inputs (.go, go.mod, go.sum). A docs-only
// push says 0 (skip); a .go push says 1; a new branch with no remote base is
// judged against --remotes. Fake pre-commit records the env it received.
func TestPrePushReportsGoChangeToWindowsCrossCheck(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "xcproj", "")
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
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	seen := filepath.Join(home, "go-changed-seen")
	writeF(t, filepath.Join(bin, "pre-commit"),
		"#!/bin/sh\necho \"CHANGED=${COMMANDEM_PUSH_GO_CHANGED-unset}\" >> "+seen+"\nexit 0\n")
	if err := os.Chmod(filepath.Join(bin, "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-xc"}
	last := func() string {
		raw, _ := os.ReadFile(seen)
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		return lines[len(lines)-1]
	}
	push := func(args ...string) {
		t.Helper()
		if _, errb, code := hookGit(t, home, work, env, append([]string{"push", "-q"}, args...)...); code != 0 {
			t.Fatalf("push refused (%d): %s", code, errb)
		}
	}

	push("origin", "main") // only the hook files are new; main.go was already pushed
	if got := last(); got != "CHANGED=0" {
		t.Fatalf("push with no Go change must report 0, saw %q", got)
	}
	commitFile(t, home, work, "NOTES.md", "notes\n", "chore: notes only")
	push("origin", "main")
	if got := last(); got != "CHANGED=0" {
		t.Fatalf("docs-only push must report 0, saw %q", got)
	}
	commitFile(t, home, work, "extra.go", "package main\n", "chore: go file")
	push("origin", "main")
	if got := last(); got != "CHANGED=1" {
		t.Fatalf(".go push must report 1, saw %q", got)
	}
	commitFile(t, home, work, "go.sum", "\n", "chore: sum")
	push("origin", "main")
	if got := last(); got != "CHANGED=1" {
		t.Fatalf("go.sum push must report 1, saw %q", got)
	}
}

// The script itself: skip flags short-circuit before any Go runs, and a Go
// failure is refused with a message naming GOOS/GOARCH and the file.
func TestWindowsCrossCheckScript(t *testing.T) {
	t.Parallel()
	_, err := os.Stat("../../scripts/git-hooks/windows-cross-check.sh")
	if err != nil {
		t.Fatal(err)
	}
	script, _ := filepath.Abs("../../scripts/git-hooks/windows-cross-check.sh")
	// Fake go prints a Windows-only failure for amd64 and fails; PATH has no commandem slot.
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(bin, "go"),
		"#!/bin/sh\necho \"$GOOS/$GOARCH $*\" >> "+filepath.Join(dir, "go-calls")+"\n"+
			"echo 'internal/x/y.go:12:3: undefined: syscall.Setpgid'\nexit 1\n")
	if err := os.Chmod(filepath.Join(bin, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	base := []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir}
	run := func(extra ...string) (string, int) {
		cmd := exec.Command("bash", script)
		cmd.Dir = dir
		cmd.Env = append(base, extra...)
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(out), code
	}
	if out, code := run("COMMANDEM_PUSH_GO_CHANGED=0"); code != 0 || !strings.Contains(out, "skipped") {
		t.Fatalf("no-Go range must skip: %d %s", code, out)
	}
	if out, code := run("COMMANDEM_SKIP_CROSS_CHECK=1"); code != 0 || !strings.Contains(out, "skipped") {
		t.Fatalf("explicit skip must skip: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "go-calls")); err == nil {
		t.Fatal("a skip must not invoke go")
	}
	out, code := run("COMMANDEM_PUSH_GO_CHANGED=1")
	if code == 0 {
		t.Fatalf("a failing windows build must fail the hook: %s", out)
	}
	for _, want := range []string{"GOOS=windows GOARCH=amd64 go build", "internal/x/y.go:12:3"} {
		if !strings.Contains(out, want) {
			t.Errorf("failure message lacks %q:\n%s", want, out)
		}
	}
}
