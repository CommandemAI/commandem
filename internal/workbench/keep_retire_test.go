package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestKeepWorkRetiresBaseBranchSoTakeCanRecreateTheSlot is rm --keep-work
// then take. A reused slot sits on a task branch and leaves agent/<slot>
// behind, so the next take fails with "a branch named agent/<slot> already
// exists". keep-work must rename that ref to keep/<slot>-branch-<timestamp>
// when it has commits trunk does not contain, and delete it only when those
// commits are already in trunk. The old commits stay reachable from keep/.
func TestKeepWorkRetiresBaseBranchSoTakeCanRecreateTheSlot(t *testing.T) {
	t.Run("unlanded base is renamed and take recreates the slot", func(t *testing.T) {
		repo, dir, baseCommit := slotWithLeftoverBase(t, true)
		st := taskState(t, dir)
		kept, err := KeepWork(repo, st, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := RemoveKeptWork(repo, st, kept); err != nil {
			t.Fatal(err)
		}
		if ancestor(repo, baseCommit, "refs/heads/"+kept.Branch) {
			t.Fatal("fixture: the task snapshot already contains the base commit, so it cannot prove the base ref was kept")
		}
		var problems []string
		if refExists(repo, "refs/heads/agent/codex-1") {
			problems = append(problems, "agent/codex-1 still exists before take")
		}
		refs := forEach(t, repo, "refs/heads/keep/codex-1-branch-*")
		switch len(refs) {
		case 0:
			problems = append(problems, "unlanded base commit is not reachable from keep/codex-1-branch-")
		case 1:
			if !strings.HasPrefix(refs[0], "refs/heads/keep/codex-1-branch-") {
				problems = append(problems, "renamed ref = "+refs[0])
			}
			if !ancestor(repo, baseCommit, refs[0]) {
				problems = append(problems, "keep ref "+refs[0]+" does not contain "+baseCommit)
			} else if got := run(t, repo, "show", refs[0]+":base-only.txt"); got != "unlanded" {
				problems = append(problems, "kept base-only.txt = "+got)
			}
		default:
			problems = append(problems, "expected one keep/codex-1-branch- ref, got "+strings.Join(refs, " "))
		}
		again := filepath.Join(filepath.Dir(repo), "slot-again")
		if err := Create(repo, again, BranchFor("codex-1")); err != nil {
			problems = append(problems, "take recreating agent/codex-1: "+err.Error())
		}
		if len(problems) > 0 {
			t.Fatalf("rm --keep-work then take:\n%s", strings.Join(problems, "\n"))
		}
	})

	t.Run("merged base is deleted and take recreates the slot", func(t *testing.T) {
		repo, dir, _ := slotWithLeftoverBase(t, false)
		st := taskState(t, dir)
		kept, err := KeepWork(repo, st, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := RemoveKeptWork(repo, st, kept); err != nil {
			t.Fatal(err)
		}
		if refs := forEach(t, repo, "refs/heads/keep/codex-1-branch-*"); len(refs) != 0 {
			t.Fatalf("fully merged base was renamed: %v", refs)
		}
		if refExists(repo, "refs/heads/agent/codex-1") {
			t.Fatal("fully merged agent/codex-1 was kept")
		}
		again := filepath.Join(filepath.Dir(repo), "slot-again")
		if err := Create(repo, again, BranchFor("codex-1")); err != nil {
			t.Fatalf("take recreating agent/codex-1: %v", err)
		}
	})

	t.Run("checked out base is removed with its snapshot", func(t *testing.T) {
		repo := newRepo(t)
		dir := filepath.Join(filepath.Dir(repo), "slot")
		if err := Create(repo, dir, BranchFor("codex-1")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "base-only.txt"), []byte("unlanded\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run(t, dir, "add", "base-only.txt")
		run(t, dir, "commit", "-q", "-m", "unlanded on the slot branch")
		baseCommit := run(t, dir, "rev-parse", "HEAD")
		st, err := Observe(dir, BranchFor("codex-1"), "main")
		if err != nil {
			t.Fatal(err)
		}
		st.Agent = "codex-1"
		kept, err := KeepWork(repo, st, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := RemoveKeptWork(repo, st, kept); err != nil {
			t.Fatal(err)
		}
		if !ancestor(repo, baseCommit, "refs/heads/"+kept.Branch) {
			t.Fatal("snapshot lost the checked-out branch commit")
		}
		if refs := forEach(t, repo, "refs/heads/keep/codex-1-branch-*"); len(refs) != 0 {
			t.Fatalf("checked-out base was renamed as well as snapshotted: %v", refs)
		}
		if refExists(repo, "refs/heads/agent/codex-1") {
			t.Fatal("checked-out agent/codex-1 remains after keep-work")
		}
		again := filepath.Join(filepath.Dir(repo), "slot-again")
		if err := Create(repo, again, BranchFor("codex-1")); err != nil {
			t.Fatalf("take recreating agent/codex-1: %v", err)
		}
	})
}

// slotWithLeftoverBase creates agent/codex-1, optionally commits a file the
// task branch does not contain, then moves the worktree onto
// agent/codex-1-task. The pool ref stays behind.
func slotWithLeftoverBase(t *testing.T, unlanded bool) (repo, dir, baseCommit string) {
	t.Helper()
	repo = newRepo(t)
	dir = filepath.Join(filepath.Dir(repo), "slot")
	if err := Create(repo, dir, BranchFor("codex-1")); err != nil {
		t.Fatal(err)
	}
	if unlanded {
		if err := os.WriteFile(filepath.Join(dir, "base-only.txt"), []byte("unlanded\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run(t, dir, "add", "base-only.txt")
		run(t, dir, "commit", "-q", "-m", "unlanded base")
	}
	baseCommit = run(t, repo, "rev-parse", "refs/heads/agent/codex-1")
	run(t, dir, "switch", "-q", "-c", "agent/codex-1-task", "main")
	if err := os.WriteFile(filepath.Join(dir, "task.txt"), []byte("task\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", "task.txt")
	run(t, dir, "commit", "-q", "-m", "task work")
	return repo, dir, baseCommit
}

func taskState(t *testing.T, dir string) State {
	t.Helper()
	st, err := Observe(dir, "agent/codex-1-task", "main")
	if err != nil {
		t.Fatal(err)
	}
	st.Agent = "codex-1"
	if st.Ahead == 0 {
		t.Fatal("fixture: task branch must be ahead so keep-work saves it")
	}
	return st
}

func forEach(t *testing.T, repo, prefix string) []string {
	t.Helper()
	cmd := exec.Command("git", "-C", repo, "for-each-ref", "--format=%(refname)", prefix)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func ancestor(repo, commit, ref string) bool {
	cmd := exec.Command("git", "-C", repo, "merge-base", "--is-ancestor", commit, ref)
	return cmd.Run() == nil
}

func refExists(repo, ref string) bool {
	cmd := exec.Command("git", "-C", repo, "show-ref", "--verify", "--quiet", ref)
	return cmd.Run() == nil
}
