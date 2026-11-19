package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// activityLanesFixture isolates a support dir and registers two projects: an
// ordinary one and one tagged as an agent-workbench lane
// (workbench.Tag, the same tag `commandem workbench new` stamps), each with
// its own seeded finished-run receipt -- enough to prove the cross-project
// feed excludes the lane by default (Mission m-5289c6cc's audit finding:
// the unscoped feed was leaking lane commits/runs under names like
// "Commandem-claude-integrate").
func activityLanesFixture(t *testing.T) (home, base, lane string) {
	t.Helper()
	home = t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(key, home)
	}
	base, lane = "lanes-base", "lanes-base-claude-worker"
	for _, name := range []struct {
		proj string
		tags []string
	}{
		{base, nil},
		{lane, []string{workbench.Tag}},
	} {
		dir := filepath.Join(home, name.proj)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name.proj, WorkingDir: dir, Tags: name.tags}); err != nil {
			t.Fatal(err)
		}
	}
	var receipts strings.Builder
	for _, name := range []string{base, lane} {
		line, err := json.Marshal(map[string]any{
			"project": name, "kind": "synthetic", "reason": "done",
			"task": name + " receipt canary", "finished_at": "2026-10-20T01:00:00Z",
		})
		if err != nil {
			t.Fatal(err)
		}
		receipts.Write(line)
		receipts.WriteString("\n")
	}
	if err := os.WriteFile(support.Path("receipts.jsonl"), []byte(receipts.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return home, base, lane
}

func activityEventProjects(t *testing.T, out string) []string {
	t.Helper()
	var decoded struct {
		Events []struct {
			Project string `json:"project"`
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode activity --json: %v\nbody: %s", err, out)
	}
	names := make([]string, 0, len(decoded.Events))
	for _, e := range decoded.Events {
		names = append(names, e.Project)
	}
	return names
}

func TestActivityExcludesWorkbenchLanesByDefault(t *testing.T) {
	_, base, lane := activityLanesFixture(t)
	code, out := execVerb(t, "activity", "--json", "--limit", "20")
	if code != 0 {
		t.Fatalf("activity --json exit=%d body=%s", code, out)
	}
	projects := activityEventProjects(t, out)
	if !containsString(projects, base) {
		t.Errorf("base project missing from default feed: %v", projects)
	}
	if containsString(projects, lane) {
		t.Errorf("lane project leaked into default feed: %v", projects)
	}
}

func TestActivityIncludeWorkbenchesOptsLaneBackIn(t *testing.T) {
	_, base, lane := activityLanesFixture(t)
	code, out := execVerb(t, "activity", "--json", "--limit", "20", "--include-workbenches")
	if code != 0 {
		t.Fatalf("activity --json --include-workbenches exit=%d body=%s", code, out)
	}
	projects := activityEventProjects(t, out)
	if !containsString(projects, base) || !containsString(projects, lane) {
		t.Errorf("--include-workbenches must show both projects: %v", projects)
	}
}

// An exact <pattern> naming the lane directly still works -- hiding a lane
// from the DEFAULT cross-project view must never make it unreachable.
func TestActivityExplicitLaneNameStillResolves(t *testing.T) {
	_, _, lane := activityLanesFixture(t)
	code, out := execVerb(t, "activity", lane, "--json", "--limit", "20")
	if code != 0 {
		t.Fatalf("activity <lane> --json exit=%d body=%s", code, out)
	}
	projects := activityEventProjects(t, out)
	if len(projects) == 0 || !containsString(projects, lane) {
		t.Errorf("explicit lane pattern did not resolve: %v (body=%s)", projects, out)
	}
}

// TestMCPToolActivityExcludesWorkbenchLanesByDefault proves the MCP
// commandem_activity tool shares the same default lane exclusion as the
// `activity` CLI verb (both read laneConfigNames/excludeLaneConfigs/
// excludeLaneEvents), and that its include_workbenches argument opts a
// lane back in the same way --include-workbenches does.
func TestMCPToolActivityExcludesWorkbenchLanesByDefault(t *testing.T) {
	_, base, lane := activityLanesFixture(t)

	mcpProjects := func(rawArgs string) []string {
		t.Helper()
		result := mcpToolActivity(json.RawMessage(rawArgs))
		if len(result.Content) == 0 {
			t.Fatalf("empty MCP result for args=%s", rawArgs)
		}
		var decoded struct {
			Events []struct {
				Project string `json:"project"`
			} `json:"events"`
		}
		if err := json.Unmarshal([]byte(result.Content[0].Text), &decoded); err != nil {
			t.Fatalf("decode MCP activity result: %v\nbody=%s", err, result.Content[0].Text)
		}
		names := make([]string, 0, len(decoded.Events))
		for _, e := range decoded.Events {
			names = append(names, e.Project)
		}
		return names
	}

	t.Run("default_excludes_lane", func(t *testing.T) {
		projects := mcpProjects(`{"limit":20}`)
		if !containsString(projects, base) {
			t.Errorf("base project missing from default MCP feed: %v", projects)
		}
		if containsString(projects, lane) {
			t.Errorf("lane project leaked into default MCP feed: %v", projects)
		}
	})
	t.Run("include_workbenches_shows_both", func(t *testing.T) {
		projects := mcpProjects(`{"limit":20,"include_workbenches":true}`)
		if !containsString(projects, base) || !containsString(projects, lane) {
			t.Errorf("include_workbenches must show both projects: %v", projects)
		}
	})
	t.Run("explicit_project_still_resolves", func(t *testing.T) {
		projects := mcpProjects(`{"limit":20,"project":"` + lane + `"}`)
		if !containsString(projects, lane) {
			t.Errorf("explicit project arg did not resolve lane: %v", projects)
		}
	})
}
