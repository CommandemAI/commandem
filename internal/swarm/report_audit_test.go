package swarm

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// TestWorkerPassedNeedsAcceptanceEvidence: a Done run with no outcome
// snapshot, or with no recorded stop reason, carries no evidence that a
// completion was accepted (a launcher crash before RecordOutcome, a lost
// write). Counting it as a pass inflates the verdict; it is unverified.
func TestWorkerPassedNeedsAcceptanceEvidence(t *testing.T) {
	if WorkerPassed(Worker{ID: "w1", State: WorkerLaunched}, "done") {
		t.Error("done run with no outcome snapshot counted as a pass")
	}
	o := Outcome{Phase: "done"}
	if WorkerPassed(Worker{ID: "w1", State: WorkerLaunched, Outcome: &o}, "done") {
		t.Error("done run with no recorded reason counted as a pass")
	}
}

// TestSwarmReportUnverifiedWorker: the report names that case instead of
// calling it a pass or a failure.
func TestSwarmReportUnverifiedWorker(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &Swarm{ID: "sw-u", CreatedAt: now, Workers: []Worker{
		{ID: "w1", State: WorkerLaunched, RunID: "r1"},
		{ID: "w2", State: WorkerLaunched, Outcome: &Outcome{Phase: "done", Reason: "verified"}},
	}}
	r := BuildReport(s, []agents.AgentRun{{RunID: "r1", Phase: agents.Done}}, nil, false)
	if r.Totals.Passed != 1 || r.Totals.Unverified != 1 || r.Totals.Failed != 0 || r.Verdict != VerdictPartial {
		t.Fatalf("totals=%+v verdict=%s", r.Totals, r.Verdict)
	}
	if !r.Workers[0].Unverified || r.Workers[0].Passed {
		t.Fatalf("worker row: %+v", r.Workers[0])
	}
	if !strings.Contains(strings.Join(r.Items, "\n"), "w1: unverified") {
		t.Fatalf("items: %q", r.Items)
	}
}

// TestSwarmReportGateItemOnlyWhenUnaccepted: a gate that rejected early
// claims but finally accepted the work needs nothing from the owner.
func TestSwarmReportGateItemOnlyWhenUnaccepted(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &Swarm{ID: "sw-g", CreatedAt: now, Workers: []Worker{
		{ID: "w1", State: WorkerLaunched, Verify: "check", Outcome: &Outcome{Phase: "done", Reason: "verified", VerifyFails: 2}},
		{ID: "w2", State: WorkerLaunched, Verify: "check", Outcome: &Outcome{Phase: "done", Reason: "max-turns", VerifyFails: 6}},
	}}
	items := strings.Join(BuildReport(s, nil, nil, false).Items, "\n")
	if strings.Contains(items, "w1: gate") {
		t.Fatalf("accepted worker flagged: %q", items)
	}
	if !strings.Contains(items, "w2: gate") {
		t.Fatalf("rejected worker not flagged: %q", items)
	}
}

// TestSwarmReportWorkerJSONHasNoNestedOutcome: each worker row carries its
// outcome fields once, flattened; the nested copy doubled every row.
func TestSwarmReportWorkerJSONHasNoNestedOutcome(t *testing.T) {
	s := &Swarm{ID: "sw-j", Workers: []Worker{{ID: "w1", State: WorkerLaunched, Outcome: &Outcome{Phase: "done", Reason: "verified", CostUSD: 1}}}}
	b, err := json.Marshal(BuildReport(s, nil, nil, false).Workers[0])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if _, nested := m["outcome"]; nested {
		t.Fatalf("worker row repeats its outcome: %s", b)
	}
	if m["reason"] != "verified" || m["cost_usd"] != 1.0 {
		t.Fatalf("flattened outcome missing: %s", b)
	}
}
