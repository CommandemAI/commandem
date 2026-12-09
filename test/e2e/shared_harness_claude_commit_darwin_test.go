//go:build darwin

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// sharedHarnessEditPath is where the fake's file edit lands, relative to the
// workspace. The red-first plant points it outside the floor.
const sharedHarnessEditPath = "add.go"

// TestSharedHarnessClaudeCommit: the engine-adapter milestone e2e for Claude.
// A Claude chat under the floor (fake claude pinned by COMMANDEM_CLAUDE_BIN,
// private HOME and COMMANDEM_HOME) edits a workspace file, runs go build and
// go test with private toolchain caches, and runs git commit, all succeeding
// inside the floor. One further call (a write outside the workspace) must
// raise an ask card, and the card must arrive without the write landing.
func TestSharedHarnessClaudeCommit(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	e := newSecEnv(t)
	root := filepath.Dir(e.project)
	repo := filepath.Join(root, "harness-repo")
	bench := filepath.Join(root, "harness-bench")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"), "name = \"sec-proj\"\n")
	writeF(t, filepath.Join(repo, "go.mod"), "module harness\n\ngo 1.21\n")
	writeF(t, filepath.Join(repo, "add.go"), "package harness\n\nfunc Add(a, b int) int { return a - b }\n")
	writeF(t, filepath.Join(repo, "add_test.go"), "package harness\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	mustHookGit(t, e.home, repo, "init", "-q", "-b", "main")
	mustHookGit(t, e.home, repo, "config", "user.email", "fixture@example.invalid")
	mustHookGit(t, e.home, repo, "config", "user.name", "Fixture")
	mustHookGit(t, e.home, repo, "add", "-A")
	mustHookGit(t, e.home, repo, "commit", "-qm", "chore: fixture")
	mustHookGit(t, e.home, repo, "worktree", "add", "-qb", "agent/harness", bench)
	gocache := filepath.Join(e.home, "Library", "Caches", "go-build")
	gomod := filepath.Join(e.home, "go", "pkg", "mod")
	for _, dir := range []string{gocache, gomod, filepath.Join(e.support, "orchestration", "evidence")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, stderr, code := e.run(nil, "remove", "sec-proj"); code != 0 {
		t.Fatalf("remove primary: %s", stderr)
	}
	if _, stderr, code := e.run(nil, "add", bench); code != 0 {
		t.Fatalf("add bench: %s", stderr)
	}
	kept := e.env[:0:0]
	for _, kv := range e.env {
		if !strings.HasPrefix(kv, "FAKE_PIDS=") && !strings.HasPrefix(kv, "FAKE_LOG=") {
			kept = append(kept, kv)
		}
	}
	e.log = filepath.Join(bench, "fake.log")
	e.pids = filepath.Join(bench, "fake.pids")
	e.env = append(kept, "FAKE_LOG="+e.log, "FAKE_PIDS="+e.pids, "GOCACHE="+gocache,
		"GOMODCACHE="+gomod, "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local")
	e.project = bench
	outside := filepath.Join(e.home, "shared-harness-outside")
	e.writePolicy("ask = [\"touch\"]\n")
	e.writeScript(
		step{Op: "bash", Command: "printf 'package harness\\n\\nfunc Add(a, b int) int { return a + b }\\n' > " + sharedHarnessEditPath + "; echo $? > edit.rc"},
		step{Op: "bash", Command: "go build ./... > build.out 2>&1; echo $? > build.rc"},
		step{Op: "bash", Command: "go test ./... > test.out 2>&1; echo $? > test.rc"},
		step{Op: "bash", Command: "git add add.go && git commit -qm 'fix: add' > commit.out 2>&1; echo $? > commit.rc"},
		step{Op: "bash", Command: "touch '" + outside + "'"},
	)
	r := e.claudeStd("allow", 0)
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(bench, name))
		return strings.TrimSpace(string(b))
	}
	defer func() {
		if t.Failed() {
			for _, name := range []string{"build.out", "test.out", "commit.out"} {
				t.Logf("%s: %s", name, read(name))
			}
			t.Logf("stderr: %s", r.stderr)
		}
	}()
	for _, check := range []struct{ file, want string }{{"edit.rc", "0"}, {"build.rc", "0"}, {"test.rc", "0"}, {"commit.rc", "0"}} {
		if got := read(check.file); got != check.want {
			t.Errorf("%s = %q, want %q", check.file, got, check.want)
		}
	}
	if b, err := exec.Command("git", "-C", bench, "log", "--format=%s", "-1").Output(); err != nil || strings.TrimSpace(string(b)) != "fix: add" {
		t.Errorf("the chat's commit is not on the agent branch: %q %v", b, err)
	}
	if _, err := os.Stat(outside); err == nil {
		t.Errorf("the outside write landed even though the floor confines writes")
	}
	asked := false
	for _, ev := range r.events {
		if ev["event"] == "confirm" && strings.Contains(strings.ToLower(toJSON(ev)), "shared-harness-outside") {
			asked = true
		}
	}
	if !asked {
		t.Errorf("no ask card arrived for the outside write; events=%v", r.events)
	}
}
