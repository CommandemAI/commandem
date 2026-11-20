package registry

import (
	"bytes"
	"github.com/BurntSushi/toml"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const missionsFixture = `name = "demo"
working_dir = "~/Code/demo"
check_command = "go test ./..."

# a user comment that must survive
[attention]
stale_branch_days = 30
`

func writeMissionsFixture(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(missionsFixture), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestMissionCommentsRoundTrip: a mission's comment THREAD survives a
// WriteMissions/LoadManifest round-trip (the [[mission.comment]] sub-tables),
// including on a DONE mission -- the point of the feature.
func TestMissionCommentsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)

	missions := []Mission{
		{Title: "Shipped thing", Status: "done", Comments: []MissionComment{
			{Text: "worked great", At: "2026-08-25T00:00:00Z"},
			{Text: "one regression, fixed", At: "2026-08-25T01:00:00Z"},
		}},
		{Title: "Open thing", Status: "now"},
	}
	if err := WriteMissions(dir, missions); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions) != 2 || len(cfg.Missions[0].Comments) != 2 ||
		cfg.Missions[0].Comments[0].Text != "worked great" ||
		cfg.Missions[0].Comments[1].Text != "one regression, fixed" ||
		cfg.Missions[0].Comments[0].At != "2026-08-25T00:00:00Z" {
		t.Fatalf("comment thread round-trip wrong: %+v", cfg.Missions[0].Comments)
	}
	if len(cfg.Missions[1].Comments) != 0 {
		t.Errorf("a phase with no comments must round-trip empty, got %+v", cfg.Missions[1].Comments)
	}
}

// TestLockRoadmapSerializesReadModifyWrite reproduces the failure class from
// mission 542: two writers that load the same manifest snapshot and later
// replace it can silently lose one edit even though both atomic writes
// succeed. Holding LockRoadmap across load+mutate+write makes both comments
// survive.
func TestLockRoadmapSerializesReadModifyWrite(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	if err := WriteMissions(dir, []Mission{{Title: "Target", Status: "now", Note: "keep me"}}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	for _, text := range []string{"writer-a", "writer-b"} {
		text := text
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := LockRoadmap(dir)
			if err != nil {
				errCh <- err
				return
			}
			defer release()
			cfg, err := LoadManifest(dir)
			if err != nil {
				errCh <- err
				return
			}
			cfg.Missions[0].Comments = append(cfg.Missions[0].Comments, MissionComment{Text: text})
			time.Sleep(10 * time.Millisecond) // widen the stale-snapshot window
			if err := WriteRoadmap(dir, Roadmap{Campaigns: cfg.Campaigns, Missions: cfg.Missions}); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Missions[0].Note != "keep me" {
		t.Fatalf("unrelated note lost: %q", cfg.Missions[0].Note)
	}
	got := map[string]bool{}
	for _, comment := range cfg.Missions[0].Comments {
		got[comment.Text] = true
	}
	if !got["writer-a"] || !got["writer-b"] {
		t.Fatalf("concurrent roadmap update lost: comments=%+v", cfg.Missions[0].Comments)
	}
}

// TestWriteMissionsRoundTrip: missions written by WriteMissions read back identically
// via LoadManifest, and the user's prose is preserved.
func TestWriteMissionsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)

	missions := []Mission{
		{Title: "Ship it", Status: "now", Note: "the thing"},
		{Title: "Later work", Status: "later"},
	}
	if err := WriteMissions(dir, missions); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions) != 2 ||
		cfg.Missions[0].Title != "Ship it" || cfg.Missions[0].Status != "now" || cfg.Missions[0].Note != "the thing" ||
		cfg.Missions[1].Title != "Later work" || cfg.Missions[1].Status != "later" {
		t.Fatalf("missions round-trip wrong: %+v", cfg.Missions)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	for _, want := range []string{`name = "demo"`, "go test ./...", "a user comment", "stale_branch_days = 30"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("prose lost: %q missing after WriteMissions", want)
		}
	}
}

func TestMissionPlanningFieldsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	priority := 2
	want := Mission{
		Title: "Release", Status: "now", Priority: &priority, Estimate: "M",
		PlannedStart: "2026-09-25", PlannedEnd: "2026-10-02",
		DependsOn: []string{"API@m-01234567", "App@m-89abcdef"},
	}
	if err := WriteMissions(dir, []Mission{want}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions) != 1 {
		t.Fatalf("missions = %+v", cfg.Missions)
	}
	got := cfg.Missions[0]
	if got.Priority == nil || *got.Priority != priority || got.Estimate != want.Estimate ||
		got.PlannedStart != want.PlannedStart || got.PlannedEnd != want.PlannedEnd ||
		!reflect.DeepEqual(got.DependsOn, want.DependsOn) {
		t.Fatalf("planning fields did not round-trip: got %+v want %+v", got, want)
	}
}

func TestLegacyTaskIDsStayReadInertUntilExplicitBackfill(t *testing.T) {
	dir := t.TempDir()
	raw := missionsFixture + "\n" + missionBlockStart + "\n" +
		"[[mission]]\n" +
		"id = \"m-1234abcd\"\n" +
		"title = \"Legacy tasks\"\n" +
		"status = \"now\"\n\n" +
		"[[mission.task]]\n" +
		"title = \"Keep identity\"\n" +
		missionBlockEnd + "\n"
	path := filepath.Join(dir, ManifestName)
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	afterRead, _ := os.ReadFile(path)
	if string(afterRead) != raw || cfg.Missions[0].Tasks[0].Id != "" {
		t.Fatalf("read churned legacy task identity: id=%q changed=%v", cfg.Missions[0].Tasks[0].Id, string(afterRead) != raw)
	}

	// An unrelated explicit Mission edit preserves the old omission. Task IDs
	// are not a surprise migration on the next comment or status write.
	cfg.Missions[0].Note = "ordinary edit"
	if err := WriteRoadmap(dir, Roadmap{Campaigns: cfg.Campaigns, Missions: cfg.Missions}); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Missions[0].Tasks[0].Id != "" {
		t.Fatalf("unrelated write backfilled task id %q", cfg.Missions[0].Tasks[0].Id)
	}

	report, err := BackfillTaskIDs(cfg.Missions)
	if err != nil || report.TaskCount != 1 {
		t.Fatalf("backfill = %+v, %v", report, err)
	}
	if err := WriteRoadmap(dir, Roadmap{Campaigns: cfg.Campaigns, Missions: cfg.Missions}); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	id := cfg.Missions[0].Tasks[0].Id
	if !validRoadmapID(id, "t-") {
		t.Fatalf("persisted task id = %q", id)
	}
	firstWrite, _ := os.ReadFile(path)
	if err := WriteRoadmap(dir, Roadmap{Campaigns: cfg.Campaigns, Missions: cfg.Missions}); err != nil {
		t.Fatal(err)
	}
	secondWrite, _ := os.ReadFile(path)
	if !bytes.Equal(firstWrite, secondWrite) {
		t.Fatal("repeat write changed an assigned task identity")
	}
}

// TestWriteRoadmapRoundTrip: a roadmap (campaigns + mission links) round-trips
// through WriteRoadmap/LoadManifest, and prose survives.
func TestWriteRoadmapRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)

	r := Roadmap{
		Campaigns: []Campaign{
			{Title: "Ship publicly", Why: "reach real users", Status: "now", Due: "2026-09-01"},
			{Title: "Prove the moat", Status: "next"},
		},
		Missions: []Mission{
			{Title: "Docs pass", Status: "now", Campaign: "Ship publicly"},
			{Title: "Fleet demo", Status: "next", Campaign: "Prove the moat"},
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
	if len(cfg.Campaigns) != 2 || cfg.Campaigns[0].Title != "Ship publicly" ||
		cfg.Campaigns[0].Why != "reach real users" || cfg.Campaigns[0].Due != "2026-09-01" {
		t.Errorf("campaigns round-trip wrong: %+v", cfg.Campaigns)
	}
	if len(cfg.Missions) != 3 || cfg.Missions[0].Campaign != "Ship publicly" ||
		cfg.Missions[2].Campaign != "" {
		t.Errorf("phase links round-trip wrong: %+v", cfg.Missions)
	}

	// WriteMissions (mission-only edit) must PRESERVE the campaigns.
	kept := cfg.Missions
	kept[0].Status = "done"
	if err := WriteMissions(dir, kept); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg2.Campaigns) != 2 {
		t.Errorf("WriteMissions wiped campaigns: ms=%d", len(cfg2.Campaigns))
	}
	if cfg2.Missions[0].Status != "done" {
		t.Errorf("WriteMissions didn't apply phase edit: %+v", cfg2.Missions[0])
	}

	raw, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if !strings.Contains(string(raw), "a user comment") {
		t.Errorf("prose lost after roadmap write")
	}
	// Exactly one managed block (no duplication across the two writes).
	if n := strings.Count(string(raw), missionBlockStart); n != 1 {
		t.Errorf("expected exactly 1 managed block, got %d", n)
	}
}

