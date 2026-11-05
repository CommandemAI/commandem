package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// requireRunnerPlanSandbox skips a runner-path test where the plan turn's OS
// write confinement cannot be enforced. The runner plans under write
// confinement and fails closed without macOS sandbox-exec, so the budget
// accounting these tests assert is never reached on such a platform.
func requireRunnerPlanSandbox(t *testing.T) {
	t.Helper()
	if !sandbox.Available() {
		t.Skip("runner plan turns need OS write confinement (macOS sandbox-exec); without it the plan fails closed before budget accounting")
	}
}

// budgetFakeClaude logs every invocation's argv and reports `cost` per turn. If
// the --max-budget-usd it was handed is below its cost it behaves like claude
// hitting its own budget: an error result and a non-zero exit, with the cost.
func budgetFakeClaude(t *testing.T, cost string) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "args.log")
	bin = filepath.Join(dir, "claude")
	script := "#!/bin/sh\n" +
		`printf '%s\n' "$*" >> ` + log + "\n" +
		`b=""; prev=""; for a in "$@"; do [ "$prev" = "--max-budget-usd" ] && b="$a"; prev="$a"; done` + "\n" +
		`if [ -n "$b" ] && [ "$(awk -v c=` + cost + ` -v b="$b" 'BEGIN{print (c>b)?1:0}')" = 1 ]; then` + "\n" +
		`  printf '%s\n' '{"type":"result","subtype":"error_max_budget_usd","is_error":true,"result":"budget","session_id":"s1","total_cost_usd":` + cost + `}'; exit 1; fi` + "\n" +
		`printf '%s\n' '{"type":"result","subtype":"success","result":"PLAN OR DONE","session_id":"s1","total_cost_usd":` + cost + `}'` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

func budgetArgs(t *testing.T, log string) []string {
	t.Helper()
	b, _ := os.ReadFile(log)
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		for i, a := range f {
			if a == "--max-budget-usd" && i+1 < len(f) {
				out = append(out, f[i+1])
			}
		}
	}
	return out
}

