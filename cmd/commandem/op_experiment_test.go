package main

// These tests use literal TOML and existing APIs only. Apply this file first,
// before adding the production caller hook, to obtain semantic REDs rather
// than missing-type compilation failures. All projects/evidence are synthetic.
import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
)

const opExperimentMissionTOML = `[[mission]]
id = "m-0000000a"
title = "Synthetic metadata fixture"
status = "now"
`

const opExperimentHealthyTOML = `
[[experiment]]
name = "synthetic-study"
lifecycle_only = true
mission_id = "m-0000000a"
execution_phase = "sample"
billing_route = "api_credits"
cap_usd = 6
prereg_path = "PREREGISTRATION.md"
[experiment.owner_approval]
date = "2026-10-15"
quote = "Synthetic fixture approval only."
scope = "Synthetic sample, cap 6 USD."
source = "fixture-only"
`

func opExperimentFixture(t *testing.T, study string) (dir, marker string) {
	t.Helper()
	opDispatchFixtureEnv(t)
	bin, marker := opFakeClaudeNeverCalled(t)
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, bin)
	}
	dir = opWriteProject(t, "study-project", nil, []string{"m-0000000a"}, opExperimentMissionTOML+study)
	if err := os.WriteFile(filepath.Join(dir, "PREREGISTRATION.md"), []byte("Synthetic prerequisite fixture. No study is executed.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, marker
}

func opExperimentAssertNoDispatch(t *testing.T, marker string) {
	t.Helper()
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("fake provider marker err=%v; want absent", err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(store.ListRuns()); got != 0 {
		t.Fatalf("AgentRuns=%d; want no dispatched/queued run", got)
	}
}

func opExperimentAssertDraftCount(t *testing.T, want int) {
	t.Helper()
	ops, err := operation.Open().List()
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != want {
		t.Errorf("persisted operations=%d; want %d", len(ops), want)
	}
	for _, op := range ops {
		if op.Status != operation.StatusDraft {
			t.Errorf("persisted status=%s; want draft", op.Status)
		}
	}
}

type opExperimentWireIntent struct {
	Ref   string `json:"ref"`
	Phase string `json:"phase"`
}

type opExperimentWirePlan struct {
	Plan struct {
		Operation struct {
			ID     string `json:"id"`
			Stages []struct {
				Lanes []struct {
					MissionRef   string                   `json:"mission_ref"`
					EstCostUSD   float64                  `json:"est_cost_usd"`
					StudyIntents []opExperimentWireIntent `json:"study_intents"`
				} `json:"lanes"`
			} `json:"stages"`
		} `json:"operation"`
		Warnings []struct {
			Kind   string `json:"Kind"`
			Detail string `json:"Detail"`
		} `json:"warnings"`
	} `json:"plan"`
}

func opExperimentDecodePlan(t *testing.T, out string) opExperimentWirePlan {
	t.Helper()
	var env opExperimentWirePlan
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode real op plan: %v\n%s", err, out)
	}
	if len(env.Plan.Operation.Stages) != 1 || len(env.Plan.Operation.Stages[0].Lanes) != 1 {
		t.Fatalf("fixture selected unexpected lanes: %s", out)
	}
	if got := env.Plan.Operation.Stages[0].Lanes[0].MissionRef; got != "study-project@m-0000000a" {
		t.Fatalf("selected MissionRef=%q", got)
	}
	return env
}

func TestOpPlanExplicitStudyMissingPrerequisites(t *testing.T) {
	cases := []struct{ name, study, remove string }{
		{"missing_prereg", opExperimentHealthyTOML, "PREREGISTRATION.md"},
		{"missing_approval", strings.Split(opExperimentHealthyTOML, "[experiment.owner_approval]")[0], ""},
		{"unknown_route_missing_prereq", `
[[experiment]]
name = "synthetic-study"
lifecycle_only = true
mission_id = "m-0000000a"
execution_phase = "sample"
cap_usd = 0
`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, marker := opExperimentFixture(t, tc.study)
			if tc.remove != "" {
				if err := os.Remove(filepath.Join(dir, tc.remove)); err != nil {
					t.Fatal(err)
				}
			}
			// Prove selection through current production eligibility first.
			candidates, _, err := opCandidates("", "", 0.5)
			if err != nil || len(candidates) != 1 || candidates[0].MissionRef != "study-project@m-0000000a" {
				t.Fatalf("fixture not delivered to planner candidates: %v %+v", err, candidates)
			}
			code, out := execVerb(t, "op", "plan", "--stage", "--json")
			if code == 0 {
				t.Errorf("selected explicit paid/unknown study without prerequisites was admitted; want nonzero refusal: %s", out)
			} else if !strings.Contains(out, "synthetic-study") {
				t.Errorf("refusal lacks study identity: %s", out)
			}
			opExperimentAssertDraftCount(t, 0)
			opExperimentAssertNoDispatch(t, marker)
		})
	}
}

