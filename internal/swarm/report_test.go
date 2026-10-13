package swarm

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestSwarmReportVerdictAndTotals(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &Swarm{ID: "sw-test", Name: "Example", CreatedAt: now, Workers: []Worker{
		{ID: "w1", State: WorkerLaunched, Outcome: &Outcome{Phase: "done", Reason: "verified", CostUSD: 2, Turns: 3, InTokens: 11, OutTokens: 7, DurationS: 10, FinishedAt: now.Add(20 * time.Second)}},
		{ID: "w2", State: WorkerLaunched, Outcome: &Outcome{Phase: "done", Graded: "fail", CostUSD: 1, Turns: 2, DurationS: 5}},
		{ID: "w3", State: WorkerLaunched, Outcome: &Outcome{Phase: "killed"}},
		{ID: "w4", State: WorkerPending}, {ID: "w5", State: WorkerRemoved},
	}}
	r := BuildReport(s, nil, nil, false)
	if r.Status != StatusAbandoned || r.Verdict != VerdictPartial || r.WallTimeS != 20 {
		t.Fatalf("header: %+v", r)
	}
	x := r.Totals
	if x.Passed != 1 || x.Failed != 1 || x.Killed != 1 || x.Pending != 1 || x.Removed != 1 || x.Ungraded != 1 || x.CostUSD != 3 || x.Turns != 5 || x.DurationS != 15 || x.InTokens != 11 || x.OutTokens != 7 || x.CostLabel != "estimate" || x.ByState[WorkerLaunched] != 3 {
		t.Fatalf("totals: %+v", x)
	}
	if len(r.Items) < 2 || !r.Workers[0].Ungraded {
		t.Fatalf("missing owner items/ungraded: %+v", r)
	}
	end := now.Add(time.Minute)
	s.EndedAt = &end
	if BuildReport(s, nil, nil, false).WallTimeS != 60 {
		t.Fatal("ended_at must set wall time")
	}
	s.StopRequested = &end
	s.Workers[1].Outcome.Reason = "budget"
	s.Events = []Event{{Kind: EventMergeConflict, Worker: "w1", Detail: "resolved"}, {Kind: EventMergeLanded, Worker: "w1"}, {Kind: EventMergeConflict, Worker: "w2", Detail: "unresolved"}}
	r = BuildReport(s, nil, nil, false)
	items := strings.Join(r.Items, "\n")
	if r.Status != StatusStopped || len(r.Notes) != 1 || !strings.Contains(items, "w2: unresolved merge") || strings.Contains(items, "w1: unresolved merge") || !strings.Contains(items, "budget stop") {
		t.Fatalf("control evidence: %+v", r)
	}
}

func TestSwarmReportPrefersOutcomeSnapshot(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &Swarm{CreatedAt: now, Workers: []Worker{{ID: "w1", RunID: "r1", State: WorkerLaunched, Verify: "test", Branch: "snapshot", Outcome: &Outcome{Phase: "done", Reason: "verified", CostUSD: 2, Turns: 3, Graded: "pass", DiffStat: "snapshot diff"}}}}
	runs := []agents.AgentRun{{RunID: "r1", Phase: agents.Done, Reason: "budget", WorktreeBranch: "live", InTokens: 50}}
	receipts := []agents.Receipt{{RunID: "r1", Reason: "budget", CostUSD: 99, Turns: 40, InTokens: 100, Graded: "fail", Branch: "receipt", DiffStat: "receipt diff", FinishedAt: now.Add(time.Second)}}
	r := BuildReport(s, runs, receipts, false)
	if r.Totals.CostUSD != 2 || r.Verdict != VerdictPass || r.Workers[0].Branch != "snapshot" || r.Workers[0].DiffStat != "snapshot diff" {
		t.Fatalf("snapshot lost: %+v", r)
	}
	s.Workers[0].Outcome = nil
	s.Workers[0].Branch = ""
	r = BuildReport(s, runs, receipts, false)
	if r.Totals.CostUSD != 99 || r.Totals.InTokens != 100 || r.Verdict != VerdictFail || r.Workers[0].Branch != "receipt" || r.Workers[0].Reason != "budget" {
		t.Fatalf("receipt fallback: %+v", r)
	}
	if s.Workers[0].Outcome != nil {
		t.Fatal("BuildReport mutated input")
	}
	r = BuildReport(s, runs, nil, false)
	if r.Workers[0].Branch != "live" || r.Totals.InTokens != 50 || r.Verdict != VerdictFail {
		t.Fatalf("run fallback: %+v", r)
	}
	// Missing receipt fields cannot erase a known unsuccessful stop reason.
	r = BuildReport(s, runs, []agents.Receipt{{RunID: "r1"}}, false)
	if r.Verdict != VerdictFail || r.Workers[0].Reason != "budget" {
		t.Fatalf("lost known run reason: %+v", r)
	}
	for _, tc := range []struct {
		reason  string
		vacuous bool
		want    Verdict
	}{{"verified", false, VerdictPass}, {"verified", true, VerdictFail}, {"sentinel", false, VerdictFail}, {"max_turns", false, VerdictFail}} {
		r = BuildReport(s, runs, []agents.Receipt{{RunID: "r1", Reason: tc.reason, VacuousVerify: tc.vacuous}}, false)
		if r.Verdict != tc.want {
			t.Fatalf("receipt gate reason=%s vacuous=%t: %s", tc.reason, tc.vacuous, r.Verdict)
		}
	}
	runs[0].Phase = agents.Executing
	if BuildReport(s, runs, receipts, false).Status != StatusRunning {
		t.Fatal("live phase must drive status")
	}
}

func TestSwarmReportMarkdown(t *testing.T) {
	s := &Swarm{ID: "sw-test", Name: "Example", Goal: "Deliver", Origin: OriginConduct, PlanRevision: "rev", Template: &TemplateRef{Name: "template", Version: 2, Revision: "pin"}, Synthesis: strings.Repeat("界", 6001), Workers: []Worker{{ID: "w1", Project: "demo", Task: strings.Repeat("界", 281), State: WorkerLaunched, Verify: "check", Agent: "codex", Model: "model", Effort: "high", Outcome: &Outcome{Phase: "done", VacuousVerify: true}}}}
	for i := 0; i < 60; i++ {
		s.Events = append(s.Events, Event{Kind: EventSteered, Detail: "event"})
	}
	r := BuildReport(s, nil, nil, false)
	if len([]rune(r.Workers[0].Task)) != 280 || len(r.Events) != 50 || r.Synthesis != s.Synthesis {
		t.Fatal("report bounds or full synthesis incorrect")
	}
	md := r.Markdown()
	for _, want := range []string{"# Example", "sw-test", "estimate", "vacuous", "codex/model@high", "template", "rev", "(truncated; see --json)", "<details>"} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in markdown", want)
		}
	}
	if strings.Contains(md, "—") || strings.Contains(md, strings.Repeat("界", 6001)) {
		t.Fatal("rendered text not bounded")
	}
}
