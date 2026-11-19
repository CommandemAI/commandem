package handoff

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
)

// run shells out and fails the test on error -- the fixture git helper.
func run(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}

// mkGitProject creates a real git repo at a fresh working dir with n commits,
// writes a commandem.toml manifest with the given missions body, and
// registers it. Returns the working dir.
func mkGitProject(t *testing.T, name, missionsBody string, commits int) string {
	t.Helper()
	wd := t.TempDir()
	run(t, wd, "git", "init", "-q", "-b", "main")
	run(t, wd, "git", "config", "commit.gpgsign", "false")
	for i := 0; i < commits; i++ {
		f := filepath.Join(wd, "file.txt")
		if err := os.WriteFile(f, []byte(strings.Repeat("x", i+1)), 0o644); err != nil {
			t.Fatal(err)
		}
		run(t, wd, "git", "add", "file.txt")
		run(t, wd, "git", "commit", "-q", "-m", "commit "+string(rune('A'+i)))
	}

	body := "name = " + quoted(name) + "\nworking_dir = " + quoted(wd) + "\n\n" + missionsBody
	if err := os.WriteFile(filepath.Join(wd, registry.ManifestName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}
	return wd
}

func quoted(s string) string { return `"` + s + `"` }

// --- RED/GREEN #1: a fixture project with known state produces exactly the
// expected briefing fields. ------------------------------------------------

func TestBuild_FullFixtureProducesExactFields(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fixed := time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	oldNow := now
	now = func() time.Time { return fixed }
	defer func() { now = oldNow }()

	missions := "" +
		"[[mission]]\n" +
		"title = \"Done thing\"\n" +
		"status = \"done\"\n\n" +
		"[[mission]]\n" +
		"title = \"Ship the feature\"\n" +
		"status = \"now\"\n\n" +
		"[[mission.task]]\n" +
		"title = \"write tests\"\n\n" +
		"[[mission.task]]\n" +
		"title = \"update docs\"\n" +
		"done = true\n\n" +
		"[[mission]]\n" +
		"title = \"Next up\"\n" +
		"status = \"next\"\n\n" +
		"[[mission.task]]\n" +
		"title = \"plan the rollout\"\n"

	wd := mkGitProject(t, "Origin", missions, 3)
	// An uncommitted change, so the diffstat section is non-empty.
	if err := os.WriteFile(filepath.Join(wd, "file.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Seed a check report: one passing, one failing.
	store, err := checks.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("Origin", &checks.Report{
		ProjectName: "Origin",
		Results: []checks.Result{
			{Name: "build", OK: true},
			{Name: "lint", OK: false, Msg: "3 issues"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Seed a memory lesson for the project.
	if _, err := memory.Add(memory.Entry{Project: "Origin", Kind: "lesson", Text: "Always run the linter first."}); err != nil {
		t.Fatal(err)
	}

	// Seed a receipt.
	if err := agents.AppendReceipt(agents.Receipt{
		Project: "Origin", Kind: "autopilot", Reason: "done", Task: "earlier task",
		Turns: 4, CostUSD: 1.23, FinishedAt: fixed.Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	b := Build(Input{Origin: "Origin", Target: "Target", Task: "Fix the thing", Type: TypeInvestigate, Note: "be careful"})

	if b.SchemaVersion != SchemaVersion {
		t.Errorf("SchemaVersion = %d, want %d", b.SchemaVersion, SchemaVersion)
	}
	if b.Goal != "Fix the thing" || b.Type != TypeInvestigate || b.Origin != "Origin" || b.Target != "Target" || b.Context != "be careful" {
		t.Errorf("header fields = %+v", b)
	}
	if b.GeneratedAt != fixed.Format(time.RFC3339) {
		t.Errorf("GeneratedAt = %q, want %q", b.GeneratedAt, fixed.Format(time.RFC3339))
	}

	if b.CurrentState.Status != StatusOK || b.CurrentState.Mission != "Ship the feature" {
		t.Errorf("CurrentState = %+v, want OK/Ship the feature", b.CurrentState)
	}

	if b.RecentCommits.Status != StatusOK {
		t.Fatalf("RecentCommits.Status = %q, want ok: %+v", b.RecentCommits.Status, b.RecentCommits)
	}
	if len(b.RecentCommits.Commits) != 3 {
		t.Errorf("RecentCommits.Commits = %d, want 3: %+v", len(b.RecentCommits.Commits), b.RecentCommits.Commits)
	}
	if b.RecentCommits.Commits[0].Subject != "commit C" {
		t.Errorf("newest commit subject = %q, want %q", b.RecentCommits.Commits[0].Subject, "commit C")
	}
	if b.RecentCommits.DiffStat == "" || !strings.Contains(b.RecentCommits.DiffStat, "file.txt") {
		t.Errorf("DiffStat = %q, want it to name file.txt", b.RecentCommits.DiffStat)
	}

	if b.OpenTasks.Status != StatusOK {
		t.Fatalf("OpenTasks.Status = %q, want ok: %+v", b.OpenTasks.Status, b.OpenTasks)
	}
	wantTasks := map[string]bool{"write tests": false, "plan the rollout": false}
	for _, tk := range b.OpenTasks.Tasks {
		if _, ok := wantTasks[tk.Task]; !ok {
			t.Errorf("unexpected open task %+v", tk)
			continue
		}
		wantTasks[tk.Task] = true
	}
	for title, seen := range wantTasks {
		if !seen {
			t.Errorf("expected open task %q missing: %+v", title, b.OpenTasks.Tasks)
		}
	}
	for _, tk := range b.OpenTasks.Tasks {
		if tk.Task == "update docs" {
			t.Errorf("done task leaked into open tasks: %+v", b.OpenTasks.Tasks)
		}
	}

	if b.FailingChecks.Status != StatusOK {
		t.Fatalf("FailingChecks.Status = %q, want ok: %+v", b.FailingChecks.Status, b.FailingChecks)
	}
	if len(b.FailingChecks.Checks) != 1 || b.FailingChecks.Checks[0].Name != "lint" {
		t.Errorf("FailingChecks.Checks = %+v, want exactly [lint]", b.FailingChecks.Checks)
	}

	if b.MemoryLessons.Status != StatusOK || len(b.MemoryLessons.Lessons) != 1 ||
		!strings.Contains(b.MemoryLessons.Lessons[0], "Always run the linter first.") {
		t.Errorf("MemoryLessons = %+v", b.MemoryLessons)
	}

	if b.LastReceipt.Status != StatusOK || b.LastReceipt.Receipt == nil {
		t.Fatalf("LastReceipt = %+v", b.LastReceipt)
	}
	if b.LastReceipt.Receipt.Kind != "autopilot" || b.LastReceipt.Receipt.Reason != "done" || b.LastReceipt.Receipt.Turns != 4 {
		t.Errorf("LastReceipt.Receipt = %+v", b.LastReceipt.Receipt)
	}
}

// --- RED/GREEN #2: a missing source degrades to an explicit "unknown"
// status, never a fabricated value. -----------------------------------------

func TestBuild_NoOriginDegradesToUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	b := Build(Input{Origin: "", Target: "Target", Task: "do a thing"})
	for name, status := range map[string]Status{
		"CurrentState":  b.CurrentState.Status,
		"RecentCommits": b.RecentCommits.Status,
		"OpenTasks":     b.OpenTasks.Status,
		"FailingChecks": b.FailingChecks.Status,
		"MemoryLessons": b.MemoryLessons.Status,
		"LastReceipt":   b.LastReceipt.Status,
	} {
		if status != StatusUnknown {
			t.Errorf("%s.Status = %q, want %q (no origin project to inspect)", name, status, StatusUnknown)
		}
	}
}

func TestBuild_UnregisteredOriginDegradesToUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	b := Build(Input{Origin: "GhostProject", Target: "Target", Task: "do a thing"})
	if b.CurrentState.Status != StatusUnknown || b.FailingChecks.Status != StatusUnknown {
		t.Errorf("unregistered origin: CurrentState=%q FailingChecks=%q, want unknown",
			b.CurrentState.Status, b.FailingChecks.Status)
	}
}

// The sharpest case the directive names: checks that were simply never run
// must NEVER render as "no failing checks" (which reads as a passing build).
func TestBuild_NeverRunChecksAreUnknownNotFabricatedPass(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wd := mkGitProject(t, "NoChecksYet", "", 1)
	_ = wd

	b := Build(Input{Origin: "NoChecksYet", Target: "Target", Task: "do a thing"})
	if b.FailingChecks.Status != StatusUnknown {
		t.Fatalf("FailingChecks.Status = %q, want %q (checks never ran)", b.FailingChecks.Status, StatusUnknown)
	}
	if len(b.FailingChecks.Checks) != 0 {
		t.Errorf("FailingChecks.Checks = %+v, want none when status is unknown", b.FailingChecks.Checks)
	}
}

// A project with no roadmap manifest at all has a KNOWN state (no roadmap),
// not an unknown one -- distinct from the "origin not found" case above.
func TestBuild_NoManifestIsKnownEmptyNotUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wd := t.TempDir()
	run(t, wd, "git", "init", "-q", "-b", "main")
	if _, err := registry.Register(registry.ProjectConfig{Name: "NoManifest", WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}

	b := Build(Input{Origin: "NoManifest", Target: "Target", Task: "do a thing"})
	if b.CurrentState.Status != StatusEmpty {
		t.Errorf("CurrentState.Status = %q, want %q (no roadmap is a known fact)", b.CurrentState.Status, StatusEmpty)
	}
	if b.OpenTasks.Status != StatusEmpty {
		t.Errorf("OpenTasks.Status = %q, want %q", b.OpenTasks.Status, StatusEmpty)
	}
}

// A registered project that isn't a git repository: commits are genuinely
// unknown (we cannot say "zero commits" for a repo that doesn't exist).
func TestBuild_NonGitRepoCommitsAreUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	wd := t.TempDir() // no `git init`
	if _, err := registry.Register(registry.ProjectConfig{Name: "NotAGitRepo", WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}
	b := Build(Input{Origin: "NotAGitRepo", Target: "Target", Task: "do a thing"})
	if b.RecentCommits.Status != StatusUnknown {
		t.Errorf("RecentCommits.Status = %q, want %q", b.RecentCommits.Status, StatusUnknown)
	}
	if len(b.RecentCommits.Commits) != 0 || b.RecentCommits.DiffStat != "" {
		t.Errorf("RecentCommits data leaked despite unknown status: %+v", b.RecentCommits)
	}
}

// Zero prior receipts / zero memory lessons are KNOWN-empty facts (the
// sources were queried and genuinely have nothing), not unknown.
func TestBuild_NoPriorReceiptsOrLessonsAreKnownEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mkGitProject(t, "Quiet", "", 1)

	b := Build(Input{Origin: "Quiet", Target: "Target", Task: "do a thing"})
	if b.LastReceipt.Status != StatusEmpty {
		t.Errorf("LastReceipt.Status = %q, want %q", b.LastReceipt.Status, StatusEmpty)
	}
	if b.MemoryLessons.Status != StatusEmpty {
		t.Errorf("MemoryLessons.Status = %q, want %q", b.MemoryLessons.Status, StatusEmpty)
	}
}

func TestValidType(t *testing.T) {
	for _, ok := range []string{"", TypeInvestigate, TypeFix, TypeRefactor, TypeBuild} {
		if !ValidType(ok) {
			t.Errorf("ValidType(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{"bogus", "Investigate", " investigate"} {
		if ValidType(bad) {
			t.Errorf("ValidType(%q) = true, want false", bad)
		}
	}
}

func TestRender_IncludesEnvelopeAndConstraint(t *testing.T) {
	b := Build(Input{Origin: "", Target: "Target", Task: "look into the flaky test", Type: TypeInvestigate})
	rendered := EnvelopePreamble + Render(b)

	for _, want := range []string{
		"REFERENCE: auto-populated handoff briefing",
		"## Goal",
		"look into the flaky test",
		"## Current state",
		"## Recent commits / relevant files",
		"## Open tasks",
		"## Failing checks",
		"## Relevant lessons",
		"## Last receipt",
		"## Constraints",
		"Investigate-only: do not edit files",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered briefing missing %q:\n%s", want, rendered)
		}
	}
}

func TestRender_NoTypeOmitsConstraints(t *testing.T) {
	b := Build(Input{Origin: "", Target: "Target", Task: "do a thing"})
	rendered := Render(b)
	if strings.Contains(rendered, "## Constraints") {
		t.Errorf("rendered briefing has a Constraints section with no --type:\n%s", rendered)
	}
}