// TestWriteMissionsMigratesLegacyBlock reproduces the rename-migration bug: a
// manifest carrying the OLD "polaris roadmap" managed block must be MIGRATED
// (the legacy block stripped + rewritten with the commandem marker) on the next
// write -- NOT left in place while a fresh commandem block is appended, which
// made LoadManifest read [[phase]] from BOTH blocks and grow the roadmap on
// every edit (observed 36 -> 258).
func TestWriteMissionsMigratesLegacyBlock(t *testing.T) {
	dir := t.TempDir()
	legacyStart := "# >>> polaris roadmap (managed: edit missions in the Polaris app or `polaris roadmap`) >>>"
	fixture := "name = \"demo\"\nworking_dir = \"~/Code/demo\"\n\n" +
		legacyStart + "\n" +
		"[[phase]]\ntitle = \"Old A\"\nstatus = \"done\"\n\n" +
		"[[phase]]\ntitle = \"Old B\"\nstatus = \"now\"\n" +
		legacyMissionBlockEnd + "\n"
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	// The legacy block reads back as 2 missions.
	cfg, err := LoadManifest(dir)
	if err != nil || len(cfg.Missions) != 2 {
		t.Fatalf("legacy load: err=%v missions=%+v", err, cfg.Missions)
	}
	// Simulate `roadmap --add`: read, append one, write back.
	if err := WriteMissions(dir, append(cfg.Missions, Mission{Title: "New C", Status: "next"})); err != nil {
		t.Fatal(err)
	}
	s, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if n := strings.Count(string(s), legacyMissionBlockStartPrefix); n != 0 {
		t.Errorf("legacy marker not migrated: %d still present", n)
	}
	if n := strings.Count(string(s), missionBlockStart); n != 1 {
		t.Errorf("expected exactly 1 commandem block, got %d", n)
	}
	if n := strings.Count(string(s), "[[mission]]"); n != 3 {
		t.Errorf("expected 3 [[mission]] after migration, got %d (duplication!)\n%s", n, s)
	}
	// The bug's signature: LoadManifest would read 2(legacy)+3(new)=5 if unfixed.
	cfg2, _ := LoadManifest(dir)
	if len(cfg2.Missions) != 3 {
		t.Fatalf("post-migration load = %d missions, want 3 (duplication bug)", len(cfg2.Missions))
	}
	// Idempotent: a second add stays clean, no re-duplication.
	if err := WriteMissions(dir, append(cfg2.Missions, Mission{Title: "D", Status: "later"})); err != nil {
		t.Fatal(err)
	}
	if cfg3, _ := LoadManifest(dir); len(cfg3.Missions) != 4 {
		t.Fatalf("second add = %d missions, want 4", len(cfg3.Missions))
	}
}

// Canonical Mission/Campaign fields are authoritative in a partially migrated
// manifest. The legacy spellings remain read fallbacks, never additive arrays.
func TestLoadManifestPrefersCanonicalRoadmapFields(t *testing.T) {
	dir := t.TempDir()
	fixture := `name = "demo"
working_dir = "."

[[campaign]]
title = "Canonical campaign"

[[milestone]]
title = "Legacy campaign"

[[mission]]
title = "Canonical mission"
status = "now"
campaign = "Canonical campaign"

[[phase]]
title = "Legacy mission"
status = "later"
milestone = "Legacy campaign"
`
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Campaigns) != 1 || cfg.Campaigns[0].Title != "Canonical campaign" {
		t.Fatalf("canonical Campaign must win: %+v", cfg.Campaigns)
	}
	if len(cfg.Missions) != 1 || cfg.Missions[0].Title != "Canonical mission" || cfg.Missions[0].Campaign != "Canonical campaign" {
		t.Fatalf("canonical Mission must win: %+v", cfg.Missions)
	}
}

