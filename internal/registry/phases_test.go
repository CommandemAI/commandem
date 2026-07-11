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
