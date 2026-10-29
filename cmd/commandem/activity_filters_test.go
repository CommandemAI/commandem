package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// activityTagFixture registers two projects (one carrying the given tag) in
// an isolated support dir, each with a seeded finished-run receipt (reason
// "done" -> significance "feature") so the cross-project feed has something
// to exclude/keep. Mirrors activityLanesFixture's shape, scoped to tag
// exclusion instead of workbench lanes.
func activityTagFixture(t *testing.T, tag string) (plain, tagged string) {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(key, home)
	}
	plain, tagged = "real-project", "project0"
	for _, name := range []struct {
		proj string
		tags []string
	}{
		{plain, nil},
		{tagged, []string{tag}},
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
	for _, name := range []string{plain, tagged} {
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
	return plain, tagged
}

// TestActivityExcludeTagDefaultsToAttentionExcludeTags proves --exclude-tag's
// unset default mirrors attention_exclude_tags (research-fixture), so a
// research-fixture-tagged project drops out of the unscoped feed the same
// way rules.Bucket now excludes it from attention -- the "fixture projects
// also drop out of the unscoped feed" half of Mission m-5289c6cc.
func TestActivityExcludeTagDefaultsToAttentionExcludeTags(t *testing.T) {
	plain, tagged := activityTagFixture(t, "research-fixture")

	code, out := execVerb(t, "activity", "--json", "--limit", "20")
	if code != 0 {
		t.Fatalf("activity --json exit=%d body=%s", code, out)
	}
	projects := activityEventProjects(t, out)
	if !containsString(projects, plain) {
		t.Errorf("plain project missing from default feed: %v", projects)
	}
	if containsString(projects, tagged) {
		t.Errorf("research-fixture-tagged project leaked into default feed: %v", projects)
	}
}

// An explicit <pattern> naming the tagged project directly still works --
// the same "naming a project always shows it" exemption workbench lanes
// already have.
func TestActivityExcludeTagExplicitPatternStillResolves(t *testing.T) {
	_, tagged := activityTagFixture(t, "research-fixture")

	code, out := execVerb(t, "activity", tagged, "--json", "--limit", "20")
	if code != 0 {
		t.Fatalf("activity <tagged> --json exit=%d body=%s", code, out)
	}
	projects := activityEventProjects(t, out)
	if !containsString(projects, tagged) {
		t.Errorf("explicit pattern did not resolve the tagged project: %v (body=%s)", projects, out)
	}
}

// An explicit --exclude-tag overrides the default entirely: naming a
// DIFFERENT tag means the research-fixture-tagged project is no longer
// excluded (it doesn't carry the tag actually passed).
func TestActivityExcludeTagExplicitFlagOverridesDefault(t *testing.T) {
	plain, tagged := activityTagFixture(t, "research-fixture")

	code, out := execVerb(t, "activity", "--json", "--limit", "20", "--exclude-tag", "some-other-tag")
	if code != 0 {
		t.Fatalf("activity --json --exclude-tag exit=%d body=%s", code, out)
	}
	projects := activityEventProjects(t, out)
	if !containsString(projects, plain) || !containsString(projects, tagged) {
		t.Errorf("explicit --exclude-tag naming an unrelated tag should show both projects: %v", projects)
	}
}

// TestActivitySignificanceFilter proves --significance keeps only events
// whose classified significance matches: a receipt with reason "done"
// classifies feature (ClassifySignificance), one with a non-"done" reason
// classifies attention.
func TestActivitySignificanceFilter(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(key, home)
	}
	done, failed := "finished-run", "failed-run"
	for _, name := range []string{done, failed} {
		dir := filepath.Join(home, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatal(err)
		}
	}
	var receipts strings.Builder
	for _, row := range []struct{ project, reason string }{
		{done, "done"},
		{failed, "killed"},
	} {
		line, err := json.Marshal(map[string]any{
			"project": row.project, "kind": "synthetic", "reason": row.reason,
			"task": row.project + " canary", "finished_at": "2026-10-20T01:00:00Z",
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

	code, out := execVerb(t, "activity", "--json", "--limit", "20", "--significance", "attention")
	if code != 0 {
		t.Fatalf("activity --json --significance exit=%d body=%s", code, out)
	}
	projects := activityEventProjects(t, out)
	if containsString(projects, done) {
		t.Errorf("--significance attention should drop the feature-classified finished run: %v", projects)
	}
	if !containsString(projects, failed) {
		t.Errorf("--significance attention should keep the attention-classified killed run: %v", projects)
	}
}

// TestActivityKindFilter proves --kind narrows to the named event kind(s)
// only, using the run/receipt events the other tests already exercise.
func TestActivityKindFilter(t *testing.T) {
	plain, _ := activityTagFixture(t, "research-fixture")

	code, out := execVerb(t, "activity", "--json", "--limit", "20", "--kind", "run")
	if code != 0 {
		t.Fatalf("activity --json --kind exit=%d body=%s", code, out)
	}
	var decoded struct {
		Events []struct {
			Project string `json:"project"`
			Kind    string `json:"kind"`
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\nbody=%s", err, out)
	}
	if len(decoded.Events) == 0 {
		t.Fatalf("expected at least one run event, got none: %s", out)
	}
	for _, e := range decoded.Events {
		if e.Kind != "run" {
			t.Errorf("--kind run leaked a non-run event: %+v", e)
		}
	}
	found := false
	for _, e := range decoded.Events {
		if e.Project == plain {
			found = true
		}
	}
	if !found {
		t.Errorf("expected the plain project's run event to survive --kind run: %v", decoded.Events)
	}

	code, out = execVerb(t, "activity", "--json", "--limit", "20", "--kind", "check")
	if code != 0 {
		t.Fatalf("activity --json --kind check exit=%d body=%s", code, out)
	}
	decoded.Events = nil
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\nbody=%s", err, out)
	}
	if len(decoded.Events) != 0 {
		t.Errorf("--kind check should return no events (no check history seeded): %v", decoded.Events)
	}
}

// TestActivityNewsJSONSignificanceAndKindFilter proves --news-json shares
// the same --significance/--kind flags as the cross-project feed, and that
// its response stays byte-for-byte unfiltered when neither flag is passed.
func TestActivityNewsJSONSignificanceAndKindFilter(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(key, home)
	}
	proj := "news-filter-project"
	dir := filepath.Join(home, proj)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: proj, WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	var receipts strings.Builder
	// Recent (well within Project News' 7-day staleness window), not a fixed
	// past date: a fixed timestamp eventually ages past the window and the
	// fixture would silently stop exercising the significance/kind filters
	// this test actually targets (it would exercise DropStaleRuns instead).
	recent := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	for _, row := range []struct{ reason string }{{"done"}, {"killed"}} {
		line, err := json.Marshal(map[string]any{
			"project": proj, "kind": "synthetic", "reason": row.reason,
			"task": proj + " " + row.reason, "finished_at": recent,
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

	decodeEvents := func(out string) []struct {
		Significance string `json:"significance"`
	} {
		var decoded struct {
			Events []struct {
				Significance string `json:"significance"`
			} `json:"events"`
		}
		if err := json.Unmarshal([]byte(out), &decoded); err != nil {
			t.Fatalf("decode news-json: %v\nbody=%s", err, out)
		}
		return decoded.Events
	}

	code, out := execVerb(t, "activity", proj, "--news-json")
	if code != 0 {
		t.Fatalf("activity --news-json exit=%d body=%s", code, out)
	}
	if got := decodeEvents(out); len(got) != 2 {
		t.Fatalf("unfiltered --news-json should return both receipts, got %d: %s", len(got), out)
	}

	code, out = execVerb(t, "activity", proj, "--news-json", "--significance", "attention")
	if code != 0 {
		t.Fatalf("activity --news-json --significance exit=%d body=%s", code, out)
	}
	got := decodeEvents(out)
	if len(got) != 1 || got[0].Significance != "attention" {
		t.Errorf("--news-json --significance attention should return exactly one attention event, got %+v (body=%s)", got, out)
	}

	code, out = execVerb(t, "activity", proj, "--news-json", "--kind", "check")
	if code != 0 {
		t.Fatalf("activity --news-json --kind check exit=%d body=%s", code, out)
	}
	if got := decodeEvents(out); len(got) != 0 {
		t.Errorf("--news-json --kind check should drop both run events, got %+v (body=%s)", got, out)
	}
}

// TestMCPToolActivityExcludeTagAndFilters proves the MCP commandem_activity
// tool shares the same tri-state exclude_tag default + significance/kind
// filters as the CLI.
func TestMCPToolActivityExcludeTagAndFilters(t *testing.T) {
	plain, tagged := activityTagFixture(t, "research-fixture")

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

	t.Run("default_excludes_research_fixture", func(t *testing.T) {
		projects := mcpProjects(`{"limit":20}`)
		if !containsString(projects, plain) {
			t.Errorf("plain project missing from default MCP feed: %v", projects)
		}
		if containsString(projects, tagged) {
			t.Errorf("research-fixture project leaked into default MCP feed: %v", projects)
		}
	})
	t.Run("explicit_empty_exclude_tag_disables_exclusion", func(t *testing.T) {
		projects := mcpProjects(`{"limit":20,"exclude_tag":[]}`)
		if !containsString(projects, tagged) {
			t.Errorf("explicit empty exclude_tag should show the fixture project: %v", projects)
		}
	})
	t.Run("explicit_project_still_resolves", func(t *testing.T) {
		projects := mcpProjects(`{"limit":20,"project":"` + tagged + `"}`)
		if !containsString(projects, tagged) {
			t.Errorf("explicit project arg did not resolve the tagged project: %v", projects)
		}
	})
}
