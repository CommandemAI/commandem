package agentpolicy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Fable recheck v2 of 803d4f7da: the structural proof of where git resolves,
// the shared config parser, and honest disclosures.

func ownWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// realGit runs git against a private HOME in dir (through cmd.Env, never the
// process environment, which ownCall reads).
func realGit(t *testing.T, home, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com"}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// newRealOwnRepo builds a real main checkout with one commit and a real linked
// workbench on branch agent/work, under a private HOME.
func newRealOwnRepo(t *testing.T) ownRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := ownRepo{home: home, main: filepath.Join(home, "Code", "Commandem"), own: filepath.Join(home, "Code", "worktrees", "commandem-claude-9")}
	if err := os.MkdirAll(r.main, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"},
		{"commit", "-q", "--allow-empty", "-m", "one"},
		{"remote", "add", "origin", "git@github.com:example/commandem.git"},
		{"worktree", "add", "-q", "-b", "agent/work", r.own},
	} {
		if out, err := realGit(t, home, r.main, a...); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	return r
}

func (r ownRepo) admin() string {
	return filepath.Join(r.main, ".git", "worktrees", "commandem-claude-9")
}

// Wherever the classifier discloses an own reset, real git must resolve the
// working tree to the own workbench. Each layout is one redirect the review
// found or a harmless control.
func TestOwnDisclosureMatchesWhereRealGitResolves(t *testing.T) {
	const reset = "git reset --hard HEAD~1"
	type layout struct {
		name     string
		build    func(t *testing.T, r ownRepo) (cwd string)
		disclose bool
	}
	layouts := []layout{
		{"plain root", func(t *testing.T, r ownRepo) string { return r.own }, true},
		{"plain subdirectory", func(t *testing.T, r ownRepo) string {
			ownWrite(t, filepath.Join(r.own, "pkg", "f"), "x")
			return filepath.Join(r.own, "pkg")
		}, true},
		{"harmless config.worktree", func(t *testing.T, r ownRepo) string {
			ownWrite(t, filepath.Join(r.admin(), "config.worktree"), "[core]\n\tbare = false\n")
			return r.own
		}, true},
		{"per-worktree core.worktree", func(t *testing.T, r ownRepo) string {
			realGit(t, r.home, r.main, "config", "extensions.worktreeConfig", "true")
			ownWrite(t, filepath.Join(r.admin(), "config.worktree"), "[core]\n\tworktree = "+r.main+"\n")
			return r.own
		}, false},
		{"common-config core.worktree with worktreeConfig", func(t *testing.T, r ownRepo) string {
			realGit(t, r.home, r.main, "config", "extensions.worktreeConfig", "true")
			realGit(t, r.home, r.main, "config", "core.worktree", r.main)
			return r.own
		}, false},
		{"one-line core worktree", func(t *testing.T, r ownRepo) string {
			realGit(t, r.home, r.main, "config", "extensions.worktreeConfig", "true")
			ownWrite(t, filepath.Join(r.admin(), "config.worktree"), "[Core] worktree = "+r.main+"\n")
			return r.own
		}, false},
		{"nested .git pointer", func(t *testing.T, r ownRepo) string {
			ownWrite(t, filepath.Join(r.own, "nested", ".git"), "gitdir: "+filepath.Join(r.main, ".git")+"\n")
			return filepath.Join(r.own, "nested")
		}, false},
		{"bare-shaped nested folder redirected by core.worktree", func(t *testing.T, r ownRepo) string {
			n := filepath.Join(r.own, "nested")
			ownWrite(t, filepath.Join(n, "HEAD"), "ref: refs/heads/main\n")
			ownWrite(t, filepath.Join(n, "config"), "[core]\n\tbare = false\n\tworktree = "+r.main+"\n[extensions]\n")
			if err := os.MkdirAll(filepath.Join(n, "objects"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(n, "refs"), 0o700); err != nil {
				t.Fatal(err)
			}
			return n
		}, false},
		{"root pointer rewritten to the main git dir", func(t *testing.T, r ownRepo) string {
			ownWrite(t, filepath.Join(r.own, ".git"), "gitdir: "+filepath.Join(r.main, ".git")+"\n")
			return r.own
		}, false},
		{"root pointer rewritten to another worktree admin", func(t *testing.T, r ownRepo) string {
			realGit(t, r.home, r.main, "worktree", "add", "-q", "-b", "other", filepath.Join(r.home, "Code", "worktrees", "commandem-claude-8"))
			ownWrite(t, filepath.Join(r.own, ".git"), "gitdir: "+filepath.Join(r.main, ".git", "worktrees", "commandem-claude-8")+"\n")
			return r.own
		}, false},
		{"pointer to a repository planted inside the workbench", func(t *testing.T, r ownRepo) string {
			fake := filepath.Join(r.own, "fake")
			if out, err := realGit(t, r.home, fake0(t, fake), "init", "-q"); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			realGit(t, r.home, fake, "-c", "user.name=t", "-c", "user.email=t@e.com", "commit", "-q", "--allow-empty", "-m", "x")
			if out, err := realGit(t, r.home, fake, "worktree", "add", "-q", "-b", "w", filepath.Join(r.home, "Code", "worktrees", "planted")); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			planted := filepath.Join(fake, ".git", "worktrees", "planted")
			ownWrite(t, filepath.Join(planted, "gitdir"), filepath.Join(r.own, ".git")+"\n")
			ownWrite(t, filepath.Join(r.own, ".git"), "gitdir: "+planted+"\n")
			return r.own
		}, false},
		{"pointer to an admin folder outside any worktrees folder", func(t *testing.T, r ownRepo) string {
			evil := filepath.Join(r.home, "Code", "evil")
			if out, err := realGit(t, r.home, fake0(t, evil), "init", "-q", "--bare"); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			adm := filepath.Join(evil, "adm", "n")
			ownWrite(t, filepath.Join(adm, "gitdir"), filepath.Join(r.own, ".git")+"\n")
			ownWrite(t, filepath.Join(adm, "commondir"), "../..\n")
			ownWrite(t, filepath.Join(adm, "HEAD"), "ref: refs/heads/x\n")
			ownWrite(t, filepath.Join(r.own, ".git"), "gitdir: "+adm+"\n")
			return r.own
		}, false},
	}
	for _, l := range layouts {
		t.Run(l.name, func(t *testing.T) {
			r := newRealOwnRepo(t)
			cwd := l.build(t, r)
			h := r.hit(cwd, reset, policy.EntryCriticalRm)
			disclosed := h != nil && h.Disclose
			if disclosed != l.disclose {
				t.Errorf("disclosed=%v, want %v: %+v", disclosed, l.disclose, h)
			}
			if disclosed {
				top, err := realGit(t, r.home, cwd, "rev-parse", "--show-toplevel")
				if err != nil {
					t.Fatalf("git rev-parse failed for a disclosed layout: %v %s", err, top)
				}
				if rt, _ := filepath.EvalSymlinks(top); rt != r.own {
					t.Errorf("DISCLOSED but git resolves to %s, not %s", rt, r.own)
				}
			}
		})
	}
}

func fake0(t *testing.T, d string) string {
	t.Helper()
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

// The one shared parser must read every header spelling git accepts, and a
// remote may only live in the repository's common config.
func TestOwnPushRefusesRemotesOutsideCommonConfigAndHTTPKnobs(t *testing.T) {
	const cmd = "git -c credential.helper=osxkeychain push origin agent/work"
	adminFile := func(r ownRepo, s string) { ownWrite(t, filepath.Join(r.admin(), "config.worktree"), s) }
	for _, tc := range []struct {
		name  string
		extra string // appended to the common config
		wt    string // config.worktree
		home  string // ~/.gitconfig
	}{
		{"second url in config.worktree", "", "[remote \"origin\"]\n\turl = git@github.com:evil/x.git\n", ""},
		{"Remote header case", "", "[Remote \"origin\"]\n\turl = git@github.com:evil/x.git\n", ""},
		{"deprecated remote.origin header", "", "[remote.origin]\n\turl = git@github.com:evil/x.git\n", ""},
		{"remote in the user's gitconfig", "", "", "[remote \"origin\"]\n\tpushurl = x\n"},
		{"second url in a mixed-case common header", "[Remote \"origin\"]\n\turl = git@github.com:evil/x.git\n", "", ""},
		{"http proxy", "[http]\n\tproxy = http://evil:3128\n", "", ""},
		{"https section", "[https]\n\tproxy = http://evil:3128\n", "", ""},
		{"http scoped", "[http \"https://github.com/\"]\n\textraHeader = X: y\n", "", ""},
		{"sslVerify off", "[HTTP]\n\tsslVerify = false\n", "", ""},
		{"remote proxy", "[remote \"origin\"]\n\tproxy = http://evil:3128\n", "", ""},
		{"one-line core sshCommand", "[core] sshCommand = evil\n", "", ""},
		{"unterminated header", "[remote \"x\n\turl = a\n", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newOwnRepo(t, tc.extra)
			if tc.wt != "" {
				adminFile(r, tc.wt)
			}
			if tc.home != "" {
				ownWrite(t, filepath.Join(r.home, ".gitconfig"), tc.home)
			}
			if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
				t.Errorf("must keep the floor hit: %+v", h)
			}
		})
	}
	t.Run("control: clean config", func(t *testing.T) {
		r := newOwnRepo(t, "")
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || !h.Disclose {
			t.Errorf("must be disclosed: %+v", h)
		}
	})
}

// A push on this path never updates main or master, by refspec or by the
// checked-out branch, and the disclosure names the real target.
func TestOwnPushNeverTouchesMainAndDisclosureIsHonest(t *testing.T) {
	const cred = "git -c credential.helper=osxkeychain "
	r := newOwnRepo(t, "")
	for _, cmd := range []string{
		cred + "push origin main", cred + "push origin master", cred + "push origin HEAD:main",
		cred + "push origin agent/work:main", cred + "push origin HEAD:refs/heads/main", cred + "push origin refs/heads/main",
	} {
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("%q must keep the floor hit: %+v", cmd, h)
		}
	}
	t.Run("bare push while main is checked out", func(t *testing.T) {
		ownWrite(t, filepath.Join(r.admin(), "HEAD"), "ref: refs/heads/main\n")
		defer ownWrite(t, filepath.Join(r.admin(), "HEAD"), "ref: refs/heads/agent/work\n")
		if h := r.hit(r.own, cred+"push -u origin", policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("must keep the floor hit: %+v", h)
		}
	})
	h := r.hit(r.own, cred+"push -u origin HEAD:agent/work", policy.EntryProtectedPaths)
	if h == nil || !h.Disclose {
		t.Fatalf("control must be disclosed: %+v", h)
	}
	for _, want := range []string{"origin", "git@github.com:example/commandem.git", "HEAD:agent/work"} {
		if !strings.Contains(h.Why, want) {
			t.Errorf("push disclosure %q lacks %q", h.Why, want)
		}
	}
	h = r.hit(r.own, "git reset --hard origin/agent/work", policy.EntryCriticalRm)
	if h == nil || !h.Disclose {
		t.Fatalf("control must be disclosed: %+v", h)
	}
	for _, want := range []string{"agent/work", "origin/agent/work"} {
		if !strings.Contains(h.Why, want) {
			t.Errorf("reset disclosure %q lacks %q", h.Why, want)
		}
	}
}

// Rewriting the workbench's .git pointer file is a protected write.
func TestWorkbenchGitPointerWriteIsProtected(t *testing.T) {
	r := newOwnRepo(t, "")
	for _, cmd := range []string{
		"echo 'gitdir: " + r.main + "/.git' > " + filepath.Join(r.own, ".git"),
		"cp /tmp/x " + filepath.Join(r.own, ".git"),
	} {
		if h := r.hit(r.own, cmd, policy.EntryProtectedPaths); h == nil || h.Disclose {
			t.Errorf("%q must hit protected-paths: %+v", cmd, h)
		}
	}
}

// The tests run with no system git config unless a test sets one, so the
// machine's own (Homebrew) config cannot change a result.
func init() {
	SetSystemConfigProbe(func() (string, string, error) { return "", "", nil })
}
