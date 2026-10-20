package brief

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func writeProjectDir(t *testing.T) string {
	t.Helper()
	// Freshness and apply stability do not require Git. A bare .git directory
	// is an unverifiable repository, so use an ordinary project folder.
	return t.TempDir()
}

// TestOutOfDateProjectsDetectsMissingBlock: a project with no CLAUDE.md at
// all is out of date (ActionCreate).
func TestOutOfDateProjectsDetectsMissingBlock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := writeProjectDir(t)
	cfgs := []registry.ProjectConfig{{Name: "proj", WorkingDir: dir}}

	statuses, err := OutOfDateProjects(cfgs, "Some directive text.", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 1 || statuses[0].Project != "proj" || !statuses[0].OutOfDate {
		t.Fatalf("OutOfDateProjects() = %+v, want one out-of-date \"proj\"", statuses)
	}
}

// TestOutOfDateProjectsCleanAfterApply: once ApplyProject has written the
// composed block, a repeat OutOfDateProjects call against the SAME
// directives text must report the project as up to date -- the exact
// stability property the "brief keeps reporting changed right after an
// apply" bug violated.
func TestOutOfDateProjectsCleanAfterApply(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := writeProjectDir(t)
	cfg := registry.ProjectConfig{Name: "proj", WorkingDir: dir}
	directives := "Some directive text."

	if _, err := ApplyProject(cfg, directives, "", false); err != nil {
		t.Fatalf("ApplyProject: %v", err)
	}

	statuses, err := OutOfDateProjects([]registry.ProjectConfig{cfg}, directives, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 0 {
		t.Fatalf("OutOfDateProjects() after apply = %+v, want none (stable, same directives)", statuses)
	}
}

// TestOutOfDateProjectsSkipsWorkbenches: a synthetic workbench registry
// entry must never be reported, mirroring cmdBrief's fleet-sweep skip (a
// workbench inherits its instruction files from trunk; treating it as
// independently out of date would dirty an isolated worktree).
func TestOutOfDateProjectsSkipsWorkbenches(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := writeProjectDir(t)
	cfg := registry.ProjectConfig{Name: "wb", WorkingDir: dir, Tags: []string{"agent-worktree"}}

	statuses, err := OutOfDateProjects([]registry.ProjectConfig{cfg}, "directives", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 0 {
		t.Fatalf("OutOfDateProjects() = %+v, want none (workbench must be skipped)", statuses)
	}
}

// TestContentHashStableAndSensitive: the same directives+modules hash the
// same every time (so an unrelated tick never re-notifies/re-applies), and
// a changed directives string changes the hash (so a real edit IS detected).
func TestContentHashStableAndSensitive(t *testing.T) {
	mc := LoadModuleConfig()
	a := ContentHash("directive A", mc)
	b := ContentHash("directive A", mc)
	if a != b {
		t.Fatalf("ContentHash not stable: %s != %s", a, b)
	}
	c := ContentHash("directive B", mc)
	if a == c {
		t.Fatal("ContentHash did not change for different directives text")
	}
}

// TestApplyProjectSkipsConflictedMarkers: ApplyProject must never clobber a
// hand-edited marker conflict (ActionSkip) -- it writes 0 files and
// returns no error (the caller should have already flagged it via
// OutOfDateProjects' Conflicted field; a silent no-op here is the correct,
// safe behavior for an unattended "auto" apply).
func TestApplyProjectSkipsConflictedMarkers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := writeProjectDir(t)
	path := filepath.Join(dir, "CLAUDE.md")
	// A lone end marker with no start marker is the ambiguous case Merge
	// reports as ActionSkip (see internal/brief/brief.go's Merge doc
	// comment: sc != 1 with ec == 1 refuses surgery).
	fixture := "hand-edited\n" + EndMarker + "\n"
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := registry.ProjectConfig{Name: "proj", WorkingDir: dir}

	n, err := ApplyProject(cfg, "directive text", "", false)
	if err != nil {
		t.Fatalf("ApplyProject: %v", err)
	}
	if n != 0 {
		t.Fatalf("ApplyProject() wrote %d files, want 0 (conflicted markers must not be touched)", n)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != fixture {
		t.Fatal("ApplyProject modified a conflicted file")
	}

	statuses, err := OutOfDateProjects([]registry.ProjectConfig{cfg}, "directive text", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 1 || !statuses[0].Conflicted || statuses[0].OutOfDate {
		t.Fatalf("OutOfDateProjects() = %+v, want exactly one Conflicted (not OutOfDate) entry", statuses)
	}
}
