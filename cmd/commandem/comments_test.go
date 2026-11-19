package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestLocalCommentCLIWorksOfflineAndPreservesLegacySources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	projectDir := t.TempDir()
	manifestPath := filepath.Join(projectDir, registry.ManifestName)
	manifest := "name = \"Demo\"\nworking_dir = \"" + projectDir + "\"\nforge = \"none\"\n"
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	road := registry.Roadmap{
		Campaigns: []registry.Campaign{{Title: "Release", Status: "now", Comments: []registry.CampaignComment{{Text: "legacy campaign", At: "2026-09-01T00:00:00Z"}}}},
		Missions:  []registry.Mission{{Title: "Audit", Status: "now", Comments: []registry.MissionComment{{Text: "legacy mission", At: "2026-09-01T00:00:00Z"}}}},
	}
	if err := registry.WriteRoadmap(projectDir, road); err != nil {
		t.Fatal(err)
	}
	cfg, err := registry.LoadManifest(projectDir)
	if err != nil || len(cfg.Campaigns) != 1 || len(cfg.Missions) != 1 {
		t.Fatalf("roadmap = %+v, %v", cfg, err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Demo", WorkingDir: projectDir, Forge: registry.ForgeNone}); err != nil {
		t.Fatal(err)
	}
	notesDir := support.Path("notes")
	if err := os.MkdirAll(notesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(notesDir, "demo.md")
	if err := os.WriteFile(notePath, []byte("private scratchpad\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestBefore, _ := os.ReadFile(manifestPath)
	noteBefore, _ := os.ReadFile(notePath)

	projectView := runLocalCommentJSON(t, "comment", "thread", "Demo", "--add", "project local", "--json")
	if !projectView.Exists || len(projectView.Comments) != 1 || projectView.Thread.Target.Kind != collabsync.TargetProject {
		t.Fatalf("project view = %+v", projectView)
	}
	commentID := projectView.Comments[0].ID
	projectView = runLocalCommentJSON(t, "comment", "thread", "Demo", "--edit", commentID, "--body", "project edited", "--json")
	if projectView.Comments[0].Body != "project edited" || len(projectView.Revisions) != 2 {
		t.Fatalf("edited view = %+v", projectView)
	}
	projectView = runLocalCommentJSON(t, "comment", "thread", "Demo", "--delete", commentID, "--json")
	if !projectView.Comments[0].Tombstone || len(projectView.Revisions) != 3 {
		t.Fatalf("deleted view = %+v", projectView)
	}

	campaignView := runLocalCommentJSON(t, "comment", "thread", "Demo", "--campaign-id", cfg.Campaigns[0].Id, "--add", "campaign local", "--json")
	missionView := runLocalCommentJSON(t, "comment", "thread", "Demo", "--mission-id", cfg.Missions[0].Id, "--add", "mission local", "--json")
	if campaignView.Thread.Target.ObjectID != cfg.Campaigns[0].Id || missionView.Thread.Target.ObjectID != cfg.Missions[0].Id {
		t.Fatalf("target identities: campaign=%+v mission=%+v", campaignView.Thread.Target, missionView.Thread.Target)
	}
	code, countOutput := execVerb(t, "comment", "thread", "Demo", "--counts", "--json")
	if code != 0 {
		t.Fatalf("counts exit %d: %s", code, countOutput)
	}
	var counts struct {
		LocalCommentCounts []collabsync.ThreadCount `json:"local_comment_counts"`
	}
	if err := json.Unmarshal([]byte(countOutput), &counts); err != nil || len(counts.LocalCommentCounts) != 3 {
		t.Fatalf("counts = %+v, err=%v, output=%s", counts, err, countOutput)
	}
	for _, count := range counts.LocalCommentCounts {
		want := 1
		if count.Target.Kind == collabsync.TargetProject {
			want = 0
		}
		if count.Count != want {
			t.Fatalf("unexpected count projection: %+v", counts.LocalCommentCounts)
		}
	}
	if code, output := execVerb(t, "comment", "thread", "Demo", "--counts", "--add", "no"); code == 0 || !strings.Contains(output, "cannot be combined") {
		t.Fatalf("counts mutation combination code=%d output=%s", code, output)
	}

	manifestAfter, _ := os.ReadFile(manifestPath)
	noteAfter, _ := os.ReadFile(notePath)
	if string(manifestAfter) != string(manifestBefore) || string(noteAfter) != string(noteBefore) {
		t.Fatal("native thread CRUD changed legacy roadmap comments or private scratchpad")
	}
	if code, output := execVerb(t, "comment", "thread", "Demo", "--campaign-id", "Release", "--add", "unstable"); code == 0 || !strings.Contains(output, "does not belong") {
		t.Fatalf("unstable Campaign selector code=%d output=%s", code, output)
	}
}

func TestCommentDestinationCLIUsesProjectGlobalLocalPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	projectDir := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "Demo", WorkingDir: projectDir, Forge: registry.ForgeNone}); err != nil {
		t.Fatal(err)
	}

	resolution := runCommentDestinationJSON(t, "comment", "destination", "Demo", "--json")
	if resolution.Mode != collabsync.DestinationLocalOnly || resolution.Source != collabsync.DestinationSourceBuiltIn {
		t.Fatalf("built-in resolution=%+v", resolution)
	}
	resolution = runCommentDestinationJSON(t, "comment", "destination", "--destination-set", "local_and_tracker", "--json")
	if resolution.Mode != collabsync.DestinationLocalAndTracker || resolution.Source != collabsync.DestinationSourceGlobal {
		t.Fatalf("global resolution=%+v", resolution)
	}
	resolution = runCommentDestinationJSON(t, "comment", "destination", "Demo", "--destination-set", "tracker_only", "--json")
	if resolution.Mode != collabsync.DestinationTrackerOnly || resolution.Source != collabsync.DestinationSourceProject || resolution.Plan.Authority != collabsync.AuthorityExternalPrimary || !resolution.Plan.RequiresOutboundReview {
		t.Fatalf("project resolution=%+v", resolution)
	}
	resolution = runCommentDestinationJSON(t, "comment", "destination", "Demo", "--destination-clear", "--json")
	if resolution.Mode != collabsync.DestinationLocalAndTracker || resolution.Source != collabsync.DestinationSourceGlobal {
		t.Fatalf("cleared project resolution=%+v", resolution)
	}
	if code, output := execVerb(t, "comment", "destination", "Demo", "--destination-set", "github"); code != 2 || !strings.Contains(output, "invalid comment destination") {
		t.Fatalf("provider-specific mode code=%d output=%s", code, output)
	}
	if _, err := os.Stat(filepath.Join(home, "collaboration-destinations.json")); err != nil {
		t.Fatal(err)
	}
}

func runLocalCommentJSON(t *testing.T, args ...string) collabsync.ThreadView {
	t.Helper()
	code, output := execVerb(t, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d: %s", args, code, output)
	}
	var payload struct {
		LocalComments collabsync.ThreadView `json:"local_comments"`
	}
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		t.Fatalf("decode %v: %v: %s", args, err, output)
	}
	return payload.LocalComments
}

func runCommentDestinationJSON(t *testing.T, args ...string) collabsync.DestinationResolution {
	t.Helper()
	code, output := execVerb(t, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d: %s", args, code, output)
	}
	var payload struct {
		Destination collabsync.DestinationResolution `json:"comment_destination"`
	}
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		t.Fatalf("decode %v: %v: %s", args, err, output)
	}
	return payload.Destination
}
