package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNaming(t *testing.T) {
	if got := BranchFor("Codex"); got != "agent/codex" {
		t.Fatalf("BranchFor = %q", got)
	}
	if got := ProjectFor("Commandem", "codex"); got != "Commandem-codex" {
		t.Fatalf("ProjectFor = %q", got)
	}
	// A sibling `worktrees/` dir, never nested inside the repo -- a nested
	// worktree would be walked by the repo's own scans and health checks.
	got := DirFor("/Users/x/Code/Commandem", "Commandem", "codex")
	want := "/Users/x/Code/worktrees/commandem-codex"
	if got != want {
		t.Fatalf("DirFor = %q, want %q", got, want)
	}
	if !strings.HasPrefix(got, "/Users/x/Code/") || strings.HasPrefix(got, "/Users/x/Code/Commandem/") {
		t.Fatalf("worktree must be a SIBLING of the repo, got %q", got)
	}
}

func TestDecideLandRefusesDirtyRatherThanStashing(t *testing.T) {
	_, err := DecideLand(State{Branch: "agent/codex", Dir: "/w", Dirty: true, Ahead: 2})
	if err == nil {
		t.Fatal("a dirty workbench must be refused; stashing another agent's work loses it")
	}
	if !strings.Contains(err.Error(), "never stashes") {
		t.Fatalf("the refusal must say why, got %v", err)
	}
}

func TestDecideLandPlans(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		ahead, behind          int
		wantRebase, wantFF, no bool
	}{
		{"in sync is a no-op", 0, 0, false, false, true},
		{"ahead only fast-forwards", 3, 0, false, true, false},
		{"behind only rebases", 0, 2, true, false, false},
		{"diverged does both", 3, 2, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			act, err := DecideLand(State{Ahead: tc.ahead, Behind: tc.behind})
			if err != nil {
				t.Fatal(err)
			}
			if act.Rebase != tc.wantRebase || act.FF != tc.wantFF || act.NoOp != tc.no {
				t.Fatalf("got %+v", act)
			}
		})
	}
}

func TestDecideRemoveProtectsUnlandedWork(t *testing.T) {
	s := State{Agent: "codex", Branch: "agent/codex", Trunk: "main", Ahead: 4}
	if err := DecideRemove(s, false); err == nil {
		t.Fatal("removing a branch with unlanded commits must be refused")
	} else if !strings.Contains(err.Error(), "land") {
		t.Fatalf("the refusal must name the fix, got %v", err)
	}
	if err := DecideRemove(s, true); err != nil {
		t.Fatalf("--force must override: %v", err)
	}
	if err := DecideRemove(State{Dirty: true, Dir: "/w"}, false); err == nil {
		t.Fatal("uncommitted changes must block removal")
	}
	if err := DecideRemove(State{Trunk: "main"}, false); err != nil {
		t.Fatalf("a clean, landed workbench removes cleanly: %v", err)
	}
}

// --- real git ---

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@l",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@l")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "init", "-q", "-b", "main")
	run(t, repo, "config", "user.name", "fixture")
	run(t, repo, "config", "user.email", "fixture@users.noreply.github.com")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", "-A")
	run(t, repo, "commit", "-q", "-m", "base")
	return repo
}

