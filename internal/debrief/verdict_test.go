package debrief

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

func TestReceiptVerdict(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		rc   agents.Receipt
		want string
		note bool
	}{
		{"passing verify command is not verified", agents.Receipt{Reason: "verified"}, "unverified", true},
		{"sentinel with no check", agents.Receipt{Reason: "sentinel", CheckKind: "none"}, "unverified", false},
		{"error run", agents.Receipt{Reason: "error"}, "failed", false},
		{"blocked run", agents.Receipt{Reason: "blocked"}, "failed", false},
		{"vacuous verify", agents.Receipt{Reason: "verified", VacuousVerify: true}, "unverified", true},
		{"unrecognised reason", agents.Receipt{Reason: "brand-new"}, "unknown", false},
	}
	for _, c := range cases {
		v := ReceiptVerdict(c.rc, now)
		if v.Outcome != c.want || (v.Note != "") != c.note {
			t.Errorf("%s: got %+v want outcome %s note=%v", c.name, v, c.want, c.note)
		}
	}
}

func TestReceiptVerdictOutcomeGateIsTheOnlyVerified(t *testing.T) {
	now := time.Now()
	gate := func(status gatecontract.ResultStatus) agents.Receipt {
		return agents.Receipt{Reason: "done", Gate: &gatecontract.GateResult{ContractID: "g", Status: status}}
	}
	if v := ReceiptVerdict(gate(gatecontract.ResultRejected), now); v.Outcome != "failed" {
		t.Errorf("rejected gate: %+v", v)
	}
	if v := ReceiptVerdict(gate(gatecontract.ResultVacuous), now); v.Outcome != "unverified" {
		t.Errorf("vacuous gate must not read verified: %+v", v)
	}
	// The verdict and Debrief share one reading: whatever Build says is passed
	// from a non-outcome source must never produce "verified".
	rc := agents.Receipt{Reason: "verified"}
	g := Build(Inputs{Now: now, Receipt: &rc}).Gate
	if g.State != "passed" || g.Source == "outcome_gate" {
		t.Fatalf("test premise: %+v", g)
	}
	if v := ReceiptVerdict(rc, now); v.Outcome == "verified" || v.GateState != g.State || v.GateSource != g.Source {
		t.Errorf("verdict disagrees with Debrief: %+v vs %+v", v, g)
	}
}
