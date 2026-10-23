package main

// Existing command APIs and independent wire structs
// make missing projections a semantic failure, never a missing-API compile RED.
import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
)

type opPlanProjectionBudgetWire struct {
	Account         string   `json:"account"`
	Provider        string   `json:"provider"`
	MaxRuns         *int     `json:"max_runs"`
	MaxCostUSD      *float64 `json:"max_cost_usd"`
	HeadroomPercent *int     `json:"headroom_percent"`
	Source          string   `json:"source"`
}

type opPlanProjectionSizingWire struct {
	Budgets               []opPlanProjectionBudgetWire `json:"budgets"`
	RunsPerWeek           int                          `json:"runs_per_week"`
	AssumedCostPerLaneUSD float64                      `json:"assumed_cost_per_lane_usd"`
	OperationBudgetUSD    float64                      `json:"operation_budget_usd"`
}

type opPlanProjectionRouteWire struct {
	MissionRef        string `json:"mission_ref"`
	ConfiguredAgent   string `json:"configured_agent"`
	ConfiguredModel   string `json:"configured_model"`
	ConfiguredAccount string `json:"configured_account"`
	Resolution        string `json:"resolution"`
}

type opPlanProjectionWire struct {
	Plan struct {
		Operation operation.Operation         `json:"operation"`
		Sizing    *opPlanProjectionSizingWire `json:"sizing"`
		Routing   json.RawMessage             `json:"routing"`
		Deferred  []json.RawMessage           `json:"deferred"`
		Staged    bool                        `json:"staged"`
	} `json:"plan"`
}

type opPlanProjectionFixture struct {
	marker        string
	providerCalls *int
}

func opPlanProjectionEnv(t *testing.T) opPlanProjectionFixture {
	t.Helper()
	opDispatchFixtureEnv(t)
	// No git fixture is required. In particular these controls neither depend
	// on an empty global gitconfig nor canonicalize the host's TMPDIR spelling.
	private := t.TempDir()
	marker := filepath.Join(private, "provider-called")
	bin := filepath.Join(private, "provider-refuses")
	quoted := "'" + strings.ReplaceAll(marker, "'", "'\\''") + "'"
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf called > "+quoted+"\nexit 93\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, bin)
	}
	calls := 0
	old := routeRoleProvider
	routeRoleProvider = func(roleRow) (llm.Provider, error) {
		calls++
		return nil, errors.New("synthetic planner must not request a provider")
	}
	t.Cleanup(func() { routeRoleProvider = old })
	return opPlanProjectionFixture{marker: marker, providerCalls: &calls}
}

func opPlanProjectionProject(t *testing.T, agent string, workerRole string) {
	t.Helper()
	dir := opWriteProject(t, "projection", nil, []string{"m-0000000a"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Synthetic projection control\"\nstatus = \"now\"\n")
	// Register currently emits an empty top-level agent declaration even when
	// its minimal writer does not copy Agent. Upsert that declaration instead
	// of adding a duplicate TOML key, then admit the actual registry readback.
	path, err := registry.Register(registry.ProjectConfig{Name: "projection", WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(agent)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	rootAgentCount := 0
	inTable := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inTable = true
		}
		key, _, hasValue := strings.Cut(trimmed, "=")
		if !inTable && hasValue && strings.TrimSpace(key) == "agent" {
			rootAgentCount++
			lines[i] = "agent = " + string(encoded)
		}
	}
	if rootAgentCount > 1 {
		t.Fatal("INVALID fixture: registration already contains duplicate top-level agent declarations")
	}
	data = []byte(strings.Join(lines, "\n"))
	if rootAgentCount == 0 {
		data = append([]byte("agent = "+string(encoded)+"\n"), data...)
	}
	if workerRole != "" {
		encoded, err := json.Marshal(workerRole)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, []byte("\n[roles]\nworker = "+string(encoded)+"\n")...)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	projects, err := registry.Load()
	if err != nil {
		t.Fatalf("INVALID fixture: cannot reload private registration: %v", err)
	}
	if len(projects) != 1 || projects[0].Name != "projection" || projects[0].Agent != agent ||
		projects[0].Roles["worker"] != workerRole {
		t.Fatalf("INVALID fixture: registry did not admit the intended agent/role hints: %+v", projects)
	}
}

func opPlanProjectionNoDispatch(t *testing.T, fixture opPlanProjectionFixture) {
	t.Helper()
	if _, err := os.Stat(fixture.marker); !os.IsNotExist(err) {
		t.Fatalf("provider binary marker must be absent, got %v", err)
	}
	if *fixture.providerCalls != 0 {
		t.Fatalf("planner requested provider routing %d times", *fixture.providerCalls)
	}
	runs, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if len(runs.ListRuns()) != 0 {
		t.Fatalf("preview/stage created AgentRuns: %+v", runs.ListRuns())
	}
	swarms, err := swarm.Open().List()
	if err != nil {
		t.Fatal(err)
	}
	if len(swarms) != 0 {
		t.Fatalf("preview/stage created Swarms: %+v", swarms)
	}
}

func opPlanProjectionRun(t *testing.T, args ...string) (opPlanProjectionWire, string) {
	t.Helper()
	code, out := execVerb(t, append([]string{"op", "plan", "--json"}, args...)...)
	if code != 0 {
		t.Fatalf("INVALID fixture: current op plan failed before projection inspection: %d: %s", code, out)
	}
	var wire opPlanProjectionWire
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatalf("INVALID fixture JSON: %v: %s", err, out)
	}
	if wire.Plan.Operation.ID == "" || wire.Plan.Operation.Status != operation.StatusDraft {
		t.Fatalf("INVALID fixture: expected an ordinary draft operation, got %s", out)
	}
	return wire, out
}

