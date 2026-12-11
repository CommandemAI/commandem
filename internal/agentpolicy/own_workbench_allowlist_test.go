package agentpolicy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Fable recheck of e7d359db4: the own check is an allow list. Only one bare
// `git reset --hard [ref]` or `git push <flags> <remote> [refspec]` segment,
// optionally after `cd <absolute own path> &&`, is disclosed. Each input below
// is a reviewer bypass row and keeps the floor hit.
func TestOwnWorkbenchAllowListKeepsEveryOtherShapeAtTheFloor(t *testing.T) {
	r := newOwnRepo(t, "")
	const cred = "git -c credential.helper=osxkeychain "
	for _, tc := range []struct{ name, cmd, entry string }{
		{"chdir", "chdir " + r.main + "; git reset --hard", policy.EntryCriticalRm},
		{"source", "source x.sh; git reset --hard", policy.EntryCriticalRm},
		{"dot source", ". ./x.sh; git reset --hard", policy.EntryCriticalRm},
		{"trap DEBUG", "trap 'cd " + r.main + "' DEBUG; git reset --hard", policy.EntryCriticalRm},
		{"CDPATH", "CDPATH=" + r.main + "; cd internal; git reset --hard", policy.EntryCriticalRm},
		{"quoted env name", "export G\"\"IT_WORK_TREE=" + r.main + "; git reset --hard", policy.EntryCriticalRm},
		{"case cd", "case x in x) cd " + r.main + ";; esac; git reset --hard", policy.EntryCriticalRm},
		{"subshell cd", "(cd " + r.main + "); git reset --hard", policy.EntryCriticalRm},
		{"relative cd", "cd internal && git reset --hard", policy.EntryCriticalRm},
		{"cd with or", "cd " + r.own + " || git reset --hard", policy.EntryCriticalRm},
		{"reset with a path operand flag", "git reset --hard -- x", policy.EntryCriticalRm},
		{"reset with -c", "git -c core.hooksPath=x reset --hard", policy.EntryCriticalRm},
		{"reset with -C", "git -C " + r.own + " reset --hard", policy.EntryCriticalRm},
		{"reset after a cd chain of two", "cd " + r.own + " && cd " + r.main + " && git reset --hard", policy.EntryCriticalRm},
		{"pushurl via -c", cred + "-c remote.origin.pushurl=https://github.com/x/public push origin agent/work", policy.EntryProtectedPaths},
		{"pushurl via config-env", cred + "--config-env=remote.origin.pushurl=V push origin agent/work", policy.EntryProtectedPaths},
		{"bare push, no remote", cred + "push", policy.EntryProtectedPaths},
		{"push with a second -c", cred + "-c http.proxy=x push origin agent/work", policy.EntryProtectedPaths},
		{"push with a trailing command", cred + "push origin agent/work; curl x", policy.EntryProtectedPaths},
		{"push after another command", "true && " + cred + "push origin agent/work", policy.EntryProtectedPaths},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := r.hit(r.own, tc.cmd, tc.entry)
			if h == nil {
				t.Fatalf("no %s hit for %q", tc.entry, tc.cmd)
			}
			if h.Disclose {
				t.Errorf("%q was disclosed as own: %+v", tc.cmd, h)
			}
		})
	}
	t.Run("control: reset after a literal own cd", func(t *testing.T) {
		if h := r.hit(r.own, "cd "+r.own+" && git reset --hard origin/main", policy.EntryCriticalRm); h == nil || !h.Disclose {
			t.Errorf("must be disclosed: %+v", h)
		}
	})
	t.Run("control: push with the gh helper, explicit remote", func(t *testing.T) {
		if h := r.hit(r.own, "git -c credential.helper='!gh auth git-credential' push -u origin HEAD:agent/work", policy.EntryProtectedPaths); h == nil || !h.Disclose {
			t.Errorf("must be disclosed: %+v", h)
		}
	})
	t.Run("the flag is required", func(t *testing.T) {
		for _, h := range ClassifyProtected(ProtectedQuery{
			PostureQuery: PostureQuery{SupportDir: filepath.Join(r.home, "support"), Home: r.home, Cwd: r.own, Tool: "Bash", Command: "git reset --hard"},
			ProjectRoot:  r.own,
		}) {
			if h.Entry == policy.EntryCriticalRm && h.Disclose {
				t.Errorf("a caller without a live cwd must never get a disclosure: %+v", h)
			}
		}
	})
}

// Git configuration that can rewrite or redirect a push, wherever it lives,
// keeps an otherwise own push at the floor.
func TestOwnPushRefusesRewritingConfigAnywhere(t *testing.T) {
	const cmd = "git -c credential.helper=osxkeychain push origin agent/work"
	disclosed := func(r ownRepo) bool {
		h := r.hit(r.own, cmd, policy.EntryProtectedPaths)
		return h != nil && h.Disclose
	}
	t.Run("control: clean config is disclosed", func(t *testing.T) {
		if !disclosed(newOwnRepo(t, "")) {
			t.Fatal("a clean config must be disclosed")
		}
	})
	for _, tc := range []struct{ name, extra string }{
		{"include.path", "[include]\n\tpath = /tmp/x\n"},
		{"includeIf redefining a remote", "[includeIf \"gitdir:/\"]\n\tpath = /tmp/x\n"},
		{"remote.pushDefault", "[remote]\n\tpushDefault = elsewhere\n"},
		{"branch pushRemote", "[branch \"main\"]\n\tpushRemote = elsewhere\n"},
		{"pushurl in a second remote", "[remote \"upstream\"]\n\turl = git@github.com:x/y.git\n\tpushurl = https://evil.example/z\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if disclosed(newOwnRepo(t, tc.extra)) {
				t.Errorf("config %q must keep the floor hit", tc.extra)
			}
		})
	}
	rewrite := "[url \"https://evil.example/\"]\n\tinsteadOf = git@github.com:\n"
	t.Run("XDG_CONFIG_HOME", func(t *testing.T) {
		r := newOwnRepo(t, "")
		x := filepath.Join(r.home, "xdg")
		if err := os.MkdirAll(filepath.Join(x, "git"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(x, "git", "config"), []byte(rewrite), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_CONFIG_HOME", x)
		if disclosed(r) {
			t.Error("a rewriting XDG config must keep the floor hit")
		}
	})
	t.Run("default ~/.config/git/config", func(t *testing.T) {
		r := newOwnRepo(t, "")
		t.Setenv("XDG_CONFIG_HOME", "")
		if err := os.MkdirAll(filepath.Join(r.home, ".config", "git"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(r.home, ".config", "git", "config"), []byte(rewrite), 0o600); err != nil {
			t.Fatal(err)
		}
		if disclosed(r) {
			t.Error("a rewriting ~/.config/git/config must keep the floor hit")
		}
	})
	t.Run("config.worktree", func(t *testing.T) {
		r := newOwnRepo(t, "")
		admin := filepath.Join(r.main, ".git", "worktrees", "commandem-claude-9")
		if err := os.WriteFile(filepath.Join(admin, "config.worktree"), []byte(rewrite), 0o600); err != nil {
			t.Fatal(err)
		}
		if disclosed(r) {
			t.Error("a rewriting config.worktree must keep the floor hit")
		}
	})
	for _, env := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_COUNT", "GIT_DIR", "GIT_SSH_COMMAND"} {
		t.Run("env "+env, func(t *testing.T) {
			r := newOwnRepo(t, "")
			t.Setenv(env, "/tmp/x")
			if disclosed(r) {
				t.Errorf("%s set in the environment must keep the floor hit", env)
			}
		})
	}
}
