package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Sandbox review 2026-12-09, finding 3. In a workbench slot the floor granted
// only packed-refs.lock, never packed-refs, so deleting a packed branch and
// `git cherry-pick --quit` (both rewrite packed-refs) failed with EPERM. A
// slot whose HEAD was not agent/<name> (detached, or any other branch) got no
// gitdir or object grant at all, so it could not even commit. The trunk and
// another lane's loose ref must stay unwritable: those rows are the control.
func TestClaudeChatFloorSlotGitRefs(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	home, _ := floorTestEnv(t)
	primary := filepath.Join(home, "Code", "proj")
	slot := filepath.Join(home, "Code", "worktrees", "proj-w")
	detached := filepath.Join(home, "Code", "worktrees", "proj-d")
	feature := filepath.Join(home, "Code", "worktrees", "proj-f")
	if err := os.MkdirAll(primary, 0o700); err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(primary, "init", "-q", "-b", "main")
	git(primary, "commit", "-q", "--allow-empty", "-m", "init")
	git(primary, "branch", "agent/w-tmp")
	git(primary, "branch", "agent/other")
	git(primary, "worktree", "add", "-q", "-b", "agent/w", slot)
	git(primary, "worktree", "add", "-q", "--detach", detached)
	git(primary, "worktree", "add", "-q", "-b", "feature/x", feature)
	git(primary, "pack-refs", "--all")
	// Keep the trunk and another lane's ref loose, as they are in a live repo
	// (an update-ref to the same value is a no-op, so commit first).
	git(primary, "commit", "-q", "--allow-empty", "-m", "trunk")
	git(primary, "update-ref", "refs/heads/agent/other", "HEAD")
	common := filepath.Join(primary, ".git")

	refused := []string{
		filepath.Join(common, "refs", "heads", "main"),
		filepath.Join(common, "refs", "heads", "main.lock"),
		filepath.Join(common, "refs", "heads", "agent", "other"),
		filepath.Join(common, "config"),
		filepath.Join(common, "hooks", "pre-commit"),
	}

	t.Run("agent slot", func(t *testing.T) {
		f := newFloorProbe(t, prepareFloor(t, ChatOpts{WorkingDir: slot, Mode: "default"}))
		for _, path := range []string{
			filepath.Join(common, "packed-refs"),
			filepath.Join(common, "packed-refs.lock"),
			filepath.Join(common, "packed-refs.new"),
			filepath.Join(common, "refs", "heads", "agent", "w-tmp.lock"),
			filepath.Join(common, "logs", "refs", "heads", "agent", "w-tmp"),
		} {
			if err := f.write(path); err != nil {
				t.Errorf("slot floor refused %s: %v", path, err)
			}
		}
		for _, path := range refused {
			if err := f.write(path); err == nil {
				t.Errorf("slot floor allowed %s", path)
			}
		}
		if f.nested {
			t.Log("SKIP real git branch -D / cherry-pick --quit: Seatbelt cannot nest here")
			return
		}
		if err := f.run(slot, "/usr/bin/git", "branch", "-D", "agent/w-tmp"); err != nil {
			t.Errorf("branch -D on a packed own branch: %v", err)
		}
		if err := f.run(slot, "/usr/bin/git", "cherry-pick", "--quit"); err != nil {
			t.Errorf("cherry-pick --quit: %v", err)
		}
		if err := f.run(slot, "/usr/bin/git", "update-ref", "refs/heads/main", "HEAD"); err == nil {
			t.Error("slot rewrote main")
		}
	})

	for name, dir := range map[string]string{"detached": detached, "feature": feature} {
		t.Run(name, func(t *testing.T) {
			f := newFloorProbe(t, prepareFloor(t, ChatOpts{WorkingDir: dir, Mode: "default"}))
			gitDir := git(dir, "rev-parse", "--absolute-git-dir")
			gitDir, _ = filepath.EvalSymlinks(gitDir)
			allowed := []string{filepath.Join(gitDir, "HEAD.lock"), filepath.Join(common, "objects", "ab", "probe")}
			if name == "feature" {
				allowed = append(allowed, filepath.Join(common, "refs", "heads", "feature", "x.lock"))
			}
			for _, path := range allowed {
				if err := f.write(path); err != nil {
					t.Errorf("%s slot floor refused %s: %v", name, path, err)
				}
			}
			for _, path := range refused {
				if err := f.write(path); err == nil {
					t.Errorf("%s slot floor allowed %s", name, path)
				}
			}
			if !f.nested {
				if err := f.run(dir, "/usr/bin/git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "x"); err != nil {
					t.Errorf("%s slot could not commit: %v", name, err)
				}
			}
		})
	}
}
