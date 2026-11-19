package debrief

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// Shapes copied from key combinations in the real receipts.jsonl (keys and
// values only, no real content). Each is a defect the independent review
// reproduced: a false "passed", or a false "none".
func TestRealShapeGateHonesty(t *testing.T) {
	type c struct {
		name   string
		rc     func(*agents.Receipt)
		run    func(*agents.AgentRun)
		noRun  bool
		state  string
		notSrc string
	}
	cases := []c{
		{name: "verified + tests_restored (1790533226-b608c7edd61b)", rc: func(r *agents.Receipt) { r.Reason = "verified"; r.TestsRestored = 1 }, state: "failed"},
		{name: "outcome gate passed + tests_restored", rc: func(r *agents.Receipt) {
			r.Gate = &gatecontract.GateResult{ContractID: "g", Status: gatecontract.ResultPassed}
			r.TestsRestored = 2
		}, state: "failed"},
		{name: "verified + vacuous flag", rc: func(r *agents.Receipt) { r.Reason = "verified"; r.VacuousVerify = true }, state: "vacuous"},
		{name: "outcome gate passed + vacuous flag", rc: func(r *agents.Receipt) {
			r.Gate = &gatecontract.GateResult{ContractID: "g", Status: gatecontract.ResultPassed}
			r.VacuousVerify = true
		}, state: "vacuous"},
		{name: "verified + graded fail", rc: func(r *agents.Receipt) { r.Reason = "verified"; r.Graded = "fail"; r.GradeDetail = "build" }, state: "failed"},
		{name: "until before turn 1", rc: func(r *agents.Receipt) { r.Reason = "until"; r.Turns = 0 }, state: "unknown"},
		{name: "orchestrate lane max-turns, no stored verify", rc: func(r *agents.Receipt) { r.Reason = "max-turns" },
			run: func(a *agents.AgentRun) { a.Kind = "orchestrate" }, state: "unknown"},
		{name: "max-turns, no run record", rc: func(r *agents.Receipt) { r.Reason = "max-turns" }, noRun: true, state: "unknown"},
		{name: "max-turns, bare run, nothing stored", rc: func(r *agents.Receipt) { r.Reason = "max-turns" }, state: "unknown"},
		{name: "reviewer rejected then sentinel", rc: func(r *agents.Receipt) { r.Reason = "sentinel"; r.VerifyFails = 2 }, state: "none"},
	}
	for _, tc := range cases {
		rc := baseReceipt()
		tc.rc(rc)
		run := baseRun()
		if tc.noRun {
			run = nil
		} else if tc.run != nil {
			tc.run(run)
		}
		d := Build(Inputs{Now: now, Run: run, Receipt: rc})
		if d.Gate.State != tc.state {
			t.Errorf("%s: gate %s/%s (%s), want %s", tc.name, d.Gate.State, d.Gate.Source, d.Gate.Evidence, tc.state)
		}
	}
}