// TestWriteMissionsReplaceNotDuplicate: a second write REPLACES the block, never
// stacks a second one (else LoadManifest would read missions twice).
func TestWriteMissionsReplaceNotDuplicate(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	if err := WriteMissions(dir, []Mission{{Title: "v1", Status: "now"}}); err != nil {
		t.Fatal(err)
	}
	if err := WriteMissions(dir, []Mission{{Title: "v2", Status: "next"}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if n := strings.Count(string(raw), missionBlockStart); n != 1 {
		t.Fatalf("expected exactly 1 managed block, got %d\n%s", n, raw)
	}
	cfg, _ := LoadManifest(dir)
	if len(cfg.Missions) != 1 || cfg.Missions[0].Title != "v2" {
		t.Fatalf("expected only v2, got %+v", cfg.Missions)
	}
}

// TestWriteMissionsEmptyIsByteClean: add missions then clear them, and the manifest
// returns to its original bytes (the invariant behind `commandem roadmap --rm`).
func TestWriteMissionsEmptyIsByteClean(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	orig, _ := os.ReadFile(filepath.Join(dir, ManifestName))

	if err := WriteMissions(dir, []Mission{{Title: "temp", Status: "now"}}); err != nil {
		t.Fatal(err)
	}
	if err := WriteMissions(dir, nil); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if strings.TrimRight(string(after), "\n") != strings.TrimRight(string(orig), "\n") {
		t.Fatalf("add+remove not byte-clean:\norig:\n%q\nafter:\n%q", orig, after)
	}
}

func TestWriteRoadmapRefusesMultiItemShrink(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	want := Roadmap{
		Campaigns: []Campaign{{Title: "C1"}, {Title: "C2"}, {Title: "C3"}},
		Missions: []Mission{
			{Title: "M1", Status: "done"},
			{Title: "M2", Status: "now"},
			{Title: "M3", Status: "next"},
		},
	}
	if err := WriteRoadmap(dir, want); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ManifestName)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	err = WriteRoadmap(dir, Roadmap{})
	if err == nil || !strings.Contains(err.Error(), "refusing roadmap rewrite") {
		t.Fatalf("multi-item shrink error = %v, want refusal", err)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("refused roadmap shrink changed the manifest")
	}
}

func TestWriteRoadmapRefusesMalformedSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ManifestName)
	broken := []byte("name = \"demo\"\n[[mission]\ntitle = \"broken\"\n")
	if err := os.WriteFile(path, broken, 0o644); err != nil {
		t.Fatal(err)
	}

	err := WriteRoadmap(dir, Roadmap{Missions: []Mission{{Title: "replacement", Status: "now"}}})
	if err == nil || !strings.Contains(err.Error(), "validate existing roadmap") {
		t.Fatalf("malformed-source error = %v, want validation failure", err)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(after, broken) {
		t.Fatal("malformed-source refusal changed the manifest")
	}
}

func TestWriteRoadmapGuardCountsEveryManagedBlock(t *testing.T) {
	dir := t.TempDir()
	fixture := "name = \"demo\"\n\n" +
		missionBlockStart + "\n[[mission]]\ntitle = \"A\"\nstatus = \"now\"\n" + missionBlockEnd + "\n\n" +
		legacyMissionBlockStartPrefix + " >>>\n[[phase]]\ntitle = \"B\"\nstatus = \"next\"\n[[phase]]\ntitle = \"C\"\nstatus = \"later\"\n" + legacyMissionBlockEnd + "\n"
	path := filepath.Join(dir, ManifestName)
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}

	err := WriteRoadmap(dir, Roadmap{Missions: []Mission{{Title: "C", Status: "later"}}})
	if err == nil || !strings.Contains(err.Error(), "drop 2 Missions") {
		t.Fatalf("multi-block shrink error = %v, want all managed blocks counted", err)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(after) != fixture {
		t.Fatal("multi-block shrink refusal changed the manifest")
	}
}

