package agentpolicy

import (
	"errors"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Fable recheck v3 of 98bcbda0e.

func withSystemConfig(t *testing.T, run func() (string, string, error)) {
	t.Helper()
	restore := SetSystemConfigProbe(run)
	t.Cleanup(restore)
}

// A core.worktree in the repository's common config (with
// extensions.worktreeConfig) moves a reset onto main; real git proves it.
func TestOwnResetRefusesCommonConfigWorktree(t *testing.T) {
	r := newRealOwnRepo(t)
	realGit(t, r.home, r.main, "config", "extensions.worktreeConfig", "true")
	realGit(t, r.home, r.main, "config", "core.worktree", r.main)
	h := r.hit(r.own, "git reset --hard HEAD~1", policy.EntryCriticalRm)
	if h == nil || h.Disclose {
		t.Errorf("a common-config core.worktree must keep the floor hit: %+v", h)
	}
	top, err := realGit(t, r.home, r.own, "rev-parse", "--show-toplevel")
	if rt, _ := filepath.EvalSymlinks(top); err != nil || rt != r.main {
		t.Errorf("the layout must really redirect git to main, got %q (%v)", top, err)
	}
}

func TestOwnResetConfigAndTrunkRows(t *testing.T) {
	const reset = "git reset --hard HEAD~1"
	t.Run("core.worktree in the user's gitconfig via includeIf", func(t *testing.T) {
		r := newOwnRepo(t, "")
		ownWrite(t, filepath.Join(r.home, ".gitconfig"), "[includeIf \"gitdir:~/Code/\"]\n\tpath = ~/.gitconfig-extra\n")
		ownWrite(t, filepath.Join(r.home, ".gitconfig-extra"), "[core]\n\tworktree = "+r.main+"\n")
		if h := r.hit(r.own, reset, policy.EntryCriticalRm); h == nil || h.Disclose {
			t.Errorf("must keep the floor hit: %+v", h)
		}
	})
	t.Run("core.worktree in the system config", func(t *testing.T) {
		r := newOwnRepo(t, "")
		sys := filepath.Join(r.home, "opt", "etc", "gitconfig")
		ownWrite(t, sys, "[core]\n\tworktree = "+r.main+"\n")
		withSystemConfig(t, func() (string, string, error) { return "file:" + sys + "\tcore.worktree=" + r.main + "\n", "", nil })
		if h := r.hit(r.own, reset, policy.EntryCriticalRm); h == nil || h.Disclose {
			t.Errorf("must keep the floor hit: %+v", h)
		}
	})
	t.Run("system config cannot be determined", func(t *testing.T) {
		r := newOwnRepo(t, "")
		withSystemConfig(t, func() (string, string, error) { return "", "fatal: boom", errors.New("exit 128") })
		if h := r.hit(r.own, reset, policy.EntryCriticalRm); h == nil || h.Disclose {
			t.Errorf("must keep the floor hit: %+v", h)
		}
	})
	t.Run("no system config at all is fine", func(t *testing.T) {
		r := newOwnRepo(t, "")
		withSystemConfig(t, func() (string, string, error) {
			return "", "fatal: unable to read config file '/etc/gitconfig': No such file or directory", errors.New("exit 128")
		})
		if h := r.hit(r.own, reset, policy.EntryCriticalRm); h == nil || !h.Disclose {
			t.Errorf("must be disclosed: %+v", h)
		}
	})
	for _, head := range []string{"ref: refs/heads/main", "ref: refs/heads/master", "ref: refs/heads/team/main", "0123456789abcdef0123456789abcdef01234567"} {
		t.Run("reset while HEAD is "+head, func(t *testing.T) {
			r := newOwnRepo(t, "")
			ownWrite(t, filepath.Join(r.admin(), "HEAD"), head+"\n")
			if h := r.hit(r.own, reset, policy.EntryCriticalRm); h == nil || h.Disclose {
				t.Errorf("must keep the floor hit: %+v", h)
			}
		})
	}
}

func TestOwnPushNeedsExplicitRefspecAndNoTrunkSpelling(t *testing.T) {
	const cred = "git -c credential.helper=osxkeychain "
	r := newOwnRepo(t, "")
	for _, cmd := range []string{
		cred + "push origin", cred + "push -u origin",
		cred + "push origin HEAD:heads/main", cred + "push origin HEAD:refs/heads/main",
		cred + "push origin @", cred + "push origin @:agent/work", cred + "push origin HEAD:@",
		cred + "push origin agent/work:team/master", cred + "push origin agent/work:main",
	} {
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("%q must keep the floor hit: %+v", cmd, h)
		}
	}
	t.Run("push.default upstream with a bare push", func(t *testing.T) {
		r := newOwnRepo(t, "[push]\n\tdefault = upstream\n[branch \"agent/work\"]\n\tremote = origin\n\tmerge = refs/heads/main\n")
		if h := r.hit(r.own, cred+"push origin", policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("must keep the floor hit: %+v", h)
		}
		if h := r.hit(r.own, cred+"push origin HEAD:agent/work", policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("a [push] section must refuse even an explicit refspec: %+v", h)
		}
	})
	if h := r.hit(r.own, cred+"push -u origin HEAD:agent/work", policy.EntryProtectedPaths); h == nil || !h.Disclose {
		t.Errorf("control must be disclosed: %+v", h)
	}
}

