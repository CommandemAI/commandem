package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestOpStudyIntentChangesRequireReplan(t *testing.T) {
	for _, change := range []string{"phase", "name", "removed", "new_intent"} {
		t.Run(change, func(t *testing.T) {
			initial := opExperimentHealthyTOML
			if change == "new_intent" {
				initial = ""
			}
			dir, marker := opExperimentFixture(t, initial)
			code, out := execVerb(t, "op", "plan", "--stage", "--json")
			if code != 0 {
				t.Fatalf("stage: %d %s", code, out)
			}
			id := opExperimentDecodePlan(t, out).Plan.Operation.ID
			manifest := registry.ManifestPath(dir)
			raw, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			changed := string(raw)
			switch change {
			case "phase":
				changed = strings.Replace(changed, "execution_phase = \"sample\"", "execution_phase = \"full\"", 1)
			case "name":
				changed = strings.Replace(changed, "name = \"synthetic-study\"", "name = \"different-study\"", 1)
			case "removed":
				changed = strings.Split(changed, "[[experiment]]")[0]
			case "new_intent":
				changed += opExperimentHealthyTOML
			}
			if err := os.WriteFile(manifest, []byte(changed), 0o600); err != nil {
				t.Fatal(err)
			}
			code, out = execVerb(t, "op", "start", id, "--yes", "--json")
			if code == 0 || !strings.Contains(out, "replan") {
				t.Errorf("changed intent must refuse scheduling and require replan: %d %s", code, out)
			}
			opExperimentAssertDraftCount(t, 1)
			opExperimentAssertNoDispatch(t, marker)
		})
	}
}

func TestOpAnonymousAdjustCannotBypassDeclaredStudyIntent(t *testing.T) {
	_, marker := opExperimentFixture(t, opExperimentHealthyTOML)
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("stage: %d %s", code, out)
	}
	id := opExperimentDecodePlan(t, out).Plan.Operation.ID
	code, out = execVerb(t, "op", "adjust", id, "--add-lane", "study-project=synthetic free-text task", "--stage-index", "0", "--json")
	if code != 0 {
		t.Fatalf("existing adjust surface: %d %s", code, out)
	}
	code, out = execVerb(t, "op", "start", id, "--yes", "--json")
	if code == 0 || !strings.Contains(out, "anonymous") {
		t.Errorf("anonymous lane in explicit execution project bypassed admission: %d %s", code, out)
	}
	opExperimentAssertDraftCount(t, 1)
	opExperimentAssertNoDispatch(t, marker)
}

// The direct stage call goes through the real queue/runtime when the check is
// omitted. A temp git fixture is essential: a nongit directory could fail before
// reaching the fake and make a no-call assertion pass for the wrong cause.
func TestOpStudyDispatchRechecksBeforeQueueOnResume(t *testing.T) {
	opDispatchFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	dir := opGitProject(t, "study-project", "\n[op]\nmissions = [\"m-0000000a\"]\n\n"+opExperimentMissionTOML+opExperimentHealthyTOML)
	prereg := filepath.Join(dir, "PREREGISTRATION.md")
	if err := os.WriteFile(prereg, []byte("Synthetic prerequisite; no real experiment.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin, marker := opFakeClaudeNeverCalled(t)
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, bin)
	}
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("stage: %d %s", code, out)
	}
	id := opExperimentDecodePlan(t, out).Plan.Operation.ID
	code, out = execVerb(t, "op", "start", id, "--yes", "--json")
	if code != 0 {
		t.Fatalf("healthy schedule before mutation: %d %s", code, out)
	}
	op, err := operation.Open().Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if op.Status != operation.StatusScheduled {
		t.Fatalf("status=%s; want scheduled", op.Status)
	}
	if err := os.Remove(prereg); err != nil {
		t.Fatal(err)
	}
	lanes, results, err := opDispatchStage(context.Background(), op, 0)
	if err == nil || !strings.Contains(err.Error(), "synthetic-study") {
		t.Errorf("stale study should refuse before queue; lanes=%d results=%d err=%v", len(lanes), len(results), err)
	}
	if len(lanes) != 0 || len(results) != 0 {
		t.Errorf("refusal returned dispatched work: %d %d", len(lanes), len(results))
	}
	opExperimentAssertNoDispatch(t, marker)
}

func TestOpStudyBindingsSurviveStoreAndPlanCopy(t *testing.T) {
	_, marker := opExperimentFixture(t, opExperimentHealthyTOML)
	opRouteFixturePrivateClaudeCatalog(t)
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("stage: %d %s", code, out)
	}
	env := opExperimentDecodePlan(t, out)
	id := env.Plan.Operation.ID
	loaded, err := operation.Open().Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if operation.CurrentSchemaVersion < 2 || loaded.SchemaVersion < 2 {
		t.Errorf("study binding needs newer-schema write protection: const=%d stored=%d", operation.CurrentSchemaVersion, loaded.SchemaVersion)
	}
	if got := len(env.Plan.Operation.Stages[0].Lanes[0].StudyIntents); got != 1 {
		t.Fatalf("planner copy lost intent: %d", got)
	}
	code, out = execVerb(t, "op", "start", id, "--yes", "--json")
	if code != 0 {
		t.Fatalf("healthy schedule: %d %s", code, out)
	}
	loaded, err = operation.Open().Load(id)
	if err != nil {
		t.Fatal(err)
	}
	intents := loaded.Stages[0].Lanes[0].StudyIntents
	if len(intents) != 1 || intents[0].Ref != "study-project::synthetic-study" || intents[0].Phase != "sample" {
		t.Errorf("binding lost on store update: %+v", intents)
	}
	opExperimentAssertNoDispatch(t, marker)
}
