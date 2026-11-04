package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/debrief"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Seed runs 1793828387 and 1793828461 (2026-11-04): both Debriefs claimed
// "Mission ... no longer exists in its manifest" for Missions that
// `commandem roadmap --json` listed. Debrief read Missions from the registry
// entry's materialized copy (registry.Load), which is stale or empty; the
// roadmap verb reads the project's live commandem.toml (registry.LoadManifest),
// including uncommitted edits. A Mission must be looked up where roadmap looks.
func debriefMissionFixture(t *testing.T, runID string) string {
	t.Helper()
	dir := roleFixture(t, "")
	// The registry entry has no Missions; the live manifest gains one that is
	// not committed anywhere (the project dir is not even a git repo).
	manifest := "name = \"role-fixture\"\n\n[[mission]]\nid = \"m-162d66e4\"\ntitle = \"Fix the README\"\nstatus = \"now\"\n"
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.PutRun(&agents.AgentRun{RunID: runID, Project: "role-fixture", Task: "t", Phase: agents.Done,
		Reason: "done", MissionRef: "role-fixture@m-162d66e4", EnqueuedAt: now, StartedAt: now, EndedAt: now}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDebriefReadsMissionFromTheLiveManifest(t *testing.T) {
	debriefMissionFixture(t, "dbf-mission-1")
	in, err := loadDebriefInputs("dbf-mission-1")
	if err != nil {
		t.Fatal(err)
	}
	d := debrief.Build(*in)
	if strings.Contains(d.Mission.Note, "no longer exists") {
		t.Fatalf("Mission present in the live manifest reported missing: %q", d.Mission.Note)
	}
	if d.Mission.Status != "now" || d.AskedFor.MissionTitle != "Fix the README" {
		t.Fatalf("mission = %+v title %q, want status now and the manifest title", d.Mission, d.AskedFor.MissionTitle)
	}
}

// When the manifest cannot be read the answer is "could not be resolved", never
// the claim that the Mission was removed.
func TestDebriefUnreadableManifestIsUnknownNotMissing(t *testing.T) {
	dir := debriefMissionFixture(t, "dbf-mission-2")
	if err := os.Remove(filepath.Join(dir, registry.ManifestName)); err != nil {
		t.Fatal(err)
	}
	in, err := loadDebriefInputs("dbf-mission-2")
	if err != nil {
		t.Fatal(err)
	}
	d := debrief.Build(*in)
	if strings.Contains(d.Mission.Note, "no longer exists") || !strings.Contains(d.Mission.Note, "could not be resolved") {
		t.Fatalf("unreadable manifest note = %q, want a could-not-be-resolved answer", d.Mission.Note)
	}
}

// A shared roadmap base that cannot be read (source project unregistered, or
// its manifest unreadable) leaves the Mission unknown, never "no longer exists".
func TestDebriefSharedBaseReadFailureIsUnknown(t *testing.T) {
	dir := debriefMissionFixture(t, "dbf-mission-3")
	good := &registry.ProjectConfig{Name: "role-fixture", WorkingDir: dir}
	badDir := t.TempDir() // no commandem.toml
	cases := map[string]struct {
		byName func(string) *registry.ProjectConfig
		source func(string) (string, bool, error)
		found  bool
	}{
		"no sharing": {func(string) *registry.ProjectConfig { return good },
			func(string) (string, bool, error) { return "", false, nil }, true},
		"source not registered": {func(n string) *registry.ProjectConfig {
			if n == "role-fixture" {
				return good
			}
			return nil
		}, func(string) (string, bool, error) { return "base", true, nil }, false},
		"source manifest unreadable": {func(n string) *registry.ProjectConfig {
			if n == "role-fixture" {
				return good
			}
			return &registry.ProjectConfig{Name: n, WorkingDir: badDir}
		}, func(string) (string, bool, error) { return "base", true, nil }, false},
		"source lookup errors": {func(string) *registry.ProjectConfig { return good },
			func(string) (string, bool, error) { return "", false, os.ErrPermission }, false},
	}
	for name, c := range cases {
		ms, found := loadDebriefMissions(c.byName, "role-fixture", c.source)
		if found != c.found {
			t.Errorf("%s: found = %v, want %v", name, found, c.found)
		}
		if found && len(ms) != 1 {
			t.Errorf("%s: missions = %d, want 1", name, len(ms))
		}
	}
	in := debrief.Inputs{Now: time.Now(), Run: &agents.AgentRun{RunID: "x", Project: "role-fixture", Phase: agents.Done, MissionRef: "role-fixture@m-162d66e4"}}
	d := debrief.Build(in) // MissionsFound false, as after a failed read
	if strings.Contains(d.Mission.Note, "no longer exists") {
		t.Fatalf("failed read claimed removal: %q", d.Mission.Note)
	}
}