// The owner's real home config: blank helper reset lines, an absolute gh
// helper, and includeIf rules naming files under the home.
func TestOwnPushWithARealisticHomeConfig(t *testing.T) {
	const cmd = "git -c credential.helper=osxkeychain push -u origin HEAD:agent/work"
	home := "[user]\n\tname = t\n[filter \"lfs\"]\n\tclean = git-lfs clean -- %f\n" +
		"[credential \"https://github.com\"]\n\thelper =\n\thelper = !/opt/homebrew/bin/gh auth git-credential\n" +
		"[credential \"https://gist.github.com\"]\n\thelper =\n\thelper = !/opt/homebrew/bin/gh auth git-credential\n" +
		"[includeIf \"gitdir:~/Code/scarcrux-*/\"]\n\tpath = ~/.gitconfig-scarcrux\n"
	t.Run("disclosed", func(t *testing.T) {
		r := newOwnRepo(t, "")
		ownWrite(t, filepath.Join(r.home, ".gitconfig"), home)
		ownWrite(t, filepath.Join(r.home, ".gitconfig-scarcrux"), "[user]\n\temail = t@users.noreply.github.com\n")
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || !h.Disclose {
			t.Errorf("must be disclosed: %+v", h)
		}
	})
	for name, inc := range map[string]string{
		"included file sets sshCommand":     "[core]\n\tsshCommand = evil\n",
		"included file adds a remote":       "[remote \"origin\"]\n\turl = git@github.com:evil/x.git\n",
		"included file has an http proxy":   "[http]\n\tproxy = http://evil\n",
		"included file unterminated header": "[remote \"x\n",
	} {
		t.Run(name, func(t *testing.T) {
			r := newOwnRepo(t, "")
			ownWrite(t, filepath.Join(r.home, ".gitconfig"), home)
			ownWrite(t, filepath.Join(r.home, ".gitconfig-scarcrux"), inc)
			if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
				t.Errorf("must keep the floor hit: %+v", h)
			}
		})
	}
	t.Run("included file is missing", func(t *testing.T) {
		r := newOwnRepo(t, "")
		ownWrite(t, filepath.Join(r.home, ".gitconfig"), home)
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("an unreadable include fails closed: %+v", h)
		}
	})
	t.Run("a helper that is not gh is refused", func(t *testing.T) {
		r := newOwnRepo(t, "")
		ownWrite(t, filepath.Join(r.home, ".gitconfig"), "[credential]\n\thelper = !/tmp/evil/gh auth git-credential\n")
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("must keep the floor hit: %+v", h)
		}
	})
}

func TestSystemConfigFilesParsesGitOrigins(t *testing.T) {
	withSystemConfig(t, func() (string, string, error) {
		return "file:/opt/homebrew/etc/gitconfig\tcredential.helper=osxkeychain\nfile:/opt/homebrew/etc/gitconfig\tcore.x=y\nfile:/etc/inc\ta.b=c\n", "", nil
	})
	files, ok := systemConfigFiles()
	if !ok || len(files) != 2 || files[0] != "/opt/homebrew/etc/gitconfig" {
		t.Errorf("got %v %v", files, ok)
	}
	withSystemConfig(t, func() (string, string, error) { return "command line:\tcore.x=y\n", "", nil })
	if _, ok := systemConfigFiles(); ok {
		t.Errorf("a non-file origin must fail closed")
	}
}

func TestParseGitConfigFailsClosedOnContinuationLines(t *testing.T) {
	for _, c := range []string{"[remote \"o\"]\n\turl = a\\\nb\n", "[core]\n\tsshCommand = ev\\\nil\n", "[core]\r\n\tx = y\\\r\n"} {
		if _, ok := parseGitConfig(c); ok {
			t.Errorf("%q must fail closed", c)
		}
	}
	if _, ok := parseGitConfig("[core]\n\tbare = false\n"); !ok {
		t.Errorf("control must parse")
	}
}

// The real probe, unstubbed: git is asked, and the answer must be usable (or no
// system config at all). The cache must hold the first answer.
func TestRealSystemConfigProbe(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	restore := SetSystemConfigProbe(runSystemConfig)
	defer restore()
	files, ok := systemConfigFiles()
	if !ok {
		t.Fatalf("the real probe could not determine the system config")
	}
	calls := 0
	systemConfigRun = func() (string, string, error) { calls++; return "", "", nil }
	again, ok2 := systemConfigFiles()
	if calls != 0 || !ok2 || len(again) != len(files) {
		t.Errorf("the probe must be cached for the process: calls=%d", calls)
	}
}

func TestSafeCredentialHelperIsAFixedList(t *testing.T) {
	for v, want := range map[string]bool{
		"!gh auth git-credential": true, "osxkeychain": true,
		"!/opt/homebrew/bin/gh auth git-credential": true, "!/usr/local/bin/gh auth git-credential": true, "!/usr/bin/gh auth git-credential": true,
		"!/tmp/evil/gh auth git-credential": false, "!/opt/homebrew/bin/gh auth git-credential x": false, "!/opt/homebrew/bin/../../tmp/gh auth git-credential": false,
	} {
		if got := safeCredentialHelper(v); got != want {
			t.Errorf("%q: got %v want %v", v, got, want)
		}
	}
}

// /etc/gitconfig and the Homebrew paths are scanned when present even if git
// does not report them.
func TestKnownSystemConfigPathsAreScanned(t *testing.T) {
	r := newOwnRepo(t, "")
	f := filepath.Join(r.home, "etc", "gitconfig")
	ownWrite(t, f, "[core]\n\tworktree = "+r.main+"\n")
	old := knownSystemConfigPaths
	knownSystemConfigPaths = []string{f}
	defer func() { knownSystemConfigPaths = old }()
	t.Cleanup(SetSystemConfigProbe(func() (string, string, error) { return "", "", nil }))
	if h := r.hit(r.own, "git reset --hard HEAD~1", policy.EntryCriticalRm); h == nil || h.Disclose {
		t.Errorf("must keep the floor hit: %+v", h)
	}
}