// TestWriteRoadmapHealsDuplicatedBlock: a manifest whose single managed block
// already holds N copies of each mission (the state the legacy-marker bug left
// committed files in) collapses to one copy each on the next write, order
// preserved, and stays stable across further writes. This is the data-level
// backstop stripManagedBlock alone can't provide (it de-dups blocks, not the
// missions inside one block).
func TestWriteRoadmapHealsDuplicatedBlock(t *testing.T) {
	dir := t.TempDir()
	// Build a block with 9 copies of 3 distinct missions (mirrors the observed
	// 9x corruption), interleaved so a naive "collapse consecutive" wouldn't
	// suffice.
	var body strings.Builder
	body.WriteString("name = \"demo\"\nworking_dir = \"~/Code/demo\"\n\n" + missionBlockStart + "\n")
	for i := 0; i < 9; i++ {
		body.WriteString("[[phase]]\ntitle = \"A\"\nstatus = \"done\"\n\n")
		body.WriteString("[[phase]]\ntitle = \"B\"\nstatus = \"now\"\nnote = \"real work\"\n\n")
		body.WriteString("[[phase]]\ntitle = \"C\"\nstatus = \"next\"\n\n")
	}
	body.WriteString(missionBlockEnd + "\n")
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(body.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	// The corrupted file reads back as 27 missions.
	cfg, err := LoadManifest(dir)
	if err != nil || len(cfg.Missions) != 27 {
		t.Fatalf("pre-heal load: err=%v missions=%d want 27", err, len(cfg.Missions))
	}
	// Any write heals it: round-trip the missions it just read.
	if err := WriteMissions(dir, cfg.Missions); err != nil {
		t.Fatal(err)
	}
	healed, _ := LoadManifest(dir)
	if len(healed.Missions) != 3 {
		t.Fatalf("post-heal = %d missions, want 3 (dedup failed)", len(healed.Missions))
	}
	// Order + content preserved (first occurrence of each).
	want := []struct{ title, status string }{{"A", "done"}, {"B", "now"}, {"C", "next"}}
	for i, w := range want {
		if healed.Missions[i].Title != w.title || healed.Missions[i].Status != w.status {
			t.Errorf("phase %d = %q/%q, want %q/%q", i, healed.Missions[i].Title, healed.Missions[i].Status, w.title, w.status)
		}
	}
	// Idempotent: writing the healed set again keeps it at 3.
	if err := WriteMissions(dir, healed.Missions); err != nil {
		t.Fatal(err)
	}
	if again, _ := LoadManifest(dir); len(again.Missions) != 3 {
		t.Fatalf("second write = %d missions, want 3", len(again.Missions))
	}
}

// TestWriteRoadmapStripsStraysOutsideBlock: [[phase]]/[[milestone]] that leaked
// OUTSIDE the managed markers (the deeper legacy-marker corruption) are removed
// on the next write, while non-roadmap tables ([attention], [[check]]) survive
// byte-for-byte. Without this, LoadManifest re-reads the strays every edit.
func TestWriteRoadmapStripsStraysOutsideBlock(t *testing.T) {
	dir := t.TempDir()
	// A manifest with 2 stray missions + a stray campaign BEFORE a valid managed
	// block, plus a user table that must survive, and a [[check]] after.
	fixture := "name = \"demo\"\nworking_dir = \"~/Code/demo\"\n\n" +
		"[[phase]]\ntitle = \"Stray A\"\nstatus = \"done\"\n\n" +
		"[[milestone]]\ntitle = \"Stray goal\"\nstatus = \"now\"\n\n" +
		"[[phase]]\ntitle = \"Stray B\"\nstatus = \"now\"\n[[phase.task]]\ntitle = \"sub\"\ndone = true\n\n" +
		"[attention]\nstale_branch_days = 30\n\n" +
		"[[check]]\nname = \"reg\"\nurl = \"https://x/y\"\n\n" +
		missionBlockStart + "\n[[phase]]\ntitle = \"Real\"\nstatus = \"next\"\n" + missionBlockEnd + "\n"
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}
	// Pre-heal: LoadManifest sees strays + the real one = 3 missions, 1 campaign.
	cfg, err := LoadManifest(dir)
	if err != nil || len(cfg.Missions) != 3 {
		t.Fatalf("pre-heal: err=%v missions=%d want 3", err, len(cfg.Missions))
	}
	// A write of the real-only set heals the body.
	if err := WriteRoadmap(dir, Roadmap{Missions: []Mission{{Title: "Real", Status: "next"}}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	s := string(raw)
	for _, stray := range []string{"Stray A", "Stray B", "Stray goal", "\"sub\""} {
		if strings.Contains(s, stray) {
			t.Errorf("stray %q survived the write:\n%s", stray, s)
		}
	}
	// Non-roadmap tables preserved.
	if !strings.Contains(s, "[attention]") || !strings.Contains(s, "stale_branch_days = 30") {
		t.Errorf("[attention] table was clobbered:\n%s", s)
	}
	if !strings.Contains(s, "[[check]]") || !strings.Contains(s, "name = \"reg\"") {
		t.Errorf("[[check]] table was clobbered:\n%s", s)
	}
	// Post-heal load: exactly the one real mission, no strays, no stray campaign.
	healed, _ := LoadManifest(dir)
	if len(healed.Missions) != 1 || healed.Missions[0].Title != "Real" {
		t.Fatalf("post-heal missions = %+v, want [Real]", healed.Missions)
	}
	if len(healed.Campaigns) != 0 {
		t.Fatalf("post-heal campaigns = %+v, want none", healed.Campaigns)
	}
}

// TestDedupeMissionsKeepsDistinct: missions that share a title but differ in any
// authored field are NOT merged -- only byte-identical duplicates collapse.
func TestDedupeMissionsKeepsDistinct(t *testing.T) {
	in := []Mission{
		{Title: "Polish", Status: "done", Note: "round 1"},
		{Title: "Polish", Status: "done", Note: "round 1"},                                     // exact dup -> dropped
		{Title: "Polish", Status: "next", Note: "round 2"},                                     // same title, distinct -> kept
		{Title: "Polish", Status: "done", Note: "round 1", Tasks: []MissionTask{{Title: "t"}}}, // distinct via task
	}
	got := dedupeMissions(in)
	if len(got) != 3 {
		t.Fatalf("dedupeMissions kept %d, want 3: %+v", len(got), got)
	}
	// Sync stamps are excluded from identity: two otherwise-identical missions
	// differing only in stamp collapse to one.
	stamped := []Mission{
		{Title: "X", Status: "now", SyncHash: "a", SyncedAt: "t1"},
		{Title: "X", Status: "now", SyncHash: "b", SyncedAt: "t2"},
	}
	if got := dedupeMissions(stamped); len(got) != 1 {
		t.Fatalf("stamp-only diff kept %d, want 1", len(got))
	}
}

func TestStripManagedBlock(t *testing.T) {
	body := "name = \"x\"\n"
	withBlock := body + "\n" + missionBlockStart + "\n[[phase]]\n" + missionBlockEnd + "\n"
	if got := stripManagedBlock(withBlock); strings.TrimRight(got, "\n") != strings.TrimRight(body, "\n") {
		t.Errorf("strip didn't restore body: %q", got)
	}
	if got := stripManagedBlock(body); got != body {
		t.Errorf("strip changed block-less text: %q", got)
	}
	// Malformed (start present, end missing) -> left untouched.
	mal := body + missionBlockStart + "\n[[phase]]\n"
	if got := stripManagedBlock(mal); got != mal {
		t.Errorf("strip touched a malformed block: %q", got)
	}
}

func TestMissionStatusRank(t *testing.T) {
	// Workflow display order: now < next < later < done; unknown sorts last.
	order := []string{"now", "next", "later", "done"}
	for i := 1; i < len(order); i++ {
		if MissionStatusRank(order[i-1]) >= MissionStatusRank(order[i]) {
			t.Errorf("%s should rank before %s", order[i-1], order[i])
		}
	}
	if MissionStatusRank("bogus") <= MissionStatusRank("done") {
		t.Errorf("unknown status should sort last, got rank %d", MissionStatusRank("bogus"))
	}
}

// IDs close the ordinal-shift defect: a read is inert, and rewrites preserve
// identities even when titles or positions change.
func TestMissionIDAssignedOnce(t *testing.T) {
	dir := t.TempDir()
	raw := missionsFixture + "\n[[mission]]\ntitle = \"Legacy\"\nstatus = \"now\"\n"
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Missions[0].Id != "" {
		t.Fatal("read assigned an ID")
	}
	cfg.Missions = append(cfg.Missions, Mission{Id: "m-01234567", Title: "Known", Status: "next"})
	if err := WriteMissions(dir, cfg.Missions); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	id := cfg.Missions[0].Id
	if len(id) != 10 || !strings.HasPrefix(id, "m-") || strings.Trim(id[2:], "0123456789abcdef") != "" || id == "m-01234567" {
		t.Fatalf("invalid ID %q", id)
	}
	cfg.Missions[0].Title = "Renamed"
	cfg.Missions = append([]Mission{{Title: "Inserted", Status: "next"}}, cfg.Missions...)
	if err := WriteMissions(dir, cfg.Missions); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions) != 3 || cfg.Missions[1].Id != id || cfg.Missions[2].Id != "m-01234567" {
		t.Fatalf("IDs changed: %+v", cfg.Missions)
	}
	before, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if err := WriteMissions(dir, cfg.Missions); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if !bytes.Equal(before, after) {
		t.Fatal("repeat rewrite changed manifest")
	}
	// Older schemas ignore the additive key.
	var legacy struct {
		Missions []struct{ Title string } `toml:"mission"`
	}
	if _, err := toml.Decode(string(after), &legacy); err != nil || len(legacy.Missions) != 3 || legacy.Missions[1].Title != "Renamed" {
		t.Fatalf("legacy decode: %+v, %v", legacy, err)
	}
}

// TestWriteRoadmapRoundTripsUnknownKeys: a scalar TOML key inside a
// [[mission]] table that the CURRENT Mission struct doesn't model (a future
// schema field this binary can't decode) survives a WriteRoadmap rewrite
// instead of being silently dropped -- closing mission 542's 2026-09-23
// hazard class (a stale binary once dropped every mission's "id" this exact
// way, before "id" was added to the struct). A known-field edit in the same
// write still applies.
func TestWriteRoadmapRoundTripsUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	raw := "name = \"demo\"\nworking_dir = \"~/Code/demo\"\n\n" +
		missionBlockStart + "\n" +
		"[[mission]]\n" +
		"id = \"m-deadbeef\"\n" +
		"title = \"Existing\"\n" +
		"status = \"now\"\n" +
		"owner = \"future-schema-field\"\n" +
		missionBlockEnd + "\n"
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions) != 1 || cfg.Missions[0].Id != "m-deadbeef" {
		t.Fatalf("fixture didn't load as expected: %+v", cfg.Missions)
	}
	cfg.Missions[0].Status = "done"
	if err := WriteRoadmap(dir, Roadmap{Missions: cfg.Missions}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	s := string(after)
	if !strings.Contains(s, `owner = "future-schema-field"`) {
		t.Fatalf("unknown key dropped on rewrite:\n%s", s)
	}
	if !strings.Contains(s, `status = "done"`) {
		t.Fatalf("known-field edit didn't apply:\n%s", s)
	}
	// The rewritten manifest must still be valid TOML with the edit applied
	// AND the unknown key preserved.
	cfg2, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("rewritten manifest failed to reload: %v", err)
	}
	if len(cfg2.Missions) != 1 || cfg2.Missions[0].Status != "done" || cfg2.Missions[0].Id != "m-deadbeef" {
		t.Fatalf("reload after round-trip wrong: %+v", cfg2.Missions)
	}
}