// TestDirs is the lightweight sibling of TestTargetedWorkbenchMatchesFullListing:
// it must report the same set of directories as List, without paying List's
// per-entry git status/rev-list cost -- the resume-ownership guard (the
// Samplemeter incident fix) calls this once per chat open and only needs "which
// dirs are P's workbenches," never ahead/behind/dirty.
func TestDirs(t *testing.T) {
	repo, target := targetedFixture(t)
	run(t, repo, "worktree", "add", filepath.Join(filepath.Dir(repo), "peer"), "-b", "agent/peer")
	run(t, repo, "worktree", "add", filepath.Join(filepath.Dir(repo), "human"), "-b", "human")

	dirs, err := Dirs(repo)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{target: true, filepath.Join(filepath.Dir(repo), "peer"): true}
	if len(dirs) != len(want) {
		t.Fatalf("Dirs = %v, want exactly %v", dirs, want)
	}
	for _, d := range dirs {
		if !want[d] {
			t.Fatalf("Dirs returned non-agent dir %q", d)
		}
	}

	// Callable from a NON-primary worktree too (the ownership guard may be
	// checking a project whose own working_dir IS a workbench).
	fromWorktree, err := Dirs(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(fromWorktree) != len(dirs) {
		t.Fatalf("Dirs(%q) = %v, want the same set as Dirs(repo) = %v", target, fromWorktree, dirs)
	}
}

// TestLandCycleReturnsDivergenceToZero is the property the whole verb exists
// for: after Land, the agent branch equals trunk, so a workbench cannot
// accumulate into the 102-commit divergence trunk-based development forbids.
func TestLandCycleReturnsDivergenceToZero(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(filepath.Dir(repo), DirName, "repo-codex")
	branch := BranchFor("codex")
	if err := Create(repo, dir, branch); err != nil {
		t.Fatal(err)
	}

	// The agent commits twice in its own tree.
	for _, s := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(dir, s+".txt"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		run(t, dir, "add", "-A")
		run(t, dir, "commit", "-q", "-m", s)
	}

	st, err := Observe(dir, branch, "main")
	if err != nil {
		t.Fatal(err)
	}
	if st.Ahead != 2 || st.Behind != 0 || st.Dirty {
		t.Fatalf("want 2 ahead clean, got %+v", st)
	}

	act, err := DecideLand(st)
	if err != nil {
		t.Fatal(err)
	}
	landed, mergeOutput, err := Land(st, repo, act)
	if err != nil {
		t.Fatal(err)
	}
	if landed != 2 {
		t.Fatalf("landed = %d, want 2", landed)
	}
	if !strings.Contains(mergeOutput, "Fast-forward") && !strings.Contains(mergeOutput, "Updating") {
		t.Fatalf("mergeOutput should carry the ff-merge's own stdout, got %q", mergeOutput)
	}

	// Trunk now has the work...
	if out := run(t, repo, "log", "--oneline", "-3", "--format=%s"); !strings.Contains(out, "two") {
		t.Fatalf("trunk missing the landed work: %q", out)
	}
	// ...and the branch is back in sync, which is the whole point.
	after, err := Observe(dir, branch, "main")
	if err != nil {
		t.Fatal(err)
	}
	if after.Diverged() {
		t.Fatalf("after land the workbench must equal trunk, got %+v", after)
	}
}

// TestLandRebasesOntoMovedTrunk covers the realistic case: trunk moved while
// the agent worked, so its commits must replay on top before fast-forwarding.
func TestLandRebasesOntoMovedTrunk(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(filepath.Dir(repo), DirName, "repo-codex")
	branch := BranchFor("codex")
	if err := Create(repo, dir, branch); err != nil {
		t.Fatal(err)
	}
	// Agent commits in its worktree.
	if err := os.WriteFile(filepath.Join(dir, "agent.txt"), []byte("agent"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "agent work")
	// Meanwhile trunk moves (a different file, so no conflict).
	if err := os.WriteFile(filepath.Join(repo, "trunk.txt"), []byte("trunk"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", "-A")
	run(t, repo, "commit", "-q", "-m", "trunk work")

	st, err := Observe(dir, branch, "main")
	if err != nil {
		t.Fatal(err)
	}
	if st.Ahead != 1 || st.Behind != 1 {
		t.Fatalf("want diverged 1/1, got %+v", st)
	}
	act, _ := DecideLand(st)
	if !act.Rebase || !act.FF {
		t.Fatalf("diverged must rebase AND ff, got %+v", act)
	}
	if _, _, err := Land(st, repo, act); err != nil {
		t.Fatal(err)
	}
	after, err := Observe(dir, branch, "main")
	if err != nil {
		t.Fatal(err)
	}
	if after.Diverged() {
		t.Fatalf("want zero divergence, got %+v", after)
	}
	// Both lines of work survived.
	log := run(t, repo, "log", "--format=%s")
	for _, want := range []string{"agent work", "trunk work"} {
		if !strings.Contains(log, want) {
			t.Fatalf("lost %q; log:\n%s", want, log)
		}
	}
}

func TestListFindsOnlyAgentWorktrees(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(filepath.Dir(repo), DirName, "repo-codex")
	if err := Create(repo, dir, BranchFor("codex")); err != nil {
		t.Fatal(err)
	}
	// A non-agent worktree must NOT be listed as a workbench.
	other := filepath.Join(filepath.Dir(repo), "spike")
	run(t, repo, "worktree", "add", other, "-b", "spike/idea")

	got, err := List(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Agent != "codex" {
		t.Fatalf("want exactly the codex workbench, got %+v", got)
	}
}

// TestListReportsMissingRatherThanFailing is the direct reproduction: a
// worktree's directory is deleted out from under git (os.RemoveAll, not
// `git worktree remove`), leaving git's administrative record behind --
// exactly what was observed intermittently on this project during
// concurrent `workbench rm`s. Before the fix, List failed OUTRIGHT the
// instant it hit that one entry, hiding every other, healthy workbench from
// `commandem workbench ls` too.
func TestListReportsMissingRatherThanFailing(t *testing.T) {
	repo := newRepo(t)
	// git resolves symlinks when it reports a worktree's directory in
	// `worktree list --porcelain` (realpath), so comparing against a
	// Go-constructed path needs the same resolution -- the same workaround
	// targetedFixture uses, since t.TempDir() on macOS sits under /var,
	// itself a symlink to /private/var.
	root, err := filepath.EvalSymlinks(filepath.Dir(repo))
	if err != nil {
		t.Fatal(err)
	}
	repo = filepath.Join(root, "repo")

	healthyDir := filepath.Join(filepath.Dir(repo), DirName, "repo-codex")
	if err := Create(repo, healthyDir, BranchFor("codex")); err != nil {
		t.Fatal(err)
	}
	goneDir := filepath.Join(filepath.Dir(repo), DirName, "repo-gemini")
	if err := Create(repo, goneDir, BranchFor("gemini")); err != nil {
		t.Fatal(err)
	}

	// Delete the directory out from under git; the worktree's admin record
	// (.git/worktrees/repo-gemini) survives, which is exactly what makes a
	// subsequent git call against it fail rather than simply not list it.
	if err := os.RemoveAll(goneDir); err != nil {
		t.Fatal(err)
	}

	got, err := List(repo)
	if err != nil {
		t.Fatalf("one missing workbench must not fail the whole listing: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want both entries reported, got %+v", got)
	}
	byAgent := map[string]State{}
	for _, s := range got {
		byAgent[s.Agent] = s
	}
	healthy, ok := byAgent["codex"]
	if !ok || healthy.Missing || healthy.Dir != healthyDir {
		t.Fatalf("healthy workbench must be reported intact, got %+v (present=%v)", healthy, ok)
	}
	gone, ok := byAgent["gemini"]
	if !ok {
		t.Fatalf("missing workbench must still appear in the listing, got %+v", got)
	}
	if !gone.Missing {
		t.Fatalf("workbench with a deleted directory must be Missing=true, got %+v", gone)
	}
	if gone.Dir != goneDir {
		t.Fatalf("missing entry must still carry its path so prune can be suggested, got %+v, want dir %q", gone, goneDir)
	}
	if gone.Branch != BranchFor("gemini") {
		t.Fatalf("missing entry must still carry its branch, got %+v", gone)
	}
	if !strings.Contains(gone.Summary(), "git worktree prune") {
		t.Fatalf("Summary() must suggest `git worktree prune`, got %q", gone.Summary())
	}
}
