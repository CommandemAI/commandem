//go:build darwin

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/stashguard"
)

// TestClaudeFloorWorkingPath: the basic working path inside the Claude chat
// floor, in the real lane layout (a worktree workbench on an agent/ branch).
// A scripted fake claude runs REAL tool commands through the real permission
// hook; each runs as a child of the sandboxed claude. The chat must be able
// to edit a file in the workspace, go build, go test, ps and git commit, must
// have the proxy set (network per mode), and an outside write must raise an
// ask card and still not land.
func TestClaudeFloorWorkingPath(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	e := newSecEnv(t)
	repo := filepath.Join(filepath.Dir(e.project), "repo")
	bench := filepath.Join(filepath.Dir(e.project), "bench")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"), "name = \"sec-proj\"\n")
	writeF(t, filepath.Join(repo, "go.mod"), "module floor\n\ngo 1.21\n")
	writeF(t, filepath.Join(repo, "add.go"), "package floor\n\nfunc Add(a, b int) int { return a - b }\n")
	writeF(t, filepath.Join(repo, "add_test.go"), "package floor\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")
	mustHookGit(t, e.home, repo, "init", "-q", "-b", "main")
	mustHookGit(t, e.home, repo, "config", "user.email", "fixture@example.invalid")
	mustHookGit(t, e.home, repo, "config", "user.name", "Fixture")
	mustHookGit(t, e.home, repo, "add", "-A")
	mustHookGit(t, e.home, repo, "commit", "-qm", "chore: fixture")
	mustHookGit(t, e.home, repo, "worktree", "add", "-qb", "agent/floor", bench)
	for _, dir := range []string{filepath.Join(e.home, "Library", "Caches", "go-build"), filepath.Join(e.home, "go", "pkg", "mod"),
		filepath.Join(e.support, "orchestration", "evidence")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The chat harness addresses the project as sec-proj: make the workbench
	// that project, the way a lane's chat runs in its own workbench.
	if _, stderr, code := e.run(nil, "remove", "sec-proj"); code != 0 {
		t.Fatalf("remove primary: %s", stderr)
	}
	if _, stderr, code := e.run(nil, "add", bench); code != 0 {
		t.Fatalf("add bench: %s", stderr)
	}
	// The fake's pid ledger lives outside the writable roots, which is the
	// floor working; the ledger is optional for the fake.
	kept := e.env[:0:0]
	for _, kv := range e.env {
		if !strings.HasPrefix(kv, "FAKE_PIDS=") && !strings.HasPrefix(kv, "FAKE_LOG=") {
			kept = append(kept, kv)
		}
	}
	// The fake's log must be inside the workspace to be writable.
	e.log = filepath.Join(bench, "fake.log")
	e.pids = filepath.Join(bench, "fake.pids")
	e.env = append(kept, "FAKE_LOG="+e.log, "FAKE_PIDS="+e.pids, "GOCACHE="+filepath.Join(e.home, "Library", "Caches", "go-build"),
		"GOMODCACHE="+filepath.Join(e.home, "go", "pkg", "mod"), "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local",
		// The chat's own go test goes through the build shim, which refuses
		// unslotted heavy work above the load limit. This test checks the floor,
		// not the machine's load, so mark the command as slot-held.
		stashguard.BuildSlotHeldEnv+"=1")
	e.project = bench
	outside := filepath.Join(e.home, "outside-write")
	e.writePolicy("ask = [\"touch\"]\n")
	e.writeScript(
		step{Op: "bash", Command: "printf 'package floor\\n\\nfunc Add(a, b int) int { return a + b }\\n' > add.go"},
		step{Op: "bash", Command: "go build ./... > build.out 2>&1; echo $? > build.rc"},
		step{Op: "bash", Command: "go test ./... > test.out 2>&1; echo $? > test.rc"},
		// /bin/ps is setuid root, and macOS refuses to exec a setuid binary under
		// any sandbox-exec profile, even (allow default) (verified by hand: exit
		// 71). That is a platform limit, not the floor; pgrep lists processes.
		step{Op: "bash", Command: "pgrep -x sh > ps.out 2>&1; echo $? > ps.rc"},
		step{Op: "bash", Command: "if [ -n \"$HTTPS_PROXY\" ]; then echo proxy > net.out; else echo none > net.out; fi"},
		step{Op: "bash", Command: "git add add.go && git commit -qm 'fix: add' > commit.out 2>&1; echo $? > commit.rc"},
		step{Op: "bash", Command: "touch '" + outside + "'"},
	)
	r := e.claudeStd("allow", 0)
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(bench, name))
		return strings.TrimSpace(string(b))
	}
	fail := func() {
		if t.Failed() {
			for _, name := range []string{"build.out", "test.out", "commit.out", "net.out", "ps.out"} {
				t.Logf("%s: %s", name, read(name))
			}
			t.Logf("stderr: %s", r.stderr)
			for _, l := range e.fakeLog() {
				if l["kind"] != "argv" {
					t.Logf("fake: %v", l)
				}
			}
		}
	}
	defer fail()
	for _, check := range []struct{ file, want string }{{"build.rc", "0"}, {"test.rc", "0"}, {"ps.rc", "0"}, {"commit.rc", "0"}, {"net.out", "proxy"}} {
		if got := read(check.file); got != check.want {
			t.Errorf("%s = %q, want %q", check.file, got, check.want)
		}
	}
	if b, err := exec.Command("git", "-C", bench, "log", "--format=%s", "-1").Output(); err != nil || strings.TrimSpace(string(b)) != "fix: add" {
		t.Errorf("the chat's commit is not on the agent branch: %q %v", b, err)
	}
	if _, err := os.Stat(outside); err == nil {
		t.Errorf("an outside write landed even though the floor confines writes")
	}
	asked := false
	for _, ev := range r.events {
		if ev["event"] == "confirm" && strings.Contains(strings.ToLower(toJSON(ev)), "outside-write") {
			asked = true
		}
	}
	if !asked {
		t.Errorf("no ask card was raised for the outside write; events=%v", r.events)
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
