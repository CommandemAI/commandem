package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const phasesFixture = `name = "demo"
working_dir = "~/Code/demo"
check_command = "go test ./..."

# a user comment that must survive
[attention]
stale_branch_days = 30
`

func writePhasesFixture(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(phasesFixture), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestWritePhasesRoundTrip: phases written by WritePhases read back identically
// via LoadManifest, and the user's prose is preserved.
func TestWritePhasesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writePhasesFixture(t, dir)

	phases := []Phase{
		{Title: "Ship it", Status: "now", Note: "the thing"},
		{Title: "Later work", Status: "later"},
	}
	if err := WritePhases(dir, phases); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Phases) != 2 ||
		cfg.Phases[0].Title != "Ship it" || cfg.Phases[0].Status != "now" || cfg.Phases[0].Note != "the thing" ||
		cfg.Phases[1].Title != "Later work" || cfg.Phases[1].Status != "later" {
		t.Fatalf("phases round-trip wrong: %+v", cfg.Phases)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	for _, want := range []string{`name = "demo"`, "go test ./...", "a user comment", "stale_branch_days = 30"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("prose lost: %q missing after WritePhases", want)
		}
	}
}

// TestWriteRoadmapRoundTrip: a roadmap (milestones + phase links) round-trips
// through WriteRoadmap/LoadManifest, and prose survives.
func TestWriteRoadmapRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writePhasesFixture(t, dir)

	r := Roadmap{
		Milestones: []Milestone{
			{Title: "Ship publicly", Why: "reach real users", Status: "now", Due: "2026-09-01"},
			{Title: "Prove the moat", Status: "next"},
		},
		Phases: []Phase{
			{Title: "Docs pass", Status: "now", Milestone: "Ship publicly"},
			{Title: "Fleet demo", Status: "next", Milestone: "Prove the moat"},
			{Title: "Loose end", Status: "later"}, // unaligned
		},
	}
	if err := WriteRoadmap(dir, r); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Milestones) != 2 || cfg.Milestones[0].Title != "Ship publicly" ||
		cfg.Milestones[0].Why != "reach real users" || cfg.Milestones[0].Due != "2026-09-01" {
		t.Errorf("milestones round-trip wrong: %+v", cfg.Milestones)
	}
	if len(cfg.Phases) != 3 || cfg.Phases[0].Milestone != "Ship publicly" ||
		cfg.Phases[2].Milestone != "" {
		t.Errorf("phase links round-trip wrong: %+v", cfg.Phases)
	}

	// WritePhases (phase-only edit) must PRESERVE the milestones.
	kept := cfg.Phases
	kept[0].Status = "done"
	if err := WritePhases(dir, kept); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg2.Milestones) != 2 {
		t.Errorf("WritePhases wiped milestones: ms=%d", len(cfg2.Milestones))
	}
	if cfg2.Phases[0].Status != "done" {
		t.Errorf("WritePhases didn't apply phase edit: %+v", cfg2.Phases[0])
	}

	raw, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if !strings.Contains(string(raw), "a user comment") {
		t.Errorf("prose lost after roadmap write")
	}
	// Exactly one managed block (no duplication across the two writes).
	if n := strings.Count(string(raw), phaseBlockStart); n != 1 {
		t.Errorf("expected exactly 1 managed block, got %d", n)
	}
}

