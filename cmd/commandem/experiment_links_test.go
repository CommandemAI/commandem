package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workspace"
)

func experimentLinkTestRoadmap() registry.ProjectConfig {
	return registry.ProjectConfig{Missions: []registry.Mission{
		{Id: "m-22222222", Title: "Same display title", Status: "done"},
		{Id: "m-11111111", Title: "Same display title", Status: "now", Campaign: "Goal"},
	}, Campaigns: []registry.Campaign{{Id: "c-11111111", Title: "Goal", Status: "now"}}}
}
func experimentLinkTestRow(project, name string, spend *float64, source string) experiment.LifecycleRow {
	capUSD := 10.0
	return experiment.LifecycleRow{Project: project, CapUSD: &capUSD, SpendUSD: spend,
		Declaration: experiment.Declaration{Name: name, MissionID: "m-11111111", Status: "done", SpendSource: source, BillingRoute: "api_credits"}}
}

func TestExperimentLinksUseStableMissionAndCampaignAndSeparateSpend(t *testing.T) {
	zero, estimate := 0.0, 3.0
	rows := []experiment.LifecycleRow{
		experimentLinkTestRow("A", "zero", &zero, "reported"),
		experimentLinkTestRow("A", "estimated", &estimate, "estimate"),
		experimentLinkTestRow("A", "unknown", nil, ""),
	}
	cfg := experimentLinkTestRoadmap()
	beforeRows, _ := json.Marshal(rows)
	beforeRoadmap, _ := json.Marshal(cfg)
	got := projectExperimentLinks(rows, map[string]registry.ProjectConfig{"A": cfg})
	if len(got.Experiments) != 3 || len(got.Campaigns) != 1 {
		t.Fatalf("projection=%+v", got)
	}
	for _, link := range got.Experiments {
		if link.MissionRef != "A@m-11111111" || link.CampaignID != "c-11111111" || link.Status != "done" {
			t.Fatalf("unstable/rewritten link=%+v", link)
		}
		if !reflect.DeepEqual(link.InspectArgs, []string{"experiment", "--show", link.Ref, "--json"}) {
			t.Fatalf("inspect args=%v", link.InspectArgs)
		}
	}
	sum := got.Campaigns[0].Summary
	if sum.ReportedSpendCount != 1 || sum.EstimatedSpendCount != 1 || sum.UnknownSpendCount != 1 || sum.ReportedSpendUSD != 0 || sum.EstimatedSpendUSD != 3 || sum.StatusCounts["done"] != 3 {
		t.Fatalf("reported/estimated/unknown money conflated: %+v", sum)
	}
	currentRows, _ := json.Marshal(rows)
	currentRoadmap, _ := json.Marshal(cfg)
	if string(beforeRows) != string(currentRows) || string(beforeRoadmap) != string(currentRoadmap) {
		t.Fatal("read projection mutated canonical metadata")
	}
	cfg.Missions[0], cfg.Missions[1] = cfg.Missions[1], cfg.Missions[0]
	reordered := projectExperimentLinks(rows, map[string]registry.ProjectConfig{"A": cfg})
	if !reflect.DeepEqual(got, reordered) {
		t.Fatal("Mission position changed experiment identity")
	}
}

