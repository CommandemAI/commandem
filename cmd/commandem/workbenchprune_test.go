package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func wbpruneGit(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@l",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@l"), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// wbpruneHome isolates the registry under a fresh HOME -- these tests must
// never see or mutate the real commandem state.
func wbpruneHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	return home
}

func wbpruneRepo(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	wbpruneGit(t, dir, nil, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, dir, nil, "add", "-A")
	wbpruneGit(t, dir, nil, "commit", "-q", "-m", "base")
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// backdateCommit rewrites dir's HEAD commit date in place (amend, same
// content) -- used on the BASE repo before any workbench branches off it, so
// an unmodified (landed) workbench still inherits an old HEAD timestamp.
func backdateCommit(t *testing.T, dir string, age time.Duration) {
	t.Helper()
	ts := time.Now().Add(-age).Format(time.RFC3339)
	cmd := exec.Command("git", "-C", dir, "commit", "--amend", "--no-edit", "--date="+ts)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@l",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@l",
		"GIT_AUTHOR_DATE="+ts, "GIT_COMMITTER_DATE="+ts)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit --amend: %v\n%s", err, out)
	}
}

func backdateDir(t *testing.T, dir string, age time.Duration) {
	t.Helper()
	old := time.Now().Add(-age)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
}

func wbpruneWorktree(repo, base, agent string) string {
	return filepath.Join(filepath.Dir(repo), "worktrees", base+"-"+agent)
}

// TestWorkbenchPruneDryRunSkipsUnsafeAndWritesNothing covers the full skip
// matrix in one fixture: dirty, unlanded, and recent workbenches are all
// reported as skipped (with a reason), only the idle+landed+clean one is
// eligible, and dry-run (no --apply) removes NOTHING -- every worktree and
// registry entry must survive.
func TestWorkbenchPruneDryRunSkipsUnsafeAndWritesNothing(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "alpha")
	backdateCommit(t, repo, 72*time.Hour)

	if code, out := execVerb(t, "workbench", "new", "idle", "alpha"); code != 0 {
		t.Fatalf("new idle: %d %s", code, out)
	}
	backdateDir(t, wbpruneWorktree(repo, "alpha", "idle"), 72*time.Hour)

	if code, out := execVerb(t, "workbench", "new", "dirty", "alpha"); code != 0 {
		t.Fatalf("new dirty: %d %s", code, out)
	}
	dirtyDir := wbpruneWorktree(repo, "alpha", "dirty")
	if err := os.WriteFile(filepath.Join(dirtyDir, "scratch.txt"), []byte("wip"), 0o644); err != nil {
		t.Fatal(err)
	}
	backdateDir(t, dirtyDir, 72*time.Hour)

	if code, out := execVerb(t, "workbench", "new", "unlanded", "alpha"); code != 0 {
		t.Fatalf("new unlanded: %d %s", code, out)
	}
	unlandedDir := wbpruneWorktree(repo, "alpha", "unlanded")
	if err := os.WriteFile(filepath.Join(unlandedDir, "feature.txt"), []byte("work"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, unlandedDir, nil, "add", "-A")
	wbpruneGit(t, unlandedDir, nil, "commit", "-q", "-m", "wip")
	backdateDir(t, unlandedDir, 72*time.Hour)

	if code, out := execVerb(t, "workbench", "new", "recent", "alpha"); code != 0 {
		t.Fatalf("new recent: %d %s", code, out)
	}
	// Deliberately NOT backdated: freshly created, so default --older-than
	// 48h must skip it as "recent".

	code, out := execVerb(t, "workbench", "prune", "alpha")
	if code != 0 {
		t.Fatalf("prune dry-run exited %d: %s", code, out)
	}
	if strings.Contains(out, "removed workbench") {
		t.Fatalf("dry-run must never report a removal:\n%s", out)
	}
	if !strings.Contains(out, "alpha-idle") {
		t.Fatalf("eligible workbench missing from dry-run report:\n%s", out)
	}
	if !strings.Contains(out, "Re-run with --apply") {
		t.Fatalf("dry-run must say how to actually remove:\n%s", out)
	}
	for _, want := range []string{"uncommitted changes", "not landed", "active within"} {
		if !strings.Contains(out, want) {
			t.Fatalf("dry-run report missing skip reason %q:\n%s", want, out)
		}
	}

	// Nothing was written: every worktree + registry entry still exists.
	for _, agent := range []string{"idle", "dirty", "unlanded", "recent"} {
		wt := wbpruneWorktree(repo, "alpha", agent)
		if _, err := os.Stat(wt); err != nil {
			t.Fatalf("dry-run removed %s's worktree: %v", agent, err)
		}
	}
	_, projects := execVerb(t, "projects", "--include-workbenches")
	for _, agent := range []string{"idle", "dirty", "unlanded", "recent"} {
		if !strings.Contains(projects, "alpha-"+agent) {
			t.Fatalf("dry-run removed %s's registry entry:\n%s", agent, projects)
		}
	}
}

