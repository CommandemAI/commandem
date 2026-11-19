package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githublegacy"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestGitHubPlanningMigrationPreviewsThenAppliesLocallyAndReplays(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	projectDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `name = "Migration Fixture"

[[mission]]
id = "m-linked1"
title = "Already promoted"
status = "now"
issue = 42
sync_hash = "legacy-stamp"
synced_at = "2026-09-27T12:00:00Z"

[[mission.task]]
title = "Keep marker"
done = true

[[mission]]
id = "m-local01"
title = "Local only"
status = "next"
`
	if err := os.WriteFile(filepath.Join(projectDir, registry.ManifestName), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Migration Fixture", WorkingDir: projectDir}); err != nil {
		t.Fatal(err)
	}

	args := []string{"sync", "planning", "--migrate-github", "Migration Fixture", "--github-repository", "example/private", "--connection-account", "work", "--connection-profile", "release", "--credential-ref", "GITHUB_TOKEN", "--json"}
	code, out := execVerb(t, args...)
	if code != 0 {
		t.Fatalf("preview exit=%d output=%s", code, out)
	}
	var preview githubMigrationResponse
	if err := json.Unmarshal([]byte(out), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Action != "preview" || preview.Applied != nil || preview.Plan.Blocked || len(preview.Plan.Entries) != 2 || preview.Plan.Entries[0].Disposition != githublegacy.DispositionCreate || preview.Plan.Entries[1].Disposition != githublegacy.DispositionSkip {
		t.Fatalf("preview=%#v", preview)
	}
	if strings.Contains(out, "secret") || strings.Contains(out, "credential_value") {
		t.Fatalf("preview leaked credential material: %s", out)
	}
	state, report, err := collabsync.DefaultOperationsStore().Load()
	if err != nil || !report.Missing || len(state.CapabilityBindings) != 0 {
		t.Fatalf("preview wrote state: state=%#v report=%#v err=%v", state, report, err)
	}

	applyArgs := append([]string{}, args[:len(args)-1]...)
	applyArgs = append(applyArgs, "--apply-migration", "--json")
	code, out = execVerb(t, applyArgs...)
	if code != 0 {
		t.Fatalf("apply exit=%d output=%s", code, out)
	}
	var applied githubMigrationResponse
	if err := json.Unmarshal([]byte(out), &applied); err != nil || applied.Action != "apply" || applied.Applied == nil || applied.Applied.Created != 1 || applied.Applied.Skipped != 1 {
		t.Fatalf("applied=%#v err=%v output=%s", applied, err, out)
	}
	state, _, err = collabsync.DefaultOperationsStore().Load()
	if err != nil || len(state.CapabilityBindings) != 1 {
		t.Fatalf("stored state=%#v err=%v", state, err)
	}
	before, err := os.ReadFile(collabsync.DefaultOperationsStore().Path())
	if err != nil {
		t.Fatal(err)
	}
	code, out = execVerb(t, applyArgs...)
	if code != 0 {
		t.Fatalf("replay exit=%d output=%s", code, out)
	}
	var replay githubMigrationResponse
	if err := json.Unmarshal([]byte(out), &replay); err != nil || replay.Applied == nil || replay.Applied.Created != 0 || replay.Applied.Reused != 1 {
		t.Fatalf("replay=%#v err=%v", replay, err)
	}
	after, err := os.ReadFile(collabsync.DefaultOperationsStore().Path())
	if err != nil || string(before) != string(after) {
		t.Fatalf("exact replay changed state err=%v", err)
	}
}

func TestGitHubPlanningMigrationRequiresRepositoryAndExplicitApplyPair(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	code, out := execVerb(t, "sync", "planning", "--apply-migration")
	if code != 2 || !strings.Contains(out, "requires --migrate-github") {
		t.Fatalf("unpaired apply exit=%d output=%s", code, out)
	}
	code, out = execVerb(t, "sync", "planning", "--github-repository", "owner/repo")
	if code != 2 || !strings.Contains(out, "requires --migrate-github") {
		t.Fatalf("unpaired repository exit=%d output=%s", code, out)
	}
}
