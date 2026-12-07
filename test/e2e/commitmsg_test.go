package e2e

// The commit-msg hook (scripts/git-hooks/commit-msg) and the pre-push wip
// refusal are shell scripts driven by git, so they are proven the way
// prepush_test.go proves pre-push: a hermetic scratch repo in a temp HOME,
// the REAL hook copied into .git/hooks, and real `git commit` / `git push`.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hookScriptSource(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// installHookIfPresent copies a tracked hook into the repo. A missing source
// is tolerated so the tests can be seen RED before the hook exists.
func installHookIfPresent(t *testing.T, work, name string) {
	t.Helper()
	src, err := os.ReadFile(hookScriptSource(t, name))
	if err != nil {
		return
	}
	dir := filepath.Join(work, ".git", "hooks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), src, 0o755); err != nil {
		t.Fatal(err)
	}
}

func newCommitMsgRepo(t *testing.T) (home, work string) {
	t.Helper()
	home = t.TempDir()
	work = filepath.Join(home, "Code", "msgproj")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	mustHookGit(t, home, work, "commit", "-q", "--allow-empty", "-m", "chore: init")
	installHookIfPresent(t, work, "commit-msg")
	return home, work
}

func tryCommit(t *testing.T, home, work, msg string) (string, int) {
	t.Helper()
	_, errb, code := hookGit(t, home, work, nil, "commit", "-q", "--allow-empty", "-m", msg)
	return errb, code
}

func TestCommitMsgHook(t *testing.T) {
	t.Parallel()
	long73 := "feat(chat): " + strings.Repeat("x", 73-len("feat(chat): "))
	long72 := "feat(chat): " + strings.Repeat("x", 72-len("feat(chat): "))
	longMerge := "Merge: " + strings.Repeat("landing a very long branch name ", 3)

	cases := []struct {
		name   string
		branch string // "" = stay on main
		msg    string
		reject bool
		want   []string // substrings the refusal must contain
	}{
		{"good conventional", "", "feat(chat): add receipt links", false, nil},
		{"good scopeless breaking", "", "fix!: drop the old flag", false, nil},
		{"bad type", "", "added: a thing", true, []string{"<type>(<scope>): <subject>", "added: a thing", "Valid subject example"}},
		{"73 characters", "", long73, true, []string{"at most 72", "73 characters"}},
		{"72 characters ok", "", long72, false, nil},
		{"co-authored-by trailer", "", "feat(x): add y\n\nCo-Authored-By: Someone <a@b.c>", true, []string{"Co-Authored-By", "Someone"}},
		{"wip on main", "", "wip: checkpoint", true, []string{"no 'wip' subjects on main", "wip: checkpoint"}},
		{"wip on agent branch", "agent/x", "wip(chat): checkpoint", false, nil},
		{"fixup on agent branch", "agent/x", "fixup! feat: thing", false, nil},
		{"fixup on main", "", "fixup! feat: thing", true, []string{"allowed only off main"}},
		{"long Merge: subject", "", longMerge, true, []string{"chore(merge):"}},
		{"short Merge: subject", "", "Merge: roadmap triage", true, []string{"chore(merge):"}},
		{"conventional merge subject", "", "chore(merge): land roadmap triage", false, nil},
		{"git merge branch subject", "", "Merge branch 'agent/some-very-long-branch-name-that-goes-well-past-seventy-two-chars'", true, []string{"chore(merge):"}},
		{"Revert generated", "", `Revert "x"`, false, nil},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home, work := newCommitMsgRepo(t)
			if tc.branch != "" {
				mustHookGit(t, home, work, "switch", "-q", "-c", tc.branch)
			}
			errb, code := tryCommit(t, home, work, tc.msg)
			if tc.reject && code == 0 {
				t.Fatalf("commit %q was ACCEPTED; want refused", tc.msg)
			}
			if !tc.reject && code != 0 {
				t.Fatalf("commit %q refused (exit %d): %s", tc.msg, code, errb)
			}
			for _, w := range tc.want {
				if !strings.Contains(errb, w) {
					t.Errorf("refusal missing %q\nstderr: %s", w, errb)
				}
			}
		})
	}
}

