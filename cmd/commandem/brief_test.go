package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestAgentWorkbenchConfigIsDerivedBriefTarget(t *testing.T) {
	tests := []struct {
		name string
		cfg  registry.ProjectConfig
		want bool
	}{
		{name: "ordinary project", cfg: registry.ProjectConfig{Tags: []string{"swift"}}},
		{name: "similarly named project", cfg: registry.ProjectConfig{Name: "Commandem-codex"}},
		{name: "workbench tag among others", cfg: registry.ProjectConfig{Tags: []string{"swift", "agent-worktree"}}, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isAgentWorkbenchConfig(tc.cfg); got != tc.want {
				t.Fatalf("isAgentWorkbenchConfig() = %v, want %v", got, tc.want)
			}
		})
	}
}

// briefSyncOne is what powers the AGENTS.md/GEMINI.md mirrors (and the
// CLAUDE.md write): it creates the file with the managed block, is in-sync
// on a re-run, and preserves user prose around the block on an update.
func TestBriefSyncOneCreatePreserveResync(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "AGENTS.md")

	// Create.
	changed, errored := briefSyncOne("proj (AGENTS.md)", p, "## Test\n\nrule one.", true)
	if !changed || errored {
		t.Fatalf("create: changed=%v errored=%v, want true/false", changed, errored)
	}
	got, _ := os.ReadFile(p)
	if !strings.Contains(string(got), brief.EndMarker) || !strings.Contains(string(got), "rule one.") {
		t.Fatalf("managed block not written:\n%s", got)
	}

	// Re-sync is a no-op.
	if changed, _ := briefSyncOne("proj (AGENTS.md)", p, "## Test\n\nrule one.", true); changed {
		t.Error("identical re-sync should report no change (in-sync)")
	}

	// User prose around the block survives an update.
	if err := os.WriteFile(p, []byte("# My Agents\n\nmy prose.\n\n"+string(got)), 0o644); err != nil {
		t.Fatal(err)
	}
	briefSyncOne("proj (AGENTS.md)", p, "## Test\n\nrule TWO.", true)
	updated, _ := os.ReadFile(p)
	if !strings.Contains(string(updated), "my prose.") {
		t.Error("user prose was not preserved across an update")
	}
	if !strings.Contains(string(updated), "rule TWO.") {
		t.Error("updated directive not written")
	}
}

// Dry-run writes nothing but reports the file WOULD change.
func TestBriefSyncOneDryRun(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "GEMINI.md")
	changed, _ := briefSyncOne("proj", p, "## X\n\nrule.", false)
	if !changed {
		t.Error("dry-run on a missing file should report it WOULD change")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("dry-run must not write the file")
	}
}