func opPlanProjectionSeedExact(t *testing.T, used float64) {
	t.Helper()
	path := claudeUsageCachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	limits, err := json.Marshal(map[string]any{
		"seven_day": map[string]any{"used_percentage": used, "resets_at": time.Now().Add(48 * time.Hour).Unix()},
	})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := json.Marshal(claudeUsageCache{SchemaVersion: claudeUsageCacheVersion,
		CapturedAt: time.Now().UTC().Format(time.RFC3339), Profile: "default", RateLimits: limits})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, cache, 0o600); err != nil {
		t.Fatal(err)
	}
}

func opPlanProjectionSeedTraffic(t *testing.T, status string) {
	t.Helper()
	row, err := json.Marshal(map[string]any{
		"ts": time.Now().UTC().Format(time.RFC3339), "project": "projection", "session": "synthetic",
		"rate_type": "seven_day", "status": status,
		"resets_at": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339), "overage": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(support.Path("ratelimit.jsonl"), append(row, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpPlanProjectionExistingDraftAndNonDispatchControls(t *testing.T) {
	for _, stage := range []bool{false, true} {
		t.Run(map[bool]string{false: "preview", true: "stage"}[stage], func(t *testing.T) {
			fixture := opPlanProjectionEnv(t)
			opPlanProjectionProject(t, "", "")
			args := []string{}
			if stage {
				args = append(args, "--stage")
			}
			wire, out := opPlanProjectionRun(t, args...)
			if wire.Plan.Staged != stage || wire.Plan.Operation.LaneCount() != 1 {
				t.Fatalf("existing draft behavior changed: %s", out)
			}
			opPlanProjectionNoDispatch(t, fixture)
			ops, err := operation.Open().List()
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if stage {
				want = 1
			}
			if len(ops) != want {
				t.Fatalf("persisted operations=%d want%d", len(ops), want)
			}
			for _, op := range ops {
				if op.ID != wire.Plan.Operation.ID || op.Status != operation.StatusDraft {
					t.Fatalf("only the actual returned draft may be stored: %+v", op)
				}
			}
		})
	}
}

func TestOpPlanProjectionSizingDistinguishesExactTrafficAndAssumption(t *testing.T) {
	for _, tc := range []struct {
		name     string
		used     *float64
		traffic  string
		headroom int
		maxRuns  int
		source   string
		stage    bool
	}{
		{"exact", opPlanProjectionFloat(20), "", 80, 32, "exact (statusLine harvest)", false},
		{"exact_stage", opPlanProjectionFloat(20), "", 80, 32, "exact (statusLine harvest)", true},
		{"exact_zero", opPlanProjectionFloat(100), "", 0, 0, "exact (statusLine harvest)", false},
		{"traffic_warning", nil, "allowed_warning", 15, 6, "weekly traffic light (approaching limit)", false},
		{"traffic_zero", nil, "rejected", 0, 0, "weekly traffic light (limit reached)", false},
		{"assumed", nil, "", 50, 20, "no telemetry -- assuming mid headroom (run a chat/agent or `commandem statusline` to refresh)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := opPlanProjectionEnv(t)
			opPlanProjectionProject(t, "", "")
			if tc.used != nil {
				opPlanProjectionSeedExact(t, *tc.used)
			}
			if tc.traffic != "" {
				opPlanProjectionSeedTraffic(t, tc.traffic)
			}
			if got, source := weeklyHeadroom(); got != tc.headroom || source != tc.source {
				t.Fatalf("INVALID quota fixture delivered %d/%q, want%d/%q", got, source, tc.headroom, tc.source)
			}
			args := []string{"--runs-per-week", "40", "--avg-cost", "1.25", "--budget", "0.05"}
			if tc.stage {
				args = append(args, "--stage")
			}
			wire, out := opPlanProjectionRun(t, args...)
			if wire.Plan.Staged != tc.stage {
				t.Fatalf("staged flag must describe the actual invocation: %s", out)
			}
			opPlanProjectionNoDispatch(t, fixture)
			if wire.Plan.Sizing == nil {
				t.Fatalf("MISSING_SIZING_PROJECTION: real op plan omitted its actual quota inputs: %s", out)
			}
			sizing := wire.Plan.Sizing
			if sizing.RunsPerWeek != 40 || sizing.AssumedCostPerLaneUSD != 1.25 || sizing.OperationBudgetUSD != 0.05 {
				t.Fatalf("planning inputs lost or presented as actual spend: %+v", sizing)
			}
			if len(sizing.Budgets) != 1 {
				t.Fatalf("current planner supplies exactly one provider budget: %+v", sizing.Budgets)
			}
			budget := sizing.Budgets[0]
			if budget.Provider != "claude" || budget.Account != "" || budget.MaxRuns == nil || *budget.MaxRuns != tc.maxRuns ||
				budget.MaxCostUSD != nil || budget.HeadroomPercent == nil || *budget.HeadroomPercent != tc.headroom || budget.Source != tc.source {
				t.Fatalf("actual quota resolution differs from its display projection: %+v", budget)
			}
			if wire.Plan.Operation.TotalBudgetUSD != 0.05 {
				t.Fatalf("operation cap changed: %+v", wire.Plan.Operation)
			}
			wantLanes := 1
			if tc.maxRuns == 0 {
				wantLanes = 0
			}
			if wire.Plan.Operation.LaneCount() != wantLanes {
				t.Fatalf("projection must report the SAME quota inputs used for admission: %s", out)
			}
			for _, stage := range wire.Plan.Operation.Stages {
				for _, lane := range stage.Lanes {
					if lane.EstCostUSD != 1.25 {
						t.Fatalf("lane estimate=%v; want1.25 (operation cap0.05 is not a weekly-fit decision)", lane.EstCostUSD)
					}
				}
			}
			var raw struct {
				Plan struct {
					Sizing struct {
						Budgets []map[string]json.RawMessage `json:"budgets"`
					} `json:"sizing"`
				} `json:"plan"`
			}
			if err := json.Unmarshal([]byte(out), &raw); err != nil {
				t.Fatal(err)
			}
			if len(raw.Plan.Sizing.Budgets) != 1 || string(raw.Plan.Sizing.Budgets[0]["max_cost_usd"]) != "null" ||
				string(raw.Plan.Sizing.Budgets[0]["account"]) != `""` {
				t.Fatalf("absent cost cap and unbound account must remain explicit null/blank: %s", out)
			}
		})
	}
}

func opPlanProjectionFloat(value float64) *float64 { return &value }

func TestOpPlanProjectionRoutesRemainHintsIncludingDeferredCandidates(t *testing.T) {
	for _, tc := range []struct {
		name       string
		agent      string
		workerRole string
		deferred   bool
		stage      bool
	}{
		{"unconfigured", "", "", false, false},
		{"configured_hint", "codex", "claude/fixture-worker-model", false, false},
		{"deferred", "", "", true, false},
		{"staged", "", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := opPlanProjectionEnv(t)
			opPlanProjectionProject(t, tc.agent, tc.workerRole)
			if tc.deferred {
				opPlanProjectionSeedExact(t, 100)
			}
			var args []string
			if tc.stage {
				args = append(args, "--stage")
			}
			wire, out := opPlanProjectionRun(t, args...)
			opPlanProjectionNoDispatch(t, fixture)
			if len(wire.Plan.Routing) == 0 {
				t.Fatalf("MISSING_ROUTING_PROJECTION: configured hints and dispatch-time uncertainty omitted: %s", out)
			}
			var routes []opPlanProjectionRouteWire
			if err := json.Unmarshal(wire.Plan.Routing, &routes); err != nil {
				t.Fatalf("routing projection must be an array: %v: %s", err, out)
			}
			if len(routes) != 1 {
				t.Fatalf("one chosen candidate requires one route projection even when deferred: %s", out)
			}
			route := routes[0]
			if route.MissionRef != "projection@m-0000000a" || route.ConfiguredAgent != tc.agent ||
				route.ConfiguredModel != "" || route.ConfiguredAccount != "" || route.Resolution != "resolved_at_dispatch" {
				t.Fatalf("a configured hint/role must not be promoted into an actual runtime binding: %+v", route)
			}
			var raw []map[string]json.RawMessage
			if err := json.Unmarshal(wire.Plan.Routing, &raw); err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string]string{"configured_agent": tc.agent, "configured_model": "", "configured_account": ""} {
				encoded, err := json.Marshal(want)
				if err != nil {
					t.Fatal(err)
				}
				if string(raw[0][key]) != string(encoded) {
					t.Fatalf("configured hint %s must remain explicitly supplied/blank: %s", key, wire.Plan.Routing)
				}
			}
			if tc.deferred && (wire.Plan.Operation.LaneCount() != 0 || len(wire.Plan.Deferred) != 1) {
				t.Fatalf("INVALID deferred opposite: %s", out)
			}
			if tc.agent == "codex" {
				if wire.Plan.Sizing == nil {
					t.Fatalf("MISSING_SIZING_PROJECTION: %s", out)
				}
				for _, budget := range wire.Plan.Sizing.Budgets {
					if budget.Provider == "codex" {
						t.Fatalf("unsupported provider budget must remain absent, not fabricated zero/free capacity: %+v", budget)
					}
				}
			}
		})
	}
}
