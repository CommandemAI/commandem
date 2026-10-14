package workbench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDecidePrune pins the full eligibility bar: dirty, unlanded, busy, and
// recent workbenches are all skipped (each with a reason naming why), and
// only a clean + landed + idle + non-busy workbench is eligible.
func TestDecidePrune(t *testing.T) {
	hour := time.Hour
	for _, tc := range []struct {
		name         string
		s            State
		busy         bool
		idleFor      time.Duration
		wantEligible bool
		wantReason   string
	}{
		{"dirty is skipped", State{Dirty: true}, false, 100 * hour, false, "uncommitted changes"},
		{"unlanded is skipped", State{Ahead: 3}, false, 100 * hour, false, "3 commit(s) not landed"},
		{"busy is skipped", State{}, true, 100 * hour, false, "cwd of a running process"},
		{"recent is skipped", State{}, false, time.Minute, false, "active within the last 48h0m0s"},
		{"eligible: clean, landed, idle, free", State{}, false, 100 * hour, true, ""},
		{"behind-only (not ahead) does not block eligibility", State{Behind: 5}, false, 100 * hour, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := DecidePrune(tc.s, tc.busy, tc.idleFor, 48*hour)
			if got != tc.wantEligible {
				t.Fatalf("eligible = %v, want %v (reason %q)", got, tc.wantEligible, reason)
			}
			if reason != tc.wantReason {
				t.Fatalf("reason = %q, want %q", reason, tc.wantReason)
			}
		})
	}
}

