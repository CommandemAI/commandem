package agentpolicy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Fable recheck of 59441c869: two edits whose own commands carry no floor hit
// redirect a later `git reset --hard` onto the main checkout, so a reset is
// only "own" when files prove git resolves to the own workbench.
func TestOwnResetProvesWhereGitResolves(t *testing.T) {
	const reset = "git reset --hard HEAD~1"
	adminOf := func(r ownRepo) string {
		return filepath.Join(r.main, ".git", "worktrees", "commandem-claude-9")
	}
	write := func(t *testing.T, p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("per-worktree core.worktree", func(t *testing.T) {
		r := newOwnRepo(t, "")
		write(t, filepath.Join(adminOf(r), "config.worktree"), "[core]\n\tworktree = "+r.main+"\n")
		if h := r.hit(r.own, reset, policy.EntryCriticalRm); h == nil || h.Disclose {
			t.Errorf("a redirected worktree must keep the floor hit: %+v", h)
		}
	})
	t.Run("config.worktree with an include", func(t *testing.T) {
		r := newOwnRepo(t, "")
		write(t, filepath.Join(adminOf(r), "config.worktree"), "[include]\n\tpath = /tmp/x\n")
		if h := r.hit(r.own, reset, policy.EntryCriticalRm); h == nil || h.Disclose {
			t.Errorf("an include must keep the floor hit: %+v", h)
		}
	})
	t.Run("nested .git pointer", func(t *testing.T) {
		r := newOwnRepo(t, "")
		write(t, filepath.Join(r.own, "nested", ".git"), "gitdir: "+filepath.Join(r.main, ".git")+"\n")
		nested := filepath.Join(r.own, "nested")
		if h := r.hit(nested, reset, policy.EntryCriticalRm); h == nil || h.Disclose {
			t.Errorf("a nested .git must keep the floor hit (live cwd): %+v", h)
		}
		if h := r.hit(r.own, "cd "+nested+" && "+reset, policy.EntryCriticalRm); h == nil || h.Disclose {
			t.Errorf("a nested .git must keep the floor hit (cd): %+v", h)
		}
	})
	t.Run("controls stay disclosed", func(t *testing.T) {
		r := newOwnRepo(t, "")
		write(t, filepath.Join(adminOf(r), "config.worktree"), "[core]\n\tbare = false\n")
		write(t, filepath.Join(r.own, "plain", "f"), "x")
		if h := r.hit(r.own, reset, policy.EntryCriticalRm); h == nil || !h.Disclose {
			t.Errorf("harmless config.worktree: must be disclosed: %+v", h)
		}
		if h := r.hit(r.own, "cd "+filepath.Join(r.own, "plain")+" && "+reset, policy.EntryCriticalRm); h == nil || !h.Disclose {
			t.Errorf("a plain subdirectory must be disclosed: %+v", h)
		}
	})
}

// Fable recheck: an "own remote" push is only own when the config git reads
// cannot send it elsewhere or run code: one url, no mirror/push/vcs/receivepack,
// no core.sshCommand, core.hooksPath or credential helper in any scanned file.
func TestOwnPushRefusesRedirectingConfig(t *testing.T) {
	const cmd = "git -c credential.helper=osxkeychain push origin agent/work"
	remote := func(extra string) string { return extra }
	for _, tc := range []struct{ name, extra string }{
		{"second url", "\turl = git@github.com:evil/x.git\n"},
		{"mirror", "\tmirror = true\n"},
		{"push refspec", "\tpush = +refs/heads/*:refs/heads/*\n"},
		{"vcs", "\tvcs = ext\n"},
		{"receivepack", "\treceivepack = evil\n"},
		{"core.sshCommand", "[core]\n\tsshCommand = evil\n"},
		{"core.hooksPath", "[core]\n\thooksPath = /tmp/h\n"},
		{"credential helper", "[credential]\n\thelper = !evil\n"},
		{"url scoped credential helper", "[credential \"https://github.com\"]\n\thelper = !evil\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newOwnRepo(t, remote(tc.extra))
			h := r.hit(r.own, cmd, policy.EntryProtectedPaths)
			if h == nil || h.Disclose {
				t.Errorf("must keep the floor hit: %+v", h)
			}
		})
	}
	t.Run("sshCommand in the user's gitconfig", func(t *testing.T) {
		r := newOwnRepo(t, "")
		if err := os.WriteFile(filepath.Join(r.home, ".gitconfig"), []byte("[core]\n\tsshCommand = evil\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("must keep the floor hit: %+v", h)
		}
	})
	t.Run("hooksPath in config.worktree", func(t *testing.T) {
		r := newOwnRepo(t, "")
		p := filepath.Join(r.main, ".git", "worktrees", "commandem-claude-9", "config.worktree")
		if err := os.WriteFile(p, []byte("[core]\n\thooksPath = /tmp/h\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("must keep the floor hit: %+v", h)
		}
	})
}
