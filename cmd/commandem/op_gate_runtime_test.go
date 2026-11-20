package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
)

func opGateFakeProvider(t *testing.T, change bool) (string, string) {
	t.Helper()
	calls := t.TempDir()
	bin := filepath.Join(t.TempDir(), "fake-op-gate-provider")
	script := "#!/bin/sh\nmktemp '" + calls + "/call-XXXXXX' >/dev/null\n"
	if change {
		script += `fname=$(printf '%s\n' "$@" | grep -o 'file-[a-zA-Z0-9]*\.txt' | head -1)` + "\n" + `[ -n "$fname" ] && touch "$fname"` + "\n"
	}
	script += `printf '%s\n' '{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"fake-op-gate-session","total_cost_usd":0.01}'` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, calls
}

func TestOpMissionGateAutoIntegrationUsesOutcome(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	root := opGateFixtureProject(t, "gateauto", "m-0000000a", "file-a.txt", "")
	contract := opGateFixtureContract(t, root, "gateauto", "m-0000000a", "outcome.json", "test -f file-a.txt")
	before := opGateGit(t, root, "rev-parse", "HEAD")
	fake, calls := opGateFakeProvider(t, true)
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	id, _ := opGateStage(t)
	code, out := execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("start outcome-gated op: exit %d: %s", code, out)
	}
	final := opDecodeOperation(t, out)
	if final.Status != operation.StatusFinished || len(final.Stages) != 1 || final.Stages[0].Integration == nil || final.Stages[0].Integration.Status != "passed" {
		t.Errorf("Mission gate RED on healthy trunk and GREEN on lane must auto-integrate: %+v", final)
	} else {
		v := final.Stages[0].Integration.LaneVerdicts
		if len(v) != 1 || !v[0].BaseFailed || !v[0].BranchPassed || !v[0].Eligible {
			t.Errorf("missing honest gate evidence: %+v", v)
		}
		if len(final.Stages[0].Integration.SuiteRuns) != 1 || !final.Stages[0].Integration.SuiteRuns[0].Passed || final.Stages[0].Integration.SuiteRuns[0].Command != "true" {
			t.Errorf("suite must remain the independent healthy check_command: %+v", final.Stages[0].Integration.SuiteRuns)
		}
	}
	var evidence struct {
		Operation struct {
			Stages []struct {
				Integration *struct {
					Verdicts []struct {
						Base   *gatecontract.GateResult `json:"base_gate"`
						Branch *gatecontract.GateResult `json:"branch_gate"`
					} `json:"lane_verdicts"`
				} `json:"integration"`
			} `json:"stages"`
		} `json:"operation"`
	}
	if err := json.Unmarshal([]byte(out), &evidence); err != nil {
		t.Fatal(err)
	}
	if len(evidence.Operation.Stages) != 1 || evidence.Operation.Stages[0].Integration == nil || len(evidence.Operation.Stages[0].Integration.Verdicts) != 1 {
		t.Errorf("missing structured verdict: %s", out)
	} else {
		v := evidence.Operation.Stages[0].Integration.Verdicts[0]
		if v.Base == nil || v.Branch == nil || v.Base.Status != gatecontract.ResultRejected || v.Branch.Status != gatecontract.ResultPassed {
			t.Errorf("typed outcomes must be rejected/passed: %+v", v)
		} else if v.Base.ContractRevision != contract.Revision || v.Branch.ContractRevision != contract.Revision {
			t.Errorf("evaluation replaced the frozen revision: base=%s branch=%s want=%s", v.Base.ContractRevision, v.Branch.ContractRevision, contract.Revision)
		}
	}
	if after := opGateGit(t, root, "rev-parse", "HEAD"); after == before {
		t.Errorf("outcome-gated operation did not actually advance trunk HEAD: %s", after)
	}
	if _, err := os.Stat(filepath.Join(root, "file-a.txt")); err != nil {
		t.Errorf("verified deliverable did not reach trunk: %v", err)
	}
	if n := opCallCount(t, calls); n != 1 {
		t.Errorf("provider called %d times, want 1", n)
	}
}