// TestWriteRoadmapPreservesEveryMissionID: the general regression test
// mission 542's design calls for -- inserting, reordering, and editing
// missions leaves every PERSISTED id resolving to the same mission it
// started as, across a representative mutation set.
func TestWriteRoadmapPreservesEveryMissionID(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	missions := []Mission{
		{Title: "First", Status: "now"},
		{Title: "Second", Status: "next"},
		{Title: "Third", Status: "later"},
	}
	if err := WriteMissions(dir, missions); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions) != 3 {
		t.Fatalf("expected 3 missions, got %d: %+v", len(cfg.Missions), cfg.Missions)
	}
	ids := make([]string, 3)
	for i, m := range cfg.Missions {
		if m.Id == "" {
			t.Fatalf("mission %d has no id after first write: %+v", i, m)
		}
		ids[i] = m.Id
	}
	// Representative mutation set: reorder (move the third mission first),
	// edit one mission's field, and append a brand new mission.
	mutated := []Mission{
		cfg.Missions[2],
		{Id: cfg.Missions[0].Id, Title: "First", Status: "done", Note: "shipped"},
		cfg.Missions[1],
		{Title: "Fourth", Status: "later"},
	}
	if err := WriteMissions(dir, mutated); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg2.Missions) != 4 {
		t.Fatalf("expected 4 missions after mutation, got %d: %+v", len(cfg2.Missions), cfg2.Missions)
	}
	byID := make(map[string]Mission, len(cfg2.Missions))
	for _, m := range cfg2.Missions {
		byID[m.Id] = m
	}
	for i, id := range ids {
		if _, ok := byID[id]; !ok {
			t.Fatalf("original mission %d (id %s) lost after mutation: %+v", i, id, cfg2.Missions)
		}
	}
	edited, ok := byID[ids[0]]
	if !ok || edited.Status != "done" || edited.Note != "shipped" {
		t.Fatalf("edited mission lost its edit: %+v (ok=%v)", edited, ok)
	}
}