// TestWorkbenchPruneAppliesOnlyEligible proves --apply removes exactly the
// eligible workbench and leaves an ineligible (unlanded) one completely
// untouched, in both the filesystem and the registry.
func TestWorkbenchPruneAppliesOnlyEligible(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "beta")
	backdateCommit(t, repo, 72*time.Hour)

	if code, out := execVerb(t, "workbench", "new", "idle", "beta"); code != 0 {
		t.Fatalf("new idle: %d %s", code, out)
	}
	idleDir := wbpruneWorktree(repo, "beta", "idle")
	backdateDir(t, idleDir, 72*time.Hour)

	if code, out := execVerb(t, "workbench", "new", "unlanded", "beta"); code != 0 {
		t.Fatalf("new unlanded: %d %s", code, out)
	}
	unlandedDir := wbpruneWorktree(repo, "beta", "unlanded")
	if err := os.WriteFile(filepath.Join(unlandedDir, "feature.txt"), []byte("work"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, unlandedDir, nil, "add", "-A")
	wbpruneGit(t, unlandedDir, nil, "commit", "-q", "-m", "wip")
	backdateDir(t, unlandedDir, 72*time.Hour)

	code, out := execVerb(t, "workbench", "prune", "beta", "--apply")
	if code != 0 {
		t.Fatalf("prune --apply exited %d: %s", code, out)
	}
	if !strings.Contains(out, "removed") {
		t.Fatalf("apply report does not mention removal:\n%s", out)
	}

	if _, err := os.Stat(idleDir); !os.IsNotExist(err) {
		t.Fatalf("eligible workbench was not removed (err=%v)", err)
	}
	if _, err := os.Stat(unlandedDir); err != nil {
		t.Fatalf("unlanded workbench was wrongly removed: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(unlandedDir, "feature.txt")); err != nil || string(b) != "work" {
		t.Fatalf("unlanded workbench's own commit content was disturbed: %v %q", err, b)
	}

	_, projects := execVerb(t, "projects", "--include-workbenches")
	if strings.Contains(projects, "beta-idle") {
		t.Fatalf("registry entry for removed workbench survived:\n%s", projects)
	}
	if !strings.Contains(projects, "beta-unlanded") {
		t.Fatalf("registry entry for kept workbench was removed:\n%s", projects)
	}
}

// TestWorkbenchPruneSkipsBusyWorkbench is the one integration test exercising
// the real `lsof`-backed busy check: an otherwise-eligible workbench must be
// skipped while a real process's cwd is inside it.
func TestWorkbenchPruneSkipsBusyWorkbench(t *testing.T) {
	if _, err := exec.LookPath("lsof"); err != nil {
		t.Skip("lsof not on PATH")
	}
	wbpruneHome(t)
	repo := wbpruneRepo(t, "gamma")
	backdateCommit(t, repo, 72*time.Hour)

	if code, out := execVerb(t, "workbench", "new", "codex", "gamma"); code != 0 {
		t.Fatalf("new codex: %d %s", code, out)
	}
	wt := wbpruneWorktree(repo, "gamma", "codex")
	backdateDir(t, wt, 72*time.Hour)

	resolved, err := filepath.EvalSymlinks(wt)
	if err != nil {
		t.Fatal(err)
	}
	proc := exec.Command("sleep", "5")
	proc.Dir = resolved
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = proc.Process.Kill(); _ = proc.Wait() }()

	deadline := time.Now().Add(4 * time.Second)
	var out string
	for {
		var code int
		code, out = execVerb(t, "workbench", "prune", "gamma", "--json")
		if code != 0 {
			t.Fatalf("prune --json exited %d: %s", code, out)
		}
		if strings.Contains(out, "cwd of a running process") {
			return // pass
		}
		if time.Now().After(deadline) {
			t.Fatalf("busy workbench never reported as busy:\n%s", out)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// TestWorkbenchLandRmRemovesAfterLand proves `land --rm` lands the work AND
// removes the workbench through the safe path in one call.
func TestWorkbenchLandRmRemovesAfterLand(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "delta")
	if code, out := execVerb(t, "workbench", "new", "codex", "delta"); code != 0 {
		t.Fatalf("new codex: %d %s", code, out)
	}
	wt := wbpruneWorktree(repo, "delta", "codex")
	if err := os.WriteFile(filepath.Join(wt, "feature.txt"), []byte("work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, wt, nil, "add", "-A")
	wbpruneGit(t, wt, nil, "commit", "-q", "-m", "agent work")

	code, out := execVerb(t, "workbench", "land", "codex", "delta", "--rm")
	if code != 0 {
		t.Fatalf("land --rm exited %d: %s", code, out)
	}
	if !strings.Contains(out, "landed 1 commit") {
		t.Fatalf("land --rm did not report the land:\n%s", out)
	}
	if !strings.Contains(out, "removed workbench") {
		t.Fatalf("land --rm did not report the removal:\n%s", out)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("workbench dir survived land --rm (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "feature.txt")); err != nil {
		t.Fatalf("landed work missing from trunk: %v", err)
	}
	_, projects := execVerb(t, "projects", "--include-workbenches")
	if strings.Contains(projects, "delta-codex") {
		t.Fatalf("registry entry survived land --rm:\n%s", projects)
	}
}

// TestWorkbenchLandRmRefusesWhenDirty proves --rm never bypasses the
// existing dirty-land refusal: the workbench, its uncommitted file, and its
// registry entry must all survive untouched.
func TestWorkbenchLandRmRefusesWhenDirty(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "epsilon")
	if code, out := execVerb(t, "workbench", "new", "codex", "epsilon"); code != 0 {
		t.Fatalf("new codex: %d %s", code, out)
	}
	wt := wbpruneWorktree(repo, "epsilon", "codex")
	if err := os.WriteFile(filepath.Join(wt, "scratch.txt"), []byte("uncommitted\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out := execVerb(t, "workbench", "land", "codex", "epsilon", "--rm")
	if code == 0 {
		t.Fatal("land --rm must refuse a dirty workbench, not silently remove it")
	}
	if !strings.Contains(out, "never stashes") {
		t.Fatalf("refusal must explain why: %s", out)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("workbench must survive a refused land --rm: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(wt, "scratch.txt")); err != nil || string(b) != "uncommitted\n" {
		t.Fatalf("refused land --rm disturbed the agent's work: %v %q", err, b)
	}
	_, projects := execVerb(t, "projects", "--include-workbenches")
	if !strings.Contains(projects, "epsilon-codex") {
		t.Fatalf("registry entry vanished on a refused land --rm:\n%s", projects)
	}
}

// TestDoctorReportsIdleWorkbenches proves doctor's new health signal: an
// idle, eligible workbench shows up in BOTH --json and the text report,
// naming `workbench prune` as the fix, and doctor also leaves a usage cache
// behind for `status`'s banner to read.
func TestDoctorReportsIdleWorkbenches(t *testing.T) {
	home := wbpruneHome(t)
	repo := wbpruneRepo(t, "zeta")
	backdateCommit(t, repo, 72*time.Hour)
	if code, out := execVerb(t, "workbench", "new", "codex", "zeta"); code != 0 {
		t.Fatalf("new codex: %d %s", code, out)
	}
	backdateDir(t, wbpruneWorktree(repo, "zeta", "codex"), 72*time.Hour)

	_, jsonOut := execVerb(t, "doctor", "--json")
	if !strings.Contains(jsonOut, `"idle_workbenches"`) {
		t.Fatalf("doctor --json missing idle_workbenches: %s", jsonOut)
	}
	if !strings.Contains(jsonOut, `"count": 1`) {
		t.Fatalf("doctor --json did not count the idle workbench: %s", jsonOut)
	}

	_, textOut := execVerb(t, "doctor")
	if !strings.Contains(textOut, "workbench prune") {
		t.Fatalf("doctor text output does not name the fix: %s", textOut)
	}

	// The cache doctor just wrote is readable, and clears the banner
	// threshold check path (not asserting the banner text itself here --
	// that's workbenchIdleBannerLine's own unit test). With COMMANDEM_HOME
	// set explicitly (as wbpruneHome does), support.Dir() returns it
	// VERBATIM -- no nested "Library/Application Support/commandem" -- so
	// the cache sits directly under home.
	cachePath := filepath.Join(home, "workbench_usage_cache.json")
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("doctor did not write the usage cache: %v", err)
	}
}

// TestWorkbenchIdleBannerLine pins the pure decision behind the `status`
// banner: silent below the GB threshold or with zero idle workbenches, a
// one-line nudge naming `workbench prune` once it's crossed.
func TestWorkbenchIdleBannerLine(t *testing.T) {
	below := workbenchUsageSummary{IdleCount: 3, IdleBytes: 10 * 1024 * 1024 * 1024}
	if got := workbenchIdleBannerLine(below); got != "" {
		t.Fatalf("below threshold must be silent, got %q", got)
	}
	zero := workbenchUsageSummary{IdleCount: 0, IdleBytes: 200 * 1024 * 1024 * 1024}
	if got := workbenchIdleBannerLine(zero); got != "" {
		t.Fatalf("zero idle workbenches must be silent regardless of bytes, got %q", got)
	}
	over := workbenchUsageSummary{IdleCount: 65, IdleBytes: 117 * 1024 * 1024 * 1024}
	got := workbenchIdleBannerLine(over)
	if got == "" {
		t.Fatal("over threshold must produce a banner")
	}
	if !strings.Contains(got, "65") || !strings.Contains(got, "workbench prune") {
		t.Fatalf("banner must name the count and the fix: %q", got)
	}
}

// TestWorkbenchUsageCacheRoundTrip covers the read/write contract status and
// doctor share: a fresh write reads back, and a write older than
// workbenchUsageCacheMaxAge reads as absent (status must never show a stale
// number without saying so -- showing nothing is the honest choice here).
func TestWorkbenchUsageCacheRoundTrip(t *testing.T) {
	wbpruneHome(t)
	if _, ok := readWorkbenchUsageCache(); ok {
		t.Fatal("no cache written yet; must read as absent")
	}
	fresh := workbenchUsageSummary{ComputedAt: time.Now(), Checked: 4, IdleCount: 2, IdleBytes: 1024}
	if err := writeWorkbenchUsageCache(fresh); err != nil {
		t.Fatal(err)
	}
	got, ok := readWorkbenchUsageCache()
	if !ok || got.IdleCount != 2 || got.IdleBytes != 1024 {
		t.Fatalf("round trip = %+v, ok=%v", got, ok)
	}

	stale := workbenchUsageSummary{ComputedAt: time.Now().Add(-3 * time.Hour), IdleCount: 9, IdleBytes: 999}
	if err := writeWorkbenchUsageCache(stale); err != nil {
		t.Fatal(err)
	}
	if _, ok := readWorkbenchUsageCache(); ok {
		t.Fatal("a cache older than workbenchUsageCacheMaxAge must read as absent, not stale-but-returned")
	}
}
