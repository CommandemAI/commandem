package main

// Candidate RED first. Complete documentary prerequisites must not acquire a
// financial-cap admission regime: invalid cap metadata is a finding and leaves
// the ordinary heuristic estimate in place. This goes through the real CLI.
import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/operation"
)

func TestOpPlanExplicitStudyInvalidCapIsFindingNotAdmissionGate(t *testing.T) {
	for _, tc := range []struct{ name, literal string }{
		{"negative", "-1"},
		{"nan", "nan"},
		{"infinite", "+inf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			study := strings.Replace(opExperimentHealthyTOML, "cap_usd = 6", "cap_usd = "+tc.literal, 1)
			_, marker := opExperimentFixture(t, study)
			code, out := execVerb(t, "op", "plan", "--stage", "--json")
			if code != 0 {
				t.Errorf("complete prerequisites acquired an extra invalid-cap admission gate: %d %s", code, out)
			} else {
				env := opExperimentDecodePlan(t, out)
				lane := env.Plan.Operation.Stages[0].Lanes[0]
				if lane.EstCostUSD != 0.5 {
					t.Errorf("invalid cap estimate=%v; want existing 0.5 heuristic", lane.EstCostUSD)
				}
				if len(lane.StudyIntents) != 1 || lane.StudyIntents[0].Ref != "study-project::synthetic-study" {
					t.Errorf("qualified explicit intent was lost: %+v", lane.StudyIntents)
				}
				if !strings.Contains(out, "invalid_cap") || !strings.Contains(out, "experiment_cap_unknown") {
					t.Errorf("invalid/unknown cap findings were not disclosed: %s", out)
				}
			}
			opExperimentAssertDraftCount(t, 1)
			opExperimentAssertNoDispatch(t, marker)
		})
	}
}

// The real CLI opCandidates emits registered projects, so this is a narrow
// production-helper compatibility opposite rather than a claim that CLI input
// can normally invent an unregistered candidate. It convicts the unnecessary
// extra gate under registry churn/direct already-resolved ordinary input.
func TestOpPrepareOrdinaryUnregisteredCandidateRemainsOrdinary(t *testing.T) {
	opDispatchFixtureEnv(t)
	bin, marker := opFakeClaudeNeverCalled(t)
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, bin)
	}
	candidate := operation.Candidate{Project: "ordinary-project", MissionRef: "ordinary-project@m-0000000a", Title: "Ordinary preparation", EstCostUSD: 0.5}
	got, _, err := opPrepareExperimentCandidates([]operation.Candidate{candidate})
	if err != nil {
		t.Errorf("unbound ordinary candidate gained a registry prerequisite: %v", err)
	} else if len(got) != 1 || got[0].MissionRef != candidate.MissionRef || got[0].EstCostUSD != candidate.EstCostUSD || len(got[0].StudyIntents) != 0 {
		t.Errorf("ordinary candidate was changed: %+v", got)
	}
	opExperimentAssertNoDispatch(t, marker)
}
