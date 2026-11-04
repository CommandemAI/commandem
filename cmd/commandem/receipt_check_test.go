package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/debrief"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
)

func onlyReceipt(t *testing.T) agents.Receipt {
	t.Helper()
	rs, err := agents.RecentReceipts(10)
	if err != nil || len(rs) != 1 {
		t.Fatalf("receipts=%d err=%v", len(rs), err)
	}
	return rs[0]
}

func wantCheck(t *testing.T, r agents.Receipt, kind, outcome string, labelHas ...string) {
	t.Helper()
	if r.CheckKind != kind || r.CheckOutcome != outcome {
		t.Fatalf("check = %q/%q, want %q/%q (%+v)", r.CheckKind, r.CheckOutcome, kind, outcome, r)
	}
	for _, s := range labelHas {
		if !strings.Contains(r.CheckLabel, s) {
			t.Fatalf("label %q missing %q", r.CheckLabel, s)
		}
	}
}

// runner.go: every receipt write site (plan failed, execute failed, gate
// rejected, verify failed, done) records the check it was configured with.
func TestRunnerReceiptsRecordTheConfiguredCheck(t *testing.T) {
	rejectGate := &gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "needs-change", Revision: "rev-1", Project: "chk", Aggregation: gatecontract.AggregateAll,
		Claims: []gatecontract.CompletionClaim{{ID: "changed", Statement: "changed",
			Checks: []gatecontract.GateCheck{{ID: "diff", Kind: gatecontract.CheckDiff,
				Expected: gatecontract.CheckExpectation{DiffState: gatecontract.DiffChanged}}}}}}
	cases := []struct {
		name, verify string
		gate         *gatecontract.GateContract
		planErr      error
		execErr      error
		kind, out    string
	}{
		{name: "done, no check", kind: "none", out: ""},
		{name: "done, verify passes", verify: "true", kind: "command", out: "passed"},
		{name: "verify rejects", verify: "exit 1", kind: "command", out: "failed"},
		{name: "execute failed", verify: "true", execErr: errors.New("boom"), kind: "command", out: "not_run"},
		{name: "plan failed", verify: "true", planErr: errors.New("nope"), kind: "command", out: "not_run"},
		{name: "plan failed, no check", planErr: errors.New("nope"), kind: "none", out: ""},
		{name: "gate rejects", gate: rejectGate, kind: "gate", out: "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			dir := t.TempDir()
			c := exec.Command("git", "init", "--quiet")
			c.Dir = dir
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			if _, err := registry.Register(registry.ProjectConfig{Name: "chk", WorkingDir: dir}); err != nil {
				t.Fatal(err)
			}
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			run := &agents.AgentRun{RunID: "chk-run", Project: "chk", Task: "t", Phase: agents.Planning, GateContract: tc.gate}
			if tc.gate != nil {
				run.GateContractID, run.GateContractRevision = tc.gate.ID, tc.gate.Revision
			}
			plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
				return "plan", 0, tc.planErr
			}
			execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
				return "out", "s", 0.1, tc.execErr
			}
			runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, tc.verify, plan, execute)
			r := onlyReceipt(t)
			wantCheck(t, r, tc.kind, tc.out)
			if tc.verify != "" {
				wantCheck(t, r, tc.kind, tc.out, tc.verify)
			}
		})
	}
}

// agentq.go (approve and execute): done, and failed by the verify command.
func TestApprovedRunReceiptsRecordTheConfiguredCheck(t *testing.T) {
	for _, tc := range []struct{ name, verify, kind, out string }{
		{"no check", "", "none", ""},
		{"verify passes", "test -f agent-output.txt", "command", "passed"},
		{"verify rejects", "exit 1", "command", "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			approveFixture(t)
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			run := &agents.AgentRun{RunID: "approve-chk", Project: "role-fixture", Task: "t", Plan: "p",
				Phase: agents.AwaitingApproval, Mode: "acceptEdits", VerifyCmd: tc.verify}
			if err := store.PutRun(run); err != nil {
				t.Fatal(err)
			}
			_ = executeRun(context.Background(), store, run, true)
			wantCheck(t, onlyReceipt(t), tc.kind, tc.out, tc.verify)
		})
	}
}