func TestOpPlanExplicitStudyCapAndPreparation(t *testing.T) {
	cases := []struct {
		name, study string
		cost        float64
		binding     bool
		capUnknown  bool
	}{
		{"paid_complete", opExperimentHealthyTOML, 6, true, false},
		{"explicit_zero", strings.Replace(opExperimentHealthyTOML, "cap_usd = 6", "cap_usd = 0", 1), 0, true, false},
		{"cap_unknown", strings.Replace(opExperimentHealthyTOML, "cap_usd = 6\n", "", 1), 0.5, true, true},
		{"unknown_route_complete", strings.Replace(opExperimentHealthyTOML, "billing_route = \"api_credits\"\n", "", 1), 6, true, false},
		{"prepare_unchanged", strings.Replace(strings.Split(opExperimentHealthyTOML, "prereg_path")[0], "execution_phase = \"sample\"", "execution_phase = \"prepare\"", 1), 0.5, false, false},
		{"absent_phase_unchanged", strings.Replace(strings.Split(opExperimentHealthyTOML, "prereg_path")[0], "execution_phase = \"sample\"\n", "", 1), 0.5, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, marker := opExperimentFixture(t, tc.study)
			code, out := execVerb(t, "op", "plan", "--stage", "--json")
			if code != 0 {
				t.Fatalf("healthy/preparation fixture refused: %d %s", code, out)
			}
			env := opExperimentDecodePlan(t, out)
			lane := env.Plan.Operation.Stages[0].Lanes[0]
			if lane.EstCostUSD != tc.cost {
				t.Errorf("EstCostUSD=%v; want %v", lane.EstCostUSD, tc.cost)
			}
			if tc.binding {
				if len(lane.StudyIntents) != 1 || lane.StudyIntents[0].Ref != "study-project::synthetic-study" || lane.StudyIntents[0].Phase != "sample" {
					t.Errorf("study binding=%+v; want exact synthetic study/sample", lane.StudyIntents)
				}
			} else if len(lane.StudyIntents) != 0 {
				t.Errorf("preparation acquired execution intent: %+v", lane.StudyIntents)
			}
			if tc.capUnknown && !strings.Contains(out, "experiment_cap_unknown") {
				t.Errorf("unknown cap was not disclosed: %s", out)
			}
			opExperimentAssertDraftCount(t, 1)
			opExperimentAssertNoDispatch(t, marker)
		})
	}
}

func TestOpStartExplicitStudyRechecksBeforeScheduling(t *testing.T) {
	dir, marker := opExperimentFixture(t, opExperimentHealthyTOML)
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("stage: %d %s", code, out)
	}
	env := opExperimentDecodePlan(t, out)
	id := env.Plan.Operation.ID
	path := filepath.Join(operation.Open().Dir(), id+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "PREREGISTRATION.md")); err != nil {
		t.Fatal(err)
	}
	code, out = execVerb(t, "op", "start", id, "--yes", "--json")
	if code == 0 {
		t.Errorf("start scheduled a study whose prereg disappeared: %s", out)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("refused scheduling changed durable operation bytes/status/events")
	}
	opExperimentAssertNoDispatch(t, marker)
}

func TestOpPlanExplicitStudyRefusedParentDoesNotLoseDependency(t *testing.T) {
	_, marker := opExperimentFixture(t, strings.Split(opExperimentHealthyTOML, "[experiment.owner_approval]")[0])
	opWriteProject(t, "dependent-project", nil, []string{"m-0000000b"}, `[[mission]]
id = "m-0000000b"
title = "Synthetic dependent"
status = "now"
depends_on = ["study-project@m-0000000a"]
`)
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code == 0 {
		t.Errorf("whole plan must refuse; dropping the parent must not admit its dependent: %s", out)
	}
	opExperimentAssertDraftCount(t, 0)
	opExperimentAssertNoDispatch(t, marker)
}