func budgetRun(t *testing.T, store *agents.Store, id string, capUSD, spent float64, phase agents.Phase) *agents.AgentRun {
	t.Helper()
	r := &agents.AgentRun{RunID: id, Project: "role-fixture", Task: "do the thing", Phase: phase, Unattended: true,
		Mode: "plan", MaxBudgetUSD: capUSD, SpentUSD: spent, Plan: "the reviewed plan"}
	if err := store.PutRun(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func lastReceipt(t *testing.T, id string) agents.Receipt {
	t.Helper()
	rs, err := agents.RecentReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(rs) - 1; i >= 0; i-- {
		if rs[i].RunID == id {
			return rs[i]
		}
	}
	t.Fatalf("no receipt for %s", id)
	return agents.Receipt{}
}

// approve --run path (executeRun): the turn is handed what REMAINS of the run
// cap, not the $5 backstop, and the spend is charged to the run.
func TestRunBudgetApprovePassesRemainingAndCharges(t *testing.T) {
	roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0.2")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	r := budgetRun(t, store, "bud-approve", 1, 0.7, agents.AwaitingApproval)
	if err := executeRun(context.Background(), store, r, false); err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := budgetArgs(t, log)
	if len(got) != 1 || got[0] != "0.3000" {
		t.Fatalf("per-turn --max-budget-usd = %v, want [0.3000] (cap 1 minus 0.7 spent)", got)
	}
	reloaded, _ := agents.LoadStore()
	if run := reloaded.GetRun("bud-approve"); run == nil || run.SpentUSD < 0.89 || run.SpentUSD > 0.91 {
		t.Fatalf("spent not charged: %+v", run)
	}
}

// A run that has spent its cap starts no further turn (nothing is spawned),
// and a turn that overruns it stops the run; both name "budget" on the receipt.
func TestRunBudgetStopsAtTheCapAndNamesItOnTheReceipt(t *testing.T) {
	roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0.6")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()

	spentOut := budgetRun(t, store, "bud-spent", 0.5, 0.5, agents.AwaitingApproval)
	if err := executeRun(context.Background(), store, spentOut, false); err == nil {
		t.Fatal("a run with its cap spent must not execute")
	}
	if len(budgetArgs(t, log)) != 0 {
		t.Fatal("a turn was spawned although the cap was spent")
	}
	if got := lastReceipt(t, "bud-spent").Reason; got != "budget" {
		t.Fatalf("receipt reason = %q, want budget", got)
	}

	over := budgetRun(t, store, "bud-over", 0.5, 0, agents.AwaitingApproval)
	if err := executeRun(context.Background(), store, over, false); err == nil {
		t.Fatal("a turn that overruns the cap must fail the run")
	}
	if got := budgetArgs(t, log); len(got) != 1 || got[0] != "0.5000" {
		t.Fatalf("first turn flag = %v", got)
	}
	if rc := lastReceipt(t, "bud-over"); rc.CumulativeUSD < 0.59 || rc.CostUSD > 0.61 {
		t.Fatalf("receipt cost=%v cumulative=%v: cost keeps its per-turn meaning, cumulative_usd carries the total", rc.CostUSD, rc.CumulativeUSD)
	}
	if got := lastReceipt(t, "bud-over").Reason; got != "budget" {
		t.Fatalf("overrun receipt reason = %q, want budget", got)
	}
	if run := func() *agents.AgentRun { s, _ := agents.LoadStore(); return s.GetRun("bud-over") }(); run == nil || run.Reason != "budget" {
		t.Fatalf("run reason: %+v", run)
	}
}

// The runner path: the PLAN turn counts toward the cap, and the execute turn
// is handed only the remainder.
func TestRunBudgetRunnerChargesPlanThenExecuteRemainder(t *testing.T) {
	requireRunnerPlanSandbox(t)
	roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0.4")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	run := budgetRun(t, store, "bud-runner", 1, 0, agents.Planning)
	if !runnerExecuteClaimed(context.Background(), store, run, t.Logf, true, false, "") {
		t.Fatal("not accounted")
	}
	// The plan turn runs under write confinement and cannot append to the
	// fake's log, so its own flag is not observable here (covered by the
	// unit test of the argv rewrite); its CHARGE is: the execute turn is
	// handed 1 - 0.4 and the total reaches 0.8.
	got := budgetArgs(t, log)
	if len(got) != 1 || got[0] != "0.6000" {
		t.Fatalf("execute flag = %v, want [0.6000] (the plan turn counted toward the cap)", got)
	}
	s, _ := agents.LoadStore()
	if r := s.GetRun("bud-runner"); r == nil || r.SpentUSD < 0.79 || r.SpentUSD > 0.81 || r.Phase != agents.Done {
		t.Fatalf("run: %+v", r)
	}
}

func TestRunBudgetRunnerStopsWhenPlanExhaustsTheCap(t *testing.T) {
	requireRunnerPlanSandbox(t)
	roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0.4")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	run := budgetRun(t, store, "bud-runner2", 0.5, 0, agents.Planning)
	runnerExecuteClaimed(context.Background(), store, run, t.Logf, true, false, "")
	// plan spends 0.4 of 0.5; execute is handed 0.1 and its 0.4 overruns.
	if got := budgetArgs(t, log); len(got) != 1 || got[0] != "0.1000" {
		t.Fatalf("flags %v", got)
	}
	if got := lastReceipt(t, "bud-runner2").Reason; got != "budget" {
		t.Fatalf("runner receipt reason = %q, want budget", got)
	}
}

// Absent a cap, nothing changes: the $5 backstop is what claude is handed.
func TestRunBudgetAbsentKeepsTheBackstop(t *testing.T) {
	roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0.2")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	r := budgetRun(t, store, "bud-none", 0, 0, agents.AwaitingApproval)
	if err := executeRun(context.Background(), store, r, false); err != nil {
		t.Fatal(err)
	}
	if got := budgetArgs(t, log); len(got) != 1 || got[0] != agents.MaxBudgetUSD {
		t.Fatalf("flags %v, want [%s]", got, agents.MaxBudgetUSD)
	}
}

func TestEnqueueBudgetFlagValidationAndStorage(t *testing.T) {
	roleFixture(t, "")
	for _, bad := range []string{"0", "-1", "NaN", "5.01", "100", "Inf"} {
		code, out := execVerb(t, "enqueue", "role-fixture", "task", "--max-budget-usd", bad)
		if code != 2 {
			t.Errorf("--max-budget-usd %s: exit %d, want refusal: %s", bad, code, out)
		}
	}
	if code, out := execVerb(t, "enqueue", "role-fixture", "task", "--max-budget-usd", "5.01"); !strings.Contains(out, "can only lower") {
		t.Errorf("above-backstop message: %d %s", code, out)
	}
	if code, out := execVerb(t, "enqueue", "--tag", "x", "task", "--max-budget-usd", "1"); code != 2 || !strings.Contains(out, "one project") {
		t.Errorf("tag/group must refuse the cap: %d %s", code, out)
	}
	if code, out := execVerb(t, "enqueue", "role-fixture", "task", "--max-budget-usd", "1", "--force"); code != 0 {
		t.Fatalf("valid cap refused: %d %s", code, out)
	}
	s, _ := agents.LoadStore()
	runs := s.ListRuns()
	if len(runs) != 1 || runs[0].MaxBudgetUSD != 1 || runs[0].SpentUSD != 0 {
		t.Fatalf("stored: %+v", runs)
	}
	// An uncapped enqueue stores nothing (absent = today's behaviour).
	execVerb(t, "enqueue", "role-fixture", "other task", "--force")
	s, _ = agents.LoadStore()
	for _, r := range s.ListRuns() {
		if r.Task == "other task" && r.MaxBudgetUSD != 0 {
			t.Fatalf("uncapped run carries a cap: %+v", r)
		}
	}
}

func TestRetryPreservesTheRunCapWithAFreshLedger(t *testing.T) {
	src := &agents.AgentRun{RunID: "a", Project: "p", Task: "t", Phase: agents.Failed, MaxBudgetUSD: 1, SpentUSD: 0.9}
	nr, err := retryRunFrom(src, "b", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if nr.MaxBudgetUSD != 1 || nr.SpentUSD != 0 || nr.UnreportedTurns != 0 {
		t.Fatalf("retry: %+v", nr)
	}
}

// THE central failure: a provider that reports no cost must not leave a capped
// run unbounded. The plan turn reports nothing, so the execute turn is refused.
func TestRunBudgetZeroCostFakeClaudeFailsClosedOnTheRunner(t *testing.T) {
	requireRunnerPlanSandbox(t)
	roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	run := budgetRun(t, store, "bud-zero", 1, 0, agents.Planning)
	runnerExecuteClaimed(context.Background(), store, run, t.Logf, true, false, "")
	if n := len(budgetArgs(t, log)); n != 0 {
		t.Fatalf("the execute turn must not start after an unreported plan turn; execute flags seen: %d", n)
	}
	s, _ := agents.LoadStore()
	r := s.GetRun("bud-zero")
	if r == nil || r.Phase != agents.Failed || r.Reason != "budget" || r.UnreportedTurns != 1 || !strings.Contains(r.Err, "could not be tracked") {
		t.Fatalf("run: %+v", r)
	}
	if rc := lastReceipt(t, "bud-zero"); rc.Reason != "budget" || rc.CostUSD != 0 {
		t.Fatalf("receipt: %+v", rc)
	}
}

func TestRunBudgetZeroCostApproveRecordsTheUnreportedTurn(t *testing.T) {
	roleFixture(t, "")
	bin, _ := budgetFakeClaude(t, "0")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	r := budgetRun(t, store, "bud-zero-approve", 1, 0, agents.AwaitingApproval)
	if err := executeRun(context.Background(), store, r, false); err != nil {
		t.Fatal(err)
	}
	s, _ := agents.LoadStore()
	if got := s.GetRun("bud-zero-approve"); got == nil || got.UnreportedTurns != 1 {
		t.Fatalf("the unreported turn must be recorded on the run: %+v", got)
	}
	// A resumed run that already has an unreported turn starts nothing.
	again := budgetRun(t, store, "bud-zero-resume", 1, 0, agents.AwaitingApproval)
	again.UnreportedTurns = 1
	_ = store.PutRun(again)
	if err := executeRun(context.Background(), store, again, false); err == nil {
		t.Fatal("a run with an unreported turn must not start another")
	}
}

func TestEnqueueBudgetRefusesAgentsWhoseCostIsNotTracked(t *testing.T) {
	roleFixture(t, "")
	code, out := execVerb(t, "enqueue", "role-fixture", "task", "--agent", "codex", "--max-budget-usd", "1", "--force")
	if code != 2 || !strings.Contains(out, "not enforceable") {
		t.Fatalf("inert cap accepted: %d %s", code, out)
	}
	s, _ := agents.LoadStore()
	if len(s.ListRuns()) != 0 {
		t.Fatal("a refused enqueue staged a run")
	}
}

func TestEnqueueBudgetRefusesAFailoverToAnUntrackedAgent(t *testing.T) {
	roleFixture(t, "[limits]\non_exhausted = \"failover\"\nfailover = [\"agent:codex\"]\n")
	code, out := execVerb(t, "enqueue", "role-fixture", "task", "--max-budget-usd", "1", "--force")
	if code != 2 || !strings.Contains(out, "limits.failover can switch") {
		t.Fatalf("cap accepted despite a non-claude failover: %d %s", code, out)
	}
	if code, out := execVerb(t, "enqueue", "role-fixture", "task", "--force"); code != 0 {
		t.Fatalf("an uncapped enqueue must still work: %d %s", code, out)
	}
}

// A capped run's receipt records the cap, so a Debrief can show it even when
// the run record no longer carries it (real runs 1793828387 and 1793833529 read
// cap_usd 0 although a $1 cap was in force).
func TestRunBudgetReceiptRecordsTheCap(t *testing.T) {
	roleFixture(t, "")
	bin, _ := budgetFakeClaude(t, "0.2")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	r := budgetRun(t, store, "bud-receipt-cap", 1, 0, agents.AwaitingApproval)
	if err := executeRun(context.Background(), store, r, false); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if rc := lastReceipt(t, "bud-receipt-cap"); rc.BudgetCapUSD != 1 {
		t.Fatalf("receipt cap = %v, want 1", rc.BudgetCapUSD)
	}
}

// A run whose cap cannot be verified (unreadable run_caps.json) is not executed
// under the $5 backstop: approve refuses and spawns nothing.
func TestRunBudgetUnreadableCapsRefuseExecution(t *testing.T) {
	roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0.2")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	r := budgetRun(t, store, "bud-nocaps", 1, 0, agents.AwaitingApproval)
	if err := os.WriteFile(filepath.Join(filepath.Dir(agents.StorePath()), "run_caps.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	store2, _ := agents.LoadStore() // sees the unreadable sidecar
	err := executeRun(context.Background(), store2, r, false)
	if err == nil || !strings.Contains(err.Error(), "cost caps cannot be verified") {
		t.Fatalf("err = %v, want a cap-verification refusal", err)
	}
	if got := budgetArgs(t, log); len(got) != 0 {
		t.Fatalf("a turn was spawned despite unverifiable caps: %v", got)
	}
}

// Review 5: an unverifiable cap file must not burn queued runs for an
// infrastructure fault. The runner leaves them queued, and the problem shows in
// inbox and status where the owner looks.
func TestRunnerKeepsRunsQueuedAndInboxNamesTheCapsProblem(t *testing.T) {
	roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0.2")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	budgetRun(t, store, "bud-queued", 1, 0, agents.Queued)
	if err := os.WriteFile(filepath.Join(filepath.Dir(agents.StorePath()), "run_caps.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if inboxRunCapsItems() == nil || runCapsProblem() == "" {
		t.Fatal("unreadable caps not surfaced to inbox/status")
	}
	done := 0
	called := false
	runnerStep(context.Background(), func(string, ...any) {}, &done, 0, 1, false, false, "",
		func(context.Context, *agents.Store, *agents.AgentRun, func(string, ...any), bool, bool, string) bool {
			called = true
			return true
		})
	if called || len(budgetArgs(t, log)) != 0 {
		t.Fatal("runner started a run while caps were unverifiable")
	}
	if r := (func() *agents.AgentRun { s, _ := agents.LoadStore(); return s.GetRun("bud-queued") })(); r == nil || r.Phase != agents.Queued {
		t.Fatalf("run was not left queued: %+v", r)
	}
}