// A fleet worker run with --verify no longer reads "unknown" in debrief, and a
// worker without one reads none, not unknown. Drives the real runAcrossProjects
// (orchestrate.go's fleet write site) with the existing fake-agent fixture.
func TestFleetWorkerReceiptRecordsVerifyAndDebriefSettlesIt(t *testing.T) {
	for _, reject := range []bool{false, true} {
		name := map[bool]string{false: "verify passes", true: "verify rejects"}[reject]
		t.Run(name, func(t *testing.T) {
			results, _, _ := runAddedWorkerFixture(t, false, reject)
			rs, err := agents.RecentReceipts(10)
			if err != nil {
				t.Fatal(err)
			}
			var orig, added *agents.Receipt
			for i := range rs {
				switch rs[i].Project {
				case "original":
					orig = &rs[i]
				case "added":
					added = &rs[i]
				}
			}
			if orig == nil || added == nil {
				t.Fatalf("receipts: %+v", rs)
			}
			wantCheck(t, *orig, "none", "")
			wantOut, wantState := "passed", "passed"
			if reject {
				wantOut, wantState = "failed", "failed"
			}
			wantCheck(t, *added, "command", wantOut, "fixture-project")
			if len(results) != 2 || results[1].Reason == "" {
				t.Fatalf("results %+v", results)
			}
			g := debrief.Build(debrief.Inputs{Now: added.FinishedAt, Receipt: added}).Gate
			if g.State != wantState || g.Source != "verify_command" {
				t.Fatalf("debrief gate = %+v, want %s/verify_command", g, wantState)
			}
			if g := debrief.Build(debrief.Inputs{Now: orig.FinishedAt, Receipt: orig}).Gate; g.State != "none" {
				t.Fatalf("unchecked worker reads %+v", g)
			}
		})
	}
}

func TestReceiptCheckHelpers(t *testing.T) {
	spec := autopilotCheck("go test ./...", "http://127.0.0.1:3000/page?token=secret#frag", "test -f done")
	var r agents.Receipt
	r.SetCheck(spec, spec.OutcomeFor("verified", 0))
	if r.CheckKind != "command,url,until" || r.CheckOutcome != "passed" || strings.Contains(r.CheckLabel, "secret") || strings.Contains(r.CheckLabel, "frag") {
		t.Fatalf("%+v", r)
	}
	if got := autopilotCheck("", "", ""); len(got.Kinds()) != 0 {
		t.Fatal("empty spec must be none")
	}
	_ = os.Stdout
}

// autopilot.go: the bare-autopilot write site, driven through the real verb
// with a fake claude (no network, no spend).
func TestAutopilotReceiptRecordsTheConfiguredCheck(t *testing.T) {
	for _, tc := range []struct {
		name      string
		extra     []string
		kind, out string
		reason    string
	}{
		{"no check", nil, "none", "", "sentinel"},
		{"verify command", []string{"--verify", "true"}, "command", "passed", "verified"},
		{"until command", []string{"--until", "true"}, "until", "passed", "until"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roleFixture(t, "")
			binDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(binDir, "ps"), []byte("#!/bin/sh\nprintf 'fixture-process-start\\n'\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
			t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
			t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
			script := "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"AUTOPILOT_DONE\",\"session_id\":\"s\",\"total_cost_usd\":0.01}'\n"
			bin := filepath.Join(binDir, "claude-fixture")
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
			args := append([]string{"autopilot", "role-fixture", "inspect only", "--yes", "--force", "--seed=false", "--max-turns", "1"}, tc.extra...)
			code, out, diag := roleVerb(t, args...)
			if code != 0 {
				t.Fatalf("exit %d: %s %s", code, out, diag)
			}
			r := onlyReceipt(t)
			if r.Reason != tc.reason {
				t.Fatalf("reason %q want %q", r.Reason, tc.reason)
			}
			wantCheck(t, r, tc.kind, tc.out)
		})
	}
}

// runCheck counts a gate only from a non-nil contract; fleet specs carry the gate.
func TestRunCheckGateNeedsContract(t *testing.T) {
	if k := runCheck(&agents.AgentRun{GateContractID: "ghost"}, "").Kinds(); len(k) != 0 {
		t.Fatalf("id without contract counted: %v", k)
	}
	g := &gatecontract.GateContract{ID: "real"}
	if k := runCheck(&agents.AgentRun{GateContractID: "real", GateContract: g}, "").Kinds(); len(k) != 1 || k[0] != agents.CheckGate {
		t.Fatalf("contract not counted: %v", k)
	}
}

func TestFleetWorkerCheckCarriesGate(t *testing.T) {
	spec := fleetWorkerCheck(acrossRunOpts{gate: &gatecontract.GateContract{ID: "op-gate"}})
	var r agents.Receipt
	r.SetCheck(spec, spec.OutcomeFor("max-turns", 0))
	if r.CheckKind != "gate" || r.CheckOutcome != "not_run" || !strings.Contains(r.CheckLabel, "op-gate") {
		t.Fatalf("gate-only worker recorded %+v", r)
	}
	if k := fleetWorkerCheck(acrossRunOpts{}).Kinds(); len(k) != 0 {
		t.Fatal(k)
	}
}