func TestOpLaneReceiptCarriesDifferentialVerdict(t *testing.T) {
	for _, tc := range []struct {
		name, check string
		verified    bool
	}{
		{"base rejected", "test -f file-a.txt", true},
		{"base passed", "true", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opGateFixtureEnv(t)
			opRouteFixturePrivateClaudeCatalog(t)
			root := opGateFixtureProject(t, "receiptgate", "m-0000000a", "file-a.txt", "")
			opGateFixtureContract(t, root, "receiptgate", "m-0000000a", "outcome.json", tc.check)
			fake, _ := opGateFakeProvider(t, true)
			t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
			id, _ := opGateStage(t)
			code, out := execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json")
			if code != 0 {
				t.Fatalf("op start: %d %s", code, out)
			}
			final := opDecodeOperation(t, out)
			stage := final.Stages[0]
			lane := stage.Lanes[0]
			if lane.RunID == "" || stage.Integration == nil || len(stage.Integration.LaneVerdicts) != 1 {
				t.Fatalf("missing dispatched run or integration verdict: %+v", stage)
			}
			verdict := stage.Integration.LaneVerdicts[0]
			if verdict.BaseFailed != tc.verified || !verdict.BranchPassed {
				t.Fatalf("unexpected verifier arms: %+v", verdict)
			}
			receipts, err := agents.RecentReceiptsStrict(20)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range receiptRows(receipts, time.Now()) {
				if row.RunID != lane.RunID {
					continue
				}
				raw, err := json.Marshal(row)
				if err != nil {
					t.Fatal(err)
				}
				var published struct {
					Operation *struct {
						BaseFailed   bool `json:"base_failed"`
						BranchPassed bool `json:"branch_passed"`
					} `json:"operation_verdict"`
				}
				if err := json.Unmarshal(raw, &published); err != nil {
					t.Fatal(err)
				}
				if published.Operation == nil || published.Operation.BaseFailed != tc.verified || !published.Operation.BranchPassed {
					t.Errorf("receipt missing lane arms: %s", raw)
				}
				showsVerified := row.Verdict.Outcome == "verified" && row.Verdict.TrustState == "verified"
				if showsVerified != tc.verified {
					t.Errorf("Overview would show Verified=%v, want %v: %+v", showsVerified, tc.verified, row.Verdict)
				}
				return
			}
			t.Fatal("no receipt for the Operation lane's run")
		})
	}
}

func TestOpMissionGateMissingIsReviewOnly(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	root := opGateFixtureProject(t, "gatemissing", "m-0000000a", "file-a.txt", "")
	opGateFixtureProject(t, "gatechild", "m-0000000b", "file-b.txt", "gatemissing@m-0000000a")
	before := opGateGit(t, root, "rev-parse", "HEAD")
	fake, calls := opGateFakeProvider(t, true)
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	id, plan := opGateStage(t)
	if !strings.Contains(plan, "vacuous_gate") {
		t.Errorf("plan must disclose that check_command is not a Mission gate: %s", plan)
	}
	opGateAssertVacuityVisible(t, id)
	code, out := execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("start no-gate op: exit %d: %s", code, out)
	}
	final := opDecodeOperation(t, out)
	if len(final.Stages) != 2 || final.Stages[0].Integration == nil || final.Stages[0].Integration.Status != "awaiting_review" {
		t.Errorf("no Mission gate must require review: %+v", final)
	}
	if after := opGateGit(t, root, "rev-parse", "HEAD"); after != before {
		t.Errorf("review-only fallback advanced trunk: %s -> %s", before, after)
	}
	if _, err := os.Stat(filepath.Join(root, "file-a.txt")); !os.IsNotExist(err) {
		t.Errorf("unreviewed file reached primary: %v", err)
	}
	opGateAssertChildPending(t, final, calls)
	opGateAssertVacuityVisible(t, id)
}

func TestOpMissionGateNoOpNeverAdvances(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	root := opGateFixtureProject(t, "gatenoop", "m-0000000a", "file-a.txt", "")
	opGateFixtureContract(t, root, "gatenoop", "m-0000000a", "outcome.json", "test -f file-a.txt")
	opGateFixtureProject(t, "gatechild", "m-0000000b", "file-b.txt", "gatenoop@m-0000000a")
	before := opGateGit(t, root, "rev-parse", "HEAD")
	fake, calls := opGateFakeProvider(t, false)
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	id, _ := opGateStage(t)
	code, out := execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatalf("start no-op op: exit %d: %s", code, out)
	}
	final := opDecodeOperation(t, out)
	opGateAssertChildPending(t, final, calls)
	if len(final.Stages) == 0 || len(final.Stages[0].Lanes) != 1 || final.Stages[0].Lanes[0].State == operation.LaneIntegrated {
		t.Errorf("sentinel without change bypassed Mission gate: %+v", final.Stages)
	}
	if len(final.Stages) != 2 || final.Stages[0].Integration == nil || final.Stages[0].Integration.Status != "awaiting_review" {
		t.Errorf("unmet no-op must retain review evidence: %+v", final.Stages)
	}
	if after := opGateGit(t, root, "rev-parse", "HEAD"); after != before {
		t.Errorf("no-op changed trunk: %s -> %s", before, after)
	}
}
