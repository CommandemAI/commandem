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

// Project-level shared planning powers the mirror tests as well as the CLI.
// Keep every receipt/state path private; no standalone AtomicWrite helper may
// bypass the project-wide guidance write policy.
func briefTestProjectSync(t *testing.T, dir, composed string, apply bool) (changed, errored bool) {
	t.Helper()
	plan, err := brief.PlanGuidance(dir, composed, true, true)
	if err != nil {
		return false, true
	}
	for _, target := range plan.Targets {
		changed = changed || target.Changed
	}
	if apply {
		if _, err := plan.Apply(brief.WriteOrigin{Writer: "brief_apply", Trigger: "explicit"}); err != nil {
			return changed, true
		}
	}
	return changed, false
}

func briefTestProjectIsolate(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
}

func TestBriefSyncOneCreatePreserveResync(t *testing.T) {
	briefTestProjectIsolate(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "AGENTS.md")

	// Create.
	changed, errored := briefTestProjectSync(t, dir, "## Test\n\nrule one.", true)
	if !changed || errored {
		t.Fatalf("create: changed=%v errored=%v, want true/false", changed, errored)
	}
	got, _ := os.ReadFile(p)
	if !strings.Contains(string(got), brief.EndMarker) || !strings.Contains(string(got), "rule one.") {
		t.Fatalf("managed block not written:\n%s", got)
	}

	// Re-sync is a no-op.
	if changed, _ := briefTestProjectSync(t, dir, "## Test\n\nrule one.", true); changed {
		t.Error("identical re-sync should report no change (in-sync)")
	}

	// User prose around the block survives an update.
	if err := os.WriteFile(p, []byte("# My Agents\n\nmy prose.\n\n"+string(got)), 0o644); err != nil {
		t.Fatal(err)
	}
	briefTestProjectSync(t, dir, "## Test\n\nrule TWO.", true)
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
	briefTestProjectIsolate(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "GEMINI.md")
	changed, _ := briefTestProjectSync(t, dir, "## X\n\nrule.", false)
	if !changed {
		t.Error("dry-run on a missing file should report it WOULD change")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("dry-run must not write the file")
	}
}