func TestExperimentLinksDoNotGuessMissingOrAmbiguousIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, code  string
		change      func(*registry.ProjectConfig)
		wantMission bool
	}{
		{"missing-mission", "missing_mission_link", func(c *registry.ProjectConfig) { c.Missions = c.Missions[:1] }, false},
		{"duplicate-mission", "ambiguous_mission_link", func(c *registry.ProjectConfig) { c.Missions = append(c.Missions, c.Missions[1]) }, false},
		{"missing-campaign", "missing_campaign_link", func(c *registry.ProjectConfig) { c.Campaigns = nil }, true},
		{"duplicate-title", "ambiguous_campaign_link", func(c *registry.ProjectConfig) {
			c.Campaigns = append(c.Campaigns, registry.Campaign{Id: "c-22222222", Title: "Goal"})
		}, true},
		{"duplicate-campaign-id", "ambiguous_campaign_identity", func(c *registry.ProjectConfig) {
			c.Campaigns = append(c.Campaigns, registry.Campaign{Id: "c-11111111", Title: "Other"})
		}, true},
		{"missing-campaign-id", "ambiguous_campaign_identity", func(c *registry.ProjectConfig) { c.Campaigns[0].Id = "" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := experimentLinkTestRoadmap()
			tc.change(&cfg)
			got := projectExperimentLinks([]experiment.LifecycleRow{experimentLinkTestRow("A", "study", nil, "")}, map[string]registry.ProjectConfig{"A": cfg})
			link := got.Experiments[0]
			found := false
			for _, finding := range link.Findings {
				found = found || finding.Code == tc.code
			}
			if !found || len(got.Campaigns) != 0 || link.CampaignID != "" || (link.MissionRef != "") != tc.wantMission {
				t.Fatalf("guessed association: %+v", got)
			}
		})
	}
	got := projectExperimentLinks([]experiment.LifecycleRow{experimentLinkTestRow("B", "study", nil, "")}, map[string]registry.ProjectConfig{"A": experimentLinkTestRoadmap()})
	if got.Experiments[0].MissionRef != "" {
		t.Fatal("same ID from another project was joined")
	}
}

func TestWeekExperimentCollectorRunsOnceAndPreservesPartialErrors(t *testing.T) {
	collectors := experimentLegacyWeekCollectors()
	calls := 0
	collectors.experiments = func() (experimentLinksProjection, error) {
		calls++
		return experimentLinksProjection{Experiments: []experimentPlanningLink{{Project: "z", Name: "later"}, {Project: "a", Name: "first"}}, SourceErrors: []experiment.FleetManifestError{{Project: "failed", Error: "fixture"}}}, errors.New("fixture metadata unavailable")
	}
	got := gatherWeek(context.Background(), time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC), collectors)
	if calls != 1 || len(got.SourceMS) != 9 {
		t.Fatalf("collector calls=%d timings=%v", calls, got.SourceMS)
	}
	if _, ok := got.SourceMS["experiments"]; !ok {
		t.Fatal("experiment source timing absent")
	}
	if len(got.Experiments) != 2 || got.Experiments[0].Project != "a" || got.SourceErrors["experiments"] != "fixture metadata unavailable" || len(got.ExperimentSourceErrors) != 1 {
		t.Fatalf("partial source hidden: %+v", got)
	}
	if got.ExperimentCampaigns == nil || len(got.Finished) != 0 || len(got.Review) != 0 || len(got.Committed) != 0 {
		t.Fatal("experiments changed receipt/commitment semantics or encoded null")
	}
}

func TestExperimentBoardWorkspaceScopeAndEmptyMessageText(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	experimentLinkFixture(t, "FixtureA")
	b := experimentLinkFixture(t, "FixtureB")
	if err := workspace.Create(workspace.Workspace{Name: "only-a", Projects: []string{"FixtureA"}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_WORKSPACE", "only-a")
	// Other project's source failure must not leak into the scoped projection.
	if err := os.WriteFile(filepath.Join(b, "commandem.toml"), []byte("invalid = ["), 0600); err != nil {
		t.Fatal(err)
	}
	code, text := execVerb(t, "board", "--json")
	if code != 0 {
		t.Fatalf("board delivery failed: %s", text)
	}
	var out struct {
		Experiments []experimentPlanningLink        `json:"experiments"`
		Errors      []experiment.FleetManifestError `json:"experiment_source_errors"`
		Messages    []json.RawMessage               `json:"messages"`
		Notice      string                          `json:"content_notice"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Experiments) != 1 || out.Experiments[0].Project != "FixtureA" || len(out.Errors) != 0 || len(out.Messages) != 0 || out.Notice == "" {
		t.Fatalf("scope/envelope changed: %s", text)
	}
	code, text = execVerb(t, "board", "FixtureA")
	if code != 0 || !strings.Contains(text, "FixtureA::linked-study") || strings.Contains(text, "FixtureB::") {
		t.Fatalf("empty-message branch hid/scoped links incorrectly: %s", text)
	}
	if !strings.Contains(text, "reported $0.00") || !strings.Contains(text, "recorded cap $10.00") {
		t.Fatalf("money source/zero lost in text: %s", text)
	}
}