func TestPrePushRefusesWipOnMain(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "wipproj", "")
	mustHookGit(t, home, work, "switch", "-q", "-c", "agent/x")
	commitFile(t, home, work, "a.go", "package main\n", "wip: checkpoint one")
	commitFile(t, home, work, "b.go", "package main\n", "chore: tidy")
	mustHookGit(t, home, work, "switch", "-q", "main")
	mustHookGit(t, home, work, "merge", "-q", "--no-ff", "-m", "Merge: land x", "agent/x")
	wipSha, _, _ := hookGit(t, home, work, nil, "rev-parse", "--short", "agent/x~1")
	wipSha = strings.TrimSpace(wipSha)

	// The wip branch itself may be pushed (checkpoints are fine off main).
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "agent/x"); code != 0 {
		t.Fatalf("push of agent branch with wip refused (exit %d)\n%s\n%s", code, out, errb)
	}
	_, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main")
	if code == 0 {
		t.Fatalf("push of main containing a wip commit was ACCEPTED; want refused")
	}
	for _, w := range []string{"wip commits on main", "wip: checkpoint one"} {
		if !strings.Contains(errb, w) {
			t.Errorf("refusal missing %q\nstderr: %s", w, errb)
		}
	}
	if wipSha == "" || !strings.Contains(errb, wipSha) {
		t.Errorf("refusal does not name the offending commit id %q\nstderr: %s", wipSha, errb)
	}
	// The roadmap escape hatch must not bypass it.
	if _, _, code := hookGit(t, home, work, []string{"COMMANDEM_SKIP_ROADMAP_CHECK=1"}, "push", "-q", "origin", "main"); code == 0 {
		t.Errorf("COMMANDEM_SKIP_ROADMAP_CHECK=1 bypassed the wip refusal")
	}
}

// TestPrePushWipAllowlistIsExactFullShaOnly pins the allowlist of wip commits
// already merged to main (scripts/git-hooks/prepush-wip-allowlist.txt): a full
// sha is skipped, a new wip commit and any short sha or prefix are not.
func TestPrePushWipAllowlistIsExactFullShaOnly(t *testing.T) {
	t.Parallel()
	const allowPath = "scripts/git-hooks/prepush-wip-allowlist.txt"
	setup := func(t *testing.T) (home, work, wipFull string) {
		home = t.TempDir()
		work = newHookRepo(t, home, "wipallow", "")
		mustHookGit(t, home, work, "switch", "-q", "-c", "agent/x")
		commitFile(t, home, work, "a.go", "package main\n", "wip: old checkpoint")
		out, _, _ := hookGit(t, home, work, nil, "rev-parse", "HEAD")
		wipFull = strings.TrimSpace(out)
		mustHookGit(t, home, work, "switch", "-q", "main")
		mustHookGit(t, home, work, "merge", "-q", "--no-ff", "-m", "Merge: land x", "agent/x")
		return
	}
	allow := func(t *testing.T, home, work, line string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(work, allowPath)), 0o755); err != nil {
			t.Fatal(err)
		}
		commitFile(t, home, work, allowPath, "# comment\n"+line+"\n", "chore: allowlist")
	}
	t.Run("full sha passes", func(t *testing.T) {
		home, work, full := setup(t)
		allow(t, home, work, full+" # carried by landing x")
		if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
			t.Fatalf("allowlisted full sha refused (exit %d)\n%s\n%s", code, out, errb)
		}
	})
	t.Run("new wip commit still refuses", func(t *testing.T) {
		home, work, full := setup(t)
		allow(t, home, work, full)
		commitFile(t, home, work, "n.go", "package main\n", "wip: brand new")
		_, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main")
		if code == 0 {
			t.Fatalf("new wip commit was ACCEPTED")
		}
		if !strings.Contains(errb, "wip: brand new") || strings.Contains(errb, "wip: old checkpoint") {
			t.Errorf("refusal should name only the new wip commit\nstderr: %s", errb)
		}
	})
	t.Run("short sha and prefix never match", func(t *testing.T) {
		for _, n := range []int{7, 12, 39} {
			home, work, full := setup(t)
			allow(t, home, work, full[:n])
			if _, _, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code == 0 {
				t.Fatalf("%d-char prefix in the allowlist was ACCEPTED", n)
			}
		}
	})
}
