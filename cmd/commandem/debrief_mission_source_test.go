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
