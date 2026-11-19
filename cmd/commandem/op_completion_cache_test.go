package main

// Current-API RED: complete a private outcome-gated fake-provider run before
// asking whether its durable completion caches and typed readbacks agree.
import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
)

func TestOpCompletionCachesPersistAfterOutcomeGatedRun(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	root := opGateFixtureProject(t, "cachecomplete", "m-0000000a", "file-a.txt", "")
	contract := opGateFixtureContract(t, root, "cachecomplete", "m-0000000a", "outcome.json", "test -f file-a.txt")
	base := opGateGit(t, root, "rev-parse", "HEAD")
	fake, calls := opGateFakeProvider(t, true)
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, fake)
	}
	id, _ := opGateStage(t)
	draft, err := operation.Open().Load(id)
	if err != nil || draft.Status != operation.StatusDraft || len(draft.Stages) != 1 || len(draft.Stages[0].Lanes) != 1 {
		t.Fatal("INVALID_COMPLETION_DRAFT_PREREQUISITE")
	}
	wantLane := draft.Stages[0].Lanes[0]
	if wantLane.Project != "cachecomplete" || wantLane.MissionRef != "cachecomplete@m-0000000a" || wantLane.RunID != "" || wantLane.State != operation.LanePlanned || wantLane.GateContract == nil || wantLane.GateContract.Revision != contract.Revision {
		t.Fatal("INVALID_COMPLETION_DRAFT_BINDING")
	}

	code, out := execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("INVALID_COMPLETION_EXECUTION: code=%d", code)
	}
	returned := opDecodeOperation(t, out)
	if returned.ID != id || returned.Status != operation.StatusFinished || len(returned.Stages) != 1 || len(returned.Stages[0].Lanes) != 1 {
		t.Fatal("INVALID_COMPLETION_RETURNED_PREREQUISITE")
	}
	finishedStage := returned.Stages[0]
	if finishedStage.Integration == nil || finishedStage.Integration.Status != "passed" || finishedStage.DispatchedAt == nil || finishedStage.EndedAt == nil {
		t.Fatal("INVALID_COMPLETION_INTEGRATION_PREREQUISITE")
	}
	lane := finishedStage.Lanes[0]
	if lane.ID != wantLane.ID || lane.Project != wantLane.Project || lane.MissionRef != wantLane.MissionRef || lane.State != operation.LaneIntegrated || lane.RunID == "" || lane.Branch == "" || lane.Err != "" {
		t.Fatal("INVALID_COMPLETION_LANE_PREREQUISITE")
	}
	verdicts := finishedStage.Integration.LaneVerdicts
	if len(verdicts) != 1 || verdicts[0].LaneID != lane.ID || !verdicts[0].Eligible || !verdicts[0].BaseFailed || !verdicts[0].BranchPassed || verdicts[0].BaseGate == nil || verdicts[0].BranchGate == nil || verdicts[0].BaseGate.Status != gatecontract.ResultRejected || verdicts[0].BranchGate.Status != gatecontract.ResultPassed || verdicts[0].BaseGate.ContractRevision != contract.Revision || verdicts[0].BranchGate.ContractRevision != contract.Revision {
		t.Fatal("INVALID_COMPLETION_HONEST_GATE_PREREQUISITE")
	}
	suite := finishedStage.Integration.SuiteRuns
	if len(suite) != 1 || !suite[0].Passed || suite[0].Command != "true" || opCallCount(t, calls) != 1 {
		t.Fatal("INVALID_COMPLETION_SUITE_OR_PROVIDER_COUNT")
	}
	if after := opGateGit(t, root, "rev-parse", "HEAD"); after == base {
		t.Fatal("INVALID_COMPLETION_TRUNK_NOT_ADVANCED")
	}
	if _, err := os.Stat(filepath.Join(root, "file-a.txt")); err != nil {
		t.Fatal("INVALID_COMPLETION_DELIVERABLE_NOT_LANDED")
	}
	runs, err := agents.LoadStore()
	if err != nil {
		t.Fatal("INVALID_COMPLETION_RUN_STORE")
	}
	run := runs.GetRun(lane.RunID)
	if run == nil || run.RunID != lane.RunID || run.Project != lane.Project || run.MissionRef != lane.MissionRef {
		t.Fatal("INVALID_COMPLETION_EXACT_RUN_BINDING")
	}

	// Fresh Store.Load is deliberately before any read-model command. A read
	// command repairing the cache must not silently satisfy this assertion.
	saved, err := operation.Open().Load(id)
	if err != nil || saved.ID != id || len(saved.Stages) != 1 || len(saved.Stages[0].Lanes) != 1 {
		t.Fatal("INVALID_COMPLETION_FRESH_STORE")
	}
	storedStage := saved.Stages[0]
	storedLane := storedStage.Lanes[0]
	if storedLane.ID != lane.ID || storedLane.RunID != lane.RunID || storedLane.Project != lane.Project || storedLane.MissionRef != lane.MissionRef || storedLane.State != operation.LaneIntegrated || storedStage.Integration == nil || storedStage.Integration.Status != "passed" {
		t.Fatal("INVALID_COMPLETION_PERSISTED_EVIDENCE")
	}
	if operation.Derive(saved, time.Now()) != operation.StatusFinished {
		t.Error("COMPLETION_SAVED_DERIVATION_NOT_FINISHED")
	}
	if saved.Status != operation.StatusFinished {
		t.Errorf("COMPLETION_OPERATION_CACHE_NOT_FINISHED: got=%s", saved.Status)
	}
	if storedStage.Status != operation.StageDone {
		t.Errorf("COMPLETION_STAGE_CACHE_NOT_DONE: got=%s", storedStage.Status)
	}
	if len(operation.ReadyStages(saved)) != 0 {
		t.Error("COMPLETION_HAS_READY_STAGE")
	}
	path := filepath.Join(operation.DefaultDir(), id+".json")
	beforeReadbacks, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("INVALID_COMPLETION_SAVED_BYTES")
	}

	for _, verb := range []string{"show", "report"} {
		readCode, raw := execVerbStdout(t, "op", verb, id, "--json")
		if readCode != 0 {
			t.Fatalf("INVALID_COMPLETION_READBACK: verb=%s code=%d", verb, readCode)
		}
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
			t.Fatal("INVALID_COMPLETION_READBACK_JSON")
		}
		key := "operation"
		if verb == "report" {
			key = "report"
		}
		var value operation.Operation
		if len(envelope[key]) == 0 || json.Unmarshal(envelope[key], &value) != nil || value.ID != id || len(value.Stages) != 1 || len(value.Stages[0].Lanes) != 1 || value.Stages[0].Lanes[0].RunID != lane.RunID {
			t.Fatal("INVALID_COMPLETION_READBACK_IDENTITY")
		}
		if value.Status != operation.StatusFinished {
			t.Errorf("COMPLETION_READBACK_LIFECYCLE_NOT_FINISHED: verb=%s got=%s", verb, value.Status)
		}
		if value.Stages[0].Status != operation.StageDone {
			t.Errorf("COMPLETION_READBACK_STAGE_NOT_DONE: verb=%s got=%s", verb, value.Stages[0].Status)
		}
	}
	readCode, raw := execVerbStdout(t, "op", "status", id, "--json")
	if readCode != 0 {
		t.Fatalf("INVALID_COMPLETION_STATUS_READBACK: code=%d", readCode)
	}
	var statusEnvelope struct {
		Status struct {
			ID          string                  `json:"id"`
			Status      operation.Status        `json:"status"`
			Stages      []operation.StageStatus `json:"stages"`
			ReadyStages json.RawMessage         `json:"ready_stages"`
		} `json:"status"`
	}
	if json.Unmarshal([]byte(raw), &statusEnvelope) != nil || statusEnvelope.Status.ID != id || len(statusEnvelope.Status.Stages) != 1 || len(statusEnvelope.Status.ReadyStages) == 0 {
		t.Fatal("INVALID_COMPLETION_STATUS_SHAPE")
	}
	var ready []int
	if json.Unmarshal(statusEnvelope.Status.ReadyStages, &ready) != nil {
		t.Fatal("INVALID_COMPLETION_READY_SHAPE")
	}
	if statusEnvelope.Status.Status != operation.StatusFinished || statusEnvelope.Status.Stages[0] != operation.StageDone || len(ready) != 0 {
		t.Error("COMPLETION_STATUS_NOT_TERMINAL_WITH_NO_READY")
	}
	afterReadbacks, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(beforeReadbacks, afterReadbacks) {
		t.Fatal("INVALID_COMPLETION_READBACK_MUTATED_SAVED_OPERATION")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("INVALID_COMPLETION_RECORD_MODE")
	}
	t.Log("PREREQUISITES: one private fake called; exact queue/run/lane joined; outcome gate base rejected and branch passed; independent suite passed; trunk advanced; fresh saved operation read; typed show/status/report completed")
}
