package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/support"
)

func designFixture(t *testing.T, preference string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_WORKSPACE", "")
	wd := t.TempDir()
	if err := os.WriteFile(filepath.Join(wd, "commandem.toml"), []byte("name = \"DesignFixture\"\nforge = \"none\"\n# preserve this comment\n\n[[phase]]\ntitle = \"First phase\"\nstatus = \"next\"\n\n[[milestone]]\ntitle = \"First goal\"\nstatus = \"next\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "DesignFixture", WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}
	if err := support.SavePreferences(support.Preferences{RoadmapDesign: preference}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wd, "docs"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "docs", "plan.md"), []byte("# Linked design\n\nOriginal body.\n"), 0644); err != nil {
		t.Fatal(err)
	}
	return wd
}
func designRun(t *testing.T, args ...string) string {
	t.Helper()
	code, out := execVerb(t, append([]string{"roadmap", "DesignFixture"}, args...)...)
	if code != 0 {
		t.Fatalf("roadmap %v: exit %d: %s", args, code, out)
	}
	return out
}

type designPayload struct {
	Missions  []roadmap.MissionView  `json:"missions"`
	Campaigns []roadmap.CampaignView `json:"campaigns"`
}

func designJSON(t *testing.T) designPayload {
	t.Helper()
	var got designPayload
	out := designRun(t, "--json")
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return got
}
func TestRoadmapDesignLinkRoundTrip(t *testing.T) {
	wd := designFixture(t, "off")
	designRun(t, "--set", "1", "--design", "docs/plan.md")
	designRun(t, "--set-campaign", "1", "--design", "https://example.com/design")
	got := designJSON(t)
	if got.Missions[0].Design != "docs/plan.md" || got.Missions[0].DesignResolved != filepath.Join(wd, "docs/plan.md") || got.Missions[0].DesignStatus != "draft" {
		t.Fatalf("phase: %+v", got.Missions[0])
	}
	if got.Campaigns[0].Design != "https://example.com/design" || got.Campaigns[0].DesignResolved != got.Campaigns[0].Design {
		t.Fatalf("milestone: %+v", got.Campaigns[0])
	}
	out := designRun(t, "--design", "1")
	if !strings.Contains(out, "# Linked design") || !strings.Contains(out, filepath.Join(wd, "docs/plan.md")) {
		t.Fatal(out)
	}
	raw, err := os.ReadFile(filepath.Join(wd, "commandem.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "# preserve this comment") || strings.Contains(string(raw), "design_status") {
		t.Fatalf("manifest lost comment or stored derived data: %s", raw)
	}
}
func TestRoadmapDesignApproveGate(t *testing.T) {
	designFixture(t, "approve")
	designRun(t, "--set", "1", "--design", "docs/plan.md")
	code, out := execVerb(t, "roadmap", "DesignFixture", "--set", "1", "--status", "now")
	if code == 0 || !strings.Contains(out, "--approve-design") {
		t.Fatalf("draft gate: %d %s", code, out)
	}
	if designJSON(t).Missions[0].Status != "next" {
		t.Fatal("refused mutation changed status")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	code, out = execVerb(t, "roadmap", "DesignFixture", "--set", "1", "--approve-design")
	if code == 0 || !strings.Contains(out, "unattended") {
		t.Fatalf("agent approved: %d %s", code, out)
	}
	if refused, _ := agentSelfGate([]string{"roadmap", "DesignFixture", "--set", "1", "--approve-design=true"}); !refused {
		t.Fatal("argv gate did not refuse")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	designRun(t, "--set", "1", "--approve-design")
	designRun(t, "--set", "1", "--status", "now")
	got := designJSON(t).Missions[0]
	if got.Status != "now" || got.DesignStatus != "approved" {
		t.Fatalf("approved gate: %+v", got)
	}
}
func TestRoadmapDesignEditDemotes(t *testing.T) {
	wd := designFixture(t, "approve")
	designRun(t, "--set", "1", "--design", "docs/plan.md", "--approve-design")
	path := filepath.Join(wd, "docs/plan.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "approved_at:") || !strings.Contains(string(raw), "approved_hash:") {
		t.Fatal("missing approval metadata")
	}
	if err := os.WriteFile(path, append(raw, []byte("An edit.\n")...), 0644); err != nil {
		t.Fatal(err)
	}
	if designJSON(t).Missions[0].DesignStatus != "draft" {
		t.Fatal("edit kept approval")
	}
	designRun(t, "--set", "1", "--status", "now", "--force")
	got := designJSON(t).Missions[0]
	if got.Status != "now" || len(got.Comments) != 1 || got.Comments[0].Text != "moved to now with an unapproved design (--force)" {
		t.Fatalf("force missing audit: %+v", got)
	}
}
func TestRoadmapDesignAutoScaffold(t *testing.T) {
	wd := designFixture(t, "auto")
	designRun(t, "--add", "Ship new design!")
	got := designJSON(t).Missions[1]
	if got.Design != "docs/design-2-ship-new-design.md" || got.DesignStatus != "draft" {
		t.Fatalf("scaffold: %+v", got)
	}
	raw, err := os.ReadFile(filepath.Join(wd, got.Design))
	if err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"Trigger", "Evidence", "Mechanism", "Change", "Verify gate", "Confidence"} {
		if !strings.Contains(string(raw), "## "+section) {
			t.Errorf("missing %s", section)
		}
	}
	designRun(t, "--add-campaign", "Ship the goal")
	ms := designJSON(t).Campaigns[1]
	if ms.Design == "" {
		t.Fatal("milestone missing link")
	}
	if _, err := os.Stat(filepath.Join(wd, ms.Design)); err != nil {
		t.Fatal(err)
	}
	// Explicit off overrides a global auto; existing designs are never deleted.
	path := filepath.Join(wd, "commandem.toml")
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("\n[roadmap]\ndesign = \"off\"\n")...)
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatal(err)
	}
	designRun(t, "--add", "Manual design")
	if designJSON(t).Missions[2].Design != "" {
		t.Fatal("manifest override ignored")
	}
}
