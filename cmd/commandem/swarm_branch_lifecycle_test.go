package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/worktree"
)

// This is the REAL completion lifecycle, not an invented source-directory
// contract. Private fixture Git/hook settings are independent of owner state.
func TestSwarmBranchObservationCompletionLifecycle(t *testing.T) {
	for _, kind := range []string{"completed_removed", "remove_ignored_locked", "no_change_discarded", "commit_failure_retained"} {
		t.Run(kind, func(t *testing.T) {
			if kind == "commit_failure_retained" {
				skipUnlessDarwin(t, "seatbelt-confined capture (the validator refusal is raised by the confined capture)")
			}
			home := t.TempDir()
			t.Setenv("HOME", home)
			// Production retains two arms deliberately. Keep their temporary
			// checkouts inside this owned test root for teardown after assertions.
			ownedTemp := filepath.Join(home, "owned-worktrees")
			if err := os.Mkdir(ownedTemp, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMPDIR", ownedTemp)
			t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
			for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_EXEC_PATH", "GIT_TEMPLATE_DIR"} {
				t.Setenv(key, "")
			}
			repo := t.TempDir()
			git := func(dir string, args ...string) string {
				t.Helper()
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				c := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
				c.Env = append([]string{"PATH=/usr/bin:/bin", "HOME=" + home, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}, "GIT_TERMINAL_PROMPT=0")
				out, err := c.CombinedOutput()
				if err != nil {
					t.Fatalf("instrument_invalid: private git %s: %v (%s)", args[0], err, out)
				}
				return strings.TrimSuffix(string(out), "\n")
			}
			git(repo, "init", "-q", "-b", "main")
			git(repo, "config", "user.name", "Fixture")
			git(repo, "config", "user.email", "fixture@users.noreply.github.com")
			git(repo, "config", "commit.gpgsign", "false")
			git(repo, "config", "core.hooksPath", os.DevNull)
			if err := os.WriteFile(filepath.Join(repo, "base.txt"), []byte("base\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			git(repo, "add", "base.txt")
			git(repo, "commit", "-qm", "fixture base")
			w, err := worktree.Create(repo, "branch-observation", kind)
			if err != nil {
				t.Fatal("instrument_invalid: private worktree", err)
			}
			wantHead := git(w.Dir, "rev-parse", "HEAD")
			if kind != "no_change_discarded" {
				if err := os.WriteFile(filepath.Join(w.Dir, "payload.txt"), []byte("payload\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if kind != "commit_failure_retained" {
					git(w.Dir, "add", "payload.txt")
					git(w.Dir, "commit", "-qm", "fixture worker self-commit")
					wantHead = git(w.Dir, "rev-parse", "HEAD")
				}
			}
			marker := filepath.Join(home, "private-hook-ran")
			if kind == "commit_failure_retained" {
				// The capture runs with a gitdir Commandem authored, so the failure is
				// induced the way git-lfs reaches it: a capture the validator refuses. The hook stays installed to
				// prove it is NOT delivered.
				hooks := filepath.Join(home, "private-hooks")
				if err := os.Mkdir(hooks, 0o700); err != nil {
					t.Fatal(err)
				}
				body := "#!/bin/sh\nprintf rejected > '" + marker + "'\nexit 7\n"
				if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte(body), 0o700); err != nil {
					t.Fatal(err)
				}
				git(repo, "config", "core.hooksPath", hooks)
				// The confined capture has a minimal env (HOME is scratch), so a global
				// filter no longer reaches it; a changed .gitmodules is refused by the
				// tree validator, which fails the capture the same way.
				if err := os.WriteFile(filepath.Join(w.Dir, ".gitmodules"), []byte("[submodule \"x\"]\n\tpath = x\n\turl = https://example.invalid/x\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "remove_ignored_locked" {
				git(repo, "worktree", "lock", "--reason", "private lifecycle fixture", w.Dir)
			}
			check := "test -f payload.txt"
			branch, stat, note, grade, _ := commitWorktreeQuiet(w, &sync.Mutex{}, check)
			_, dirErr := os.Stat(w.Dir)
			switch kind {
			case "completed_removed":
				if branch != w.Branch || stat == "" || note != "" || grade != "pass" || !os.IsNotExist(dirErr) {
					t.Fatalf("completion did not retain only branch: branch=%q stat=%q note=%q grade=%q direrr=%v", branch, stat, note, grade, dirErr)
				}
				if git(repo, "rev-parse", "refs/heads/"+w.Branch) != wantHead {
					t.Fatal("completed branch object changed")
				}
			case "remove_ignored_locked":
				if branch != w.Branch || stat == "" || note != "" || grade != "pass" || dirErr != nil {
					t.Fatalf("ignored Remove result was not disclosed by fixture: %q %q %q %q %v", branch, stat, note, grade, dirErr)
				}
				if !strings.Contains(git(repo, "worktree", "list", "--porcelain"), "locked private lifecycle fixture") {
					t.Fatal("instrument_invalid: worktree lock missing")
				}
				git(repo, "worktree", "unlock", w.Dir)
			case "no_change_discarded":
				if branch != "" || stat != "" || note != "" || grade != "" || !os.IsNotExist(dirErr) {
					t.Fatal("no-change did not discard", branch, stat, note, grade, dirErr)
				}
				if got := git(repo, "branch", "--list", w.Branch); got != "" {
					t.Fatal("no-change branch retained", got)
				}
			case "commit_failure_retained":
				if branch != "" || stat != "" || grade != "" || !strings.Contains(note, "commit failed") || !strings.Contains(note, w.Dir) || dirErr != nil {
					t.Fatal("commit failure did not retain checkout", branch, stat, note, grade, dirErr)
				}
				if _, err := os.ReadFile(marker); err == nil {
					t.Fatal("repository hook ran during the capture commit")
				}
				if git(w.Dir, "rev-parse", "HEAD") != wantHead || !strings.Contains(git(w.Dir, "status", "--porcelain"), "payload.txt") {
					t.Fatal("failed commit lost private work")
				}
			}
		})
	}
}
