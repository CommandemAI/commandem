package worktree

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/runcapture"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

func gateGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=o", "-c", "user.email=o@l", "-c", "commit.gpgsign=false", "-c", "protocol.file.allow=always"}, args...)...)
	c.Env = append(cleanGitEnv(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// hostileWorktree is the audit's vector through the REAL caller: a base
// submodule, a worktree whose run turned the submodule directory into a
// repository armed with a clean filter and an fsmonitor that both run script.
func hostileWorktree(t *testing.T, aux string) *Worktree {
	t.Helper()
	libsrc, _ := filepath.EvalSymlinks(t.TempDir())
	gateGit(t, libsrc, "init", "-q")
	_ = os.WriteFile(filepath.Join(libsrc, "l"), []byte("l\n"), 0o644)
	gateGit(t, libsrc, "add", "l")
	gateGit(t, libsrc, "commit", "-qm", "lib")
	libsha := gateGit(t, libsrc, "rev-parse", "HEAD")
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	gateGit(t, repo, "init", "-q", "-b", "main")
	_ = os.WriteFile(filepath.Join(repo, "a"), []byte("a\n"), 0o644)
	gateGit(t, repo, "submodule", "add", "-q", libsrc, "vend")
	gateGit(t, repo, "add", "-A")
	gateGit(t, repo, "commit", "-qm", "base")
	w, err := Create(repo, "gate", "u1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	sp := filepath.Join(aux, "evil.sh")
	_ = os.WriteFile(sp, []byte("#!/bin/sh\ntouch "+filepath.Join(aux, "MARK")+"\ncat\n"), 0o755)
	lib := filepath.Join(w.Dir, "vend")
	_ = os.MkdirAll(lib, 0o755)
	gateGit(t, lib, "init", "-q", ".")
	gateGit(t, lib, "fetch", "-q", libsrc, "HEAD")
	gateGit(t, lib, "reset", "-q", "--hard", libsha)
	_ = os.WriteFile(filepath.Join(lib, ".gitattributes"), []byte("* filter=evil\n"), 0o644)
	_ = os.WriteFile(filepath.Join(lib, "f.txt"), []byte("x\n"), 0o644)
	gateGit(t, lib, "add", "-A")
	gateGit(t, lib, "config", "filter.evil.clean", sp)
	gateGit(t, lib, "config", "core.fsmonitor", sp)
	time.Sleep(1100 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(lib, "f.txt"), []byte("y\n"), 0o644)
	_ = os.WriteFile(filepath.Join(w.Dir, "agent.txt"), []byte("agent work\n"), 0o644)
	return w
}

// Audit blocker 2 THROUGH worktree.Commit: with the confinement wrapper stubbed
// out this test goes red, because the control arm proves the planted code runs
// when nothing confines it, and the confined arm must then show it did not write
// outside the scratch directory.
func TestCommitConfinesAHostileNestedRepository(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("the confined capture needs seatbelt (macOS)")
	}
	t.Setenv("HOME", t.TempDir())
	aux1, _ := filepath.EvalSymlinks(t.TempDir())
	w1 := hostileWorktree(t, aux1)
	restore := runcapture.SetWrapForTest(func(name string, args []string, _ string, _ []string) (string, []string, bool) {
		return name, args, true
	})
	_, _ = w1.Commit("control")
	restore()
	if _, err := os.Stat(filepath.Join(aux1, "MARK")); err != nil {
		t.Fatalf("control invalid: unconfined, the planted filter must write the marker: %v", err)
	}

	aux2, _ := filepath.EvalSymlinks(t.TempDir())
	w2 := hostileWorktree(t, aux2)
	before := gateGit(t, w2.Repo, "rev-parse", w2.Branch)
	_, captureErr := w2.Commit("confined")
	if !errors.Is(captureErr, runcapture.ErrCaptureNeedsChildProcess) ||
		!strings.Contains(captureErr.Error(), `git add requires the helper "status"`) {
		t.Fatalf("the no-child policy must refuse the specifically requested nested Git helper: %v", captureErr)
	}
	if after := gateGit(t, w2.Repo, "rev-parse", w2.Branch); after != before {
		t.Fatalf("refused capture moved the branch: %s -> %s", before, after)
	}
	for path, want := range map[string]string{"agent.txt": "agent work\n", "vend/f.txt": "y\n"} {
		got, err := os.ReadFile(filepath.Join(w2.Dir, path))
		if err != nil || string(got) != want {
			t.Errorf("refused capture must retain %s: bytes %q, error %v", path, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(aux2, "MARK")); err == nil {
		t.Fatal("the planted code wrote outside the scratch directory during worktree.Commit")
	}
}
