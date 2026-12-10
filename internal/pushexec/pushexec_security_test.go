package pushexec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Security review 2026-12-09 findings, unit level.

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// unitRepo is a repo with a local bare origin and a private HOME and support dir.
func unitRepo(t *testing.T) (home, repo, bare, branch string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	if err := os.MkdirAll(filepath.Join(home, "support"), 0o700); err != nil {
		t.Fatal(err)
	}
	repo = filepath.Join(home, "repo")
	bare = filepath.Join(home, "origin.git")
	for _, a := range [][]string{{"init", "-q", repo}, {"init", "-q", "--bare", bare}} {
		if out, err := exec.Command("git", a...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	gitT(t, repo, "config", "user.email", "t@e.com")
	gitT(t, repo, "config", "user.name", "t")
	gitT(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	gitT(t, repo, "remote", "add", "origin", bare)
	branch = gitT(t, repo, "symbolic-ref", "--short", "HEAD")
	return
}

func TestIdentityHostAllowlistIsExactNotSubstring(t *testing.T) {
	real, _ := Identity("git@github.com:ExampleOrg/example-repo.git")
	for _, u := range []string{
		"git@evilgithub.example:ExampleOrg/example-repo.git",
		"git@github.evil.example:ExampleOrg/example-repo.git",
		"ssh://git@github-evil.example.com/ExampleOrg/example-repo.git",
		"https://notgithub.com/ExampleOrg/example-repo",
	} {
		id, r := Identity(u)
		if r == nil && id == real {
			t.Errorf("%q normalized to the real GitHub repository %q", u, id)
		}
	}
	for _, u := range []string{"git@ssh.github.com:ExampleOrg/example-repo.git", "git@github-commandem-deploy:ExampleOrg/example-repo.git"} {
		if id, r := Identity(u); r != nil || id != real {
			t.Errorf("%q: %q %v, want %q", u, id, r, real)
		}
	}
}

func TestValidatePushesTheCheckedSHA(t *testing.T) {
	home, repo, _, branch := unitRepo(t)
	plan, rf := Validate(context.Background(), home, repo, "origin", branch)
	if rf != nil {
		t.Fatal(rf)
	}
	want := plan.SHA + ":refs/heads/" + branch
	if plan.SHA == "" || plan.Argv[len(plan.Argv)-1] != want {
		t.Fatalf("argv must end with %q: %v", want, plan.Argv)
	}
}

// The executor's git must not honor code-running keys from config.worktree,
// which a sandboxed chat may be able to write.
func TestExecuteRefusesDangerousConfigFromWorktreeConfig(t *testing.T) {
	cases := map[string][]string{
		"core.hooksPath":  {"core.hooksPath", "/nonexistent/evil-hooks"},
		"core.sshCommand": {"core.sshCommand", "/nonexistent/evil-ssh"},
		"insteadOf":       {"url./nonexistent/evil.insteadOf", "/x/"},
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			home, repo, bare, branch := unitRepo(t)
			gitT(t, repo, "config", "extensions.worktreeConfig", "true")
			// Written as a file: the agent git shim refuses `git config core.hooksPath`.
			section, key, _ := strings.Cut(kv[0], ".")
			if i := strings.LastIndex(kv[0], "."); strings.HasPrefix(kv[0], "url.") && i > 0 {
				section, key = `url "`+kv[0][len("url."):i]+`"`, kv[0][i+1:]
			}
			cfg := "[" + section + "]\n\t" + key + " = " + kv[1] + "\n"
			if err := os.WriteFile(filepath.Join(repo, ".git", "config.worktree"), []byte(cfg), 0o600); err != nil {
				t.Fatal(err)
			}
			rc := runExecute(t, home, repo, Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch})
			if rc.Outcome != OutcomeRefused || !strings.Contains(rc.Reason, "worktree_config") {
				t.Fatalf("outcome=%q reason=%q", rc.Outcome, rc.Reason)
			}
			if out, _ := exec.Command("git", "-C", bare, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Output(); len(out) != 0 {
				t.Fatal("the branch was pushed")
			}
		})
	}
}