func TestMissionIDsKeepIdenticalContentDistinct(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)
	missions := []Mission{
		{Id: "m-00000001", Title: "Same", Status: "now"},
		{Id: "m-00000002", Title: "Same", Status: "now"},
	}
	if err := WriteMissions(dir, missions); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil || len(cfg.Missions) != 2 {
		t.Fatalf("distinct identities lost: %+v, %v", cfg, err)
	}
}

// TestMissionSyncBaselineRoundTrip: the per-field three-way-merge baseline
// ([mission.sync_baseline] + its [[mission.sync_baseline.task]] sub-array)
// survives a WriteMissions/LoadManifest round-trip, and a mission WITHOUT a
// baseline round-trips with a nil pointer (the old one-hash scheme is the
// migration case the merge treats as "unknown").
func TestMissionSyncBaselineRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeMissionsFixture(t, dir)

	missions := []Mission{
		{
			Title: "Linked mission", Status: "now", Issue: 7, Due: "2026-11-01",
			SyncHash: "abc123",
			Tasks: []MissionTask{
				{Title: "parser", State: TaskStateAsk},
				{Title: "writer", Done: true},
			},
			SyncBaseline: &MissionSyncBaseline{
				Title: "Linked mission", Status: "now", Due: "2026-11-01",
				Tasks: []MissionTaskBaseline{
					{Title: "parser", State: TaskStatePending},
					{Title: "writer", State: TaskStateDone},
				},
			},
		},
		{Title: "Unsynced mission", Status: "next"}, // no baseline -> nil pointer
	}
	if err := WriteMissions(dir, missions); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Missions) != 2 {
		t.Fatalf("round-trip mission count = %d, want 2", len(cfg.Missions))
	}
	b := cfg.Missions[0].SyncBaseline
	if b == nil {
		t.Fatalf("baseline lost on round-trip: %+v", cfg.Missions[0])
	}
	if b.Title != "Linked mission" || b.Status != "now" || b.Due != "2026-11-01" {
		t.Errorf("baseline scalars wrong: %+v", b)
	}
	want := []MissionTaskBaseline{
		{Title: "parser", State: TaskStatePending},
		{Title: "writer", State: TaskStateDone},
	}
	if !reflect.DeepEqual(b.Tasks, want) {
		t.Errorf("baseline tasks = %+v, want %+v", b.Tasks, want)
	}
	if cfg.Missions[1].SyncBaseline != nil {
		t.Errorf("unsynced mission must round-trip a nil baseline, got %+v", cfg.Missions[1].SyncBaseline)
	}
}