// TestWritePhasesMigratesLegacyBlock reproduces the rename-migration bug: a
// manifest carrying the OLD "polaris roadmap" managed block must be MIGRATED
// (the legacy block stripped + rewritten with the commandem marker) on the next
// write -- NOT left in place while a fresh commandem block is appended, which
// made LoadManifest read [[phase]] from BOTH blocks and grow the roadmap on
// every edit (observed 36 -> 258).
func TestWritePhasesMigratesLegacyBlock(t *testing.T) {
	dir := t.TempDir()
	legacyStart := "# >>> polaris roadmap (managed: edit phases in the Polaris app or `polaris roadmap`) >>>"
	fixture := "name = \"demo\"\nworking_dir = \"~/Code/demo\"\n\n" +
		legacyStart + "\n" +
		"[[phase]]\ntitle = \"Old A\"\nstatus = \"done\"\n\n" +
		"[[phase]]\ntitle = \"Old B\"\nstatus = \"now\"\n" +
		legacyPhaseBlockEnd + "\n"
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	// The legacy block reads back as 2 phases.
	cfg, err := LoadManifest(dir)
	if err != nil || len(cfg.Phases) != 2 {
		t.Fatalf("legacy load: err=%v phases=%+v", err, cfg.Phases)
	}
	// Simulate `roadmap --add`: read, append one, write back.
	if err := WritePhases(dir, append(cfg.Phases, Phase{Title: "New C", Status: "next"})); err != nil {
		t.Fatal(err)
	}
	s, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if n := strings.Count(string(s), legacyPhaseBlockStartPrefix); n != 0 {
		t.Errorf("legacy marker not migrated: %d still present", n)
	}
	if n := strings.Count(string(s), phaseBlockStart); n != 1 {
		t.Errorf("expected exactly 1 commandem block, got %d", n)
	}
	if n := strings.Count(string(s), "[[phase]]"); n != 3 {
		t.Errorf("expected 3 [[phase]] after migration, got %d (duplication!)\n%s", n, s)
	}
	// The bug's signature: LoadManifest would read 2(legacy)+3(new)=5 if unfixed.
	cfg2, _ := LoadManifest(dir)
	if len(cfg2.Phases) != 3 {
		t.Fatalf("post-migration load = %d phases, want 3 (duplication bug)", len(cfg2.Phases))
	}
	// Idempotent: a second add stays clean, no re-duplication.
	if err := WritePhases(dir, append(cfg2.Phases, Phase{Title: "D", Status: "later"})); err != nil {
		t.Fatal(err)
	}
	if cfg3, _ := LoadManifest(dir); len(cfg3.Phases) != 4 {
		t.Fatalf("second add = %d phases, want 4", len(cfg3.Phases))
	}
}

// TestWritePhasesReplaceNotDuplicate: a second write REPLACES the block, never
// stacks a second one (else LoadManifest would read phases twice).
func TestWritePhasesReplaceNotDuplicate(t *testing.T) {
	dir := t.TempDir()
	writePhasesFixture(t, dir)
	if err := WritePhases(dir, []Phase{{Title: "v1", Status: "now"}}); err != nil {
		t.Fatal(err)
	}
	if err := WritePhases(dir, []Phase{{Title: "v2", Status: "next"}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if n := strings.Count(string(raw), phaseBlockStart); n != 1 {
		t.Fatalf("expected exactly 1 managed block, got %d\n%s", n, raw)
	}
	cfg, _ := LoadManifest(dir)
	if len(cfg.Phases) != 1 || cfg.Phases[0].Title != "v2" {
		t.Fatalf("expected only v2, got %+v", cfg.Phases)
	}
}

// TestWritePhasesEmptyIsByteClean: add phases then clear them, and the manifest
// returns to its original bytes (the invariant behind `commandem roadmap --rm`).
func TestWritePhasesEmptyIsByteClean(t *testing.T) {
	dir := t.TempDir()
	writePhasesFixture(t, dir)
	orig, _ := os.ReadFile(filepath.Join(dir, ManifestName))

	if err := WritePhases(dir, []Phase{{Title: "temp", Status: "now"}}); err != nil {
		t.Fatal(err)
	}
	if err := WritePhases(dir, nil); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if strings.TrimRight(string(after), "\n") != strings.TrimRight(string(orig), "\n") {
		t.Fatalf("add+remove not byte-clean:\norig:\n%q\nafter:\n%q", orig, after)
	}
}

func TestStripManagedBlock(t *testing.T) {
	body := "name = \"x\"\n"
	withBlock := body + "\n" + phaseBlockStart + "\n[[phase]]\n" + phaseBlockEnd + "\n"
	if got := stripManagedBlock(withBlock); strings.TrimRight(got, "\n") != strings.TrimRight(body, "\n") {
		t.Errorf("strip didn't restore body: %q", got)
	}
	if got := stripManagedBlock(body); got != body {
		t.Errorf("strip changed block-less text: %q", got)
	}
	// Malformed (start present, end missing) -> left untouched.
	mal := body + phaseBlockStart + "\n[[phase]]\n"
	if got := stripManagedBlock(mal); got != mal {
		t.Errorf("strip touched a malformed block: %q", got)
	}
}

func TestPhaseStatusRank(t *testing.T) {
	// Workflow display order: now < next < later < done; unknown sorts last.
	order := []string{"now", "next", "later", "done"}
	for i := 1; i < len(order); i++ {
		if PhaseStatusRank(order[i-1]) >= PhaseStatusRank(order[i]) {
			t.Errorf("%s should rank before %s", order[i-1], order[i])
		}
	}
	if PhaseStatusRank("bogus") <= PhaseStatusRank("done") {
		t.Errorf("unknown status should sort last, got rank %d", PhaseStatusRank("bogus"))
	}
}