// TestIsBusy is pure -- no lsof, no subprocess -- covering exact match,
// nested-path match, and the common false-positive shape (a sibling
// directory sharing a name prefix) that a naive strings.HasPrefix(c, dir)
// without the separator would wrongly flag.
func TestIsBusy(t *testing.T) {
	dir := "/Users/x/Code/worktrees/alpha-codex"
	cases := []struct {
		name string
		cwds []string
		want bool
	}{
		{"no processes", nil, false},
		{"exact cwd match", []string{dir}, true},
		{"nested cwd match", []string{dir + "/menubar/.build"}, true},
		{"unrelated dir", []string{"/Users/x/Code/worktrees/alpha-gemini"}, false},
		{"sibling sharing a name PREFIX must not false-positive", []string{dir + "-extra"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsBusy(dir, tc.cwds); got != tc.want {
				t.Fatalf("IsBusy = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestIdleSince proves the "newest of commit time and dir mtime" contract
// directly: a workbench whose HEAD commit is old but whose directory was
// JUST touched reads as freshly active (mtime wins), and vice versa.
func TestIdleSince(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(filepath.Dir(repo), DirName, "repo-codex")
	if err := Create(repo, dir, BranchFor("codex")); err != nil {
		t.Fatal(err)
	}

	// Backdate the commit AND the directory mtime equally first, so both
	// start from a known-old baseline.
	old := time.Now().Add(-72 * time.Hour).Truncate(time.Second)
	commitAt(t, dir, "backdated.txt", old)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	since, err := IdleSince(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !since.Equal(old) {
		t.Fatalf("IdleSince = %v, want %v (both signals backdated)", since, old)
	}

	// Now bump ONLY the directory's own mtime forward (no new commit): the
	// newest-of-two-signals contract must pick it up.
	recent := time.Now().Truncate(time.Second)
	if err := os.Chtimes(dir, recent, recent); err != nil {
		t.Fatal(err)
	}
	since, err = IdleSince(dir)
	if err != nil {
		t.Fatal(err)
	}
	if since.Before(recent) {
		t.Fatalf("IdleSince = %v, want >= %v (dir mtime bumped, must win over the old commit)", since, recent)
	}
}

// TestCandidatesEndToEnd wires List + IdleSince + DecidePrune together over
// real git fixtures: one dirty, one with unlanded commits, one landed-but-
// recent, and one landed-and-old. Only the last is eligible.
func TestCandidatesEndToEnd(t *testing.T) {
	repo := newRepo(t)
	now := time.Now()
	old := now.Add(-72 * time.Hour).Truncate(time.Second)

	// Backdate the repo's base commit BEFORE any worktree branches off it, so
	// a workbench that never commits of its own (its HEAD stays identical to
	// trunk's) still carries an old commit timestamp -- otherwise every
	// fixture's HEAD would read as "now" regardless of its directory mtime.
	amendCommitDate(t, repo, old)

	mk := func(agent string) string {
		dir := filepath.Join(filepath.Dir(repo), DirName, "repo-"+agent)
		if err := Create(repo, dir, BranchFor(agent)); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	dirtyDir := mk("dirty")
	if err := os.WriteFile(filepath.Join(dirtyDir, "scratch.txt"), []byte("wip"), 0o644); err != nil {
		t.Fatal(err)
	}

	unlandedDir := mk("unlanded")
	commitAt(t, unlandedDir, "feature.txt", now)

	mk("recent")
	// Landed (no commits of its own ahead of trunk -- same ref as repo HEAD),
	// but freshly created so it reads as active.

	oldDir := mk("old")
	// Also landed; backdate both signals so it clears a long --older-than.
	if err := os.Chtimes(oldDir, old, old); err != nil {
		t.Fatal(err)
	}

	cands, err := Candidates("Base", repo, nil, 48*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 4 {
		t.Fatalf("Candidates returned %d, want 4", len(cands))
	}

	byAgent := map[string]PruneCandidate{}
	for _, c := range cands {
		byAgent[c.Agent] = c
	}

	if c := byAgent["dirty"]; c.Eligible || c.Reason != "uncommitted changes" {
		t.Fatalf("dirty: %+v", c)
	}
	if c := byAgent["unlanded"]; c.Eligible || !strings.Contains(c.Reason, "not landed") {
		t.Fatalf("unlanded: %+v", c)
	}
	if c := byAgent["recent"]; c.Eligible || !strings.Contains(c.Reason, "active within") {
		t.Fatalf("recent: %+v", c)
	}
	if c := byAgent["old"]; !c.Eligible || c.Reason != "" {
		t.Fatalf("old: %+v", c)
	}
	if got := byAgent["old"].Project; got != ProjectFor("Base", "old") {
		t.Fatalf("Project = %q, want %q", got, ProjectFor("Base", "old"))
	}

	// The busy set excludes an otherwise-eligible workbench too. Use the
	// git-resolved Dir from the first pass (not the raw oldDir we built):
	// macOS canonicalizes /var to /private/var in `git worktree list`, and a
	// busy-set match is an exact string compare.
	busyCands, err := Candidates("Base", repo, []string{byAgent["old"].Dir}, 48*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range busyCands {
		if c.Agent == "old" {
			if c.Eligible || c.Reason != "cwd of a running process" {
				t.Fatalf("busy old: %+v", c)
			}
		}
	}
}

// amendCommitDate rewrites dir's HEAD commit's author/committer timestamp in
// place (same content, new date) -- used to backdate a repo's BASE commit
// before any worktree branches off it, so a workbench with no commits of its
// own still inherits an old HEAD timestamp instead of reading as "now".
func amendCommitDate(t *testing.T, dir string, at time.Time) {
	t.Helper()
	ts := at.Format(time.RFC3339)
	cmd := exec.Command("git", "-C", dir, "commit", "--amend", "--no-edit", "--date="+ts)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@l",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@l",
		"GIT_AUTHOR_DATE="+ts, "GIT_COMMITTER_DATE="+ts)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit --amend: %v\n%s", err, out)
	}
}

// commitAt commits name into dir with an explicit (possibly backdated)
// author/committer timestamp, so idle-time tests are deterministic.
func commitAt(t *testing.T, dir, name string, at time.Time) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", "-A")
	ts := at.Format(time.RFC3339)
	cmd := exec.Command("git", "-C", dir, "commit", "-q", "-m", "backdated: "+name)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@l",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@l",
		"GIT_AUTHOR_DATE="+ts, "GIT_COMMITTER_DATE="+ts)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
}

// TestRunningCwdsDetectsRealBusyWorktree is the one integration test that
// exercises the real `lsof` call, proving RunningCwds + IsBusy actually
// detect a live process -- not just the pure logic above. Skips cleanly
// where lsof is unavailable (the documented graceful-degrade case).
func TestRunningCwdsDetectsRealBusyWorktree(t *testing.T) {
	if _, err := exec.LookPath("lsof"); err != nil {
		t.Skip("lsof not on PATH")
	}
	dir := t.TempDir()
	// A real absolute path with symlinks resolved, so it matches lsof's NAME
	// column exactly (macOS /var vs /private/var).
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sleep", "5")
	cmd.Dir = resolved
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	// lsof needs a moment to see the new process's open cwd fd; poll briefly.
	deadline := time.Now().Add(4 * time.Second)
	for {
		cwds := RunningCwds(context.Background())
		if IsBusy(resolved, cwds) {
			return // pass
		}
		if time.Now().After(deadline) {
			t.Fatalf("RunningCwds never reported %s as busy; sample: %v", resolved, cwds)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