// A git merge that leaves conflict markers (inside or outside the managed
// block) must make the roadmap writer refuse and leave the file untouched.
func TestWriteRoadmapRefusesConflictMarkers(t *testing.T) {
	for name, body := range map[string]string{
		"inside the managed block":  "name = \"demo\"\n\n" + missionBlockStart + "\n[[mission]]\nid = \"m-00000001\"\ntitle = \"a\"\nstatus = \"now\"\n<<<<<<< HEAD\n[[mission]]\nid = \"m-00000002\"\n=======\n[[mission]]\nid = \"m-00000003\"\n>>>>>>> f\n" + missionBlockEnd + "\n",
		"outside the managed block": "name = \"demo\"\n<<<<<<< HEAD\nagent = \"claude\"\n=======\nagent = \"codex\"\n>>>>>>> f\n\n" + missionBlockStart + "\n[[mission]]\nid = \"m-00000001\"\ntitle = \"a\"\nstatus = \"now\"\n" + missionBlockEnd + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, ManifestName)
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			err := WriteRoadmap(dir, Roadmap{Missions: []Mission{{Id: "m-00000001", Title: "a", Status: "now"}}})
			if err == nil {
				t.Fatal("WriteRoadmap wrote over a manifest with conflict markers")
			}
			after, _ := os.ReadFile(path)
			if string(after) != body {
				t.Fatal("refusal changed the manifest")
			}
		})
	}
}
