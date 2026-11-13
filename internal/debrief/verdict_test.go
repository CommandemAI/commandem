package debrief

import (
	"encoding/json"
	"strings"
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

// The frozen `outcome` keeps its older meaning (a passed outcome gate, no
// base run, reads "verified"). The additive trust fields carry the strict
// state from the one rule, so a client never has to read `outcome` as a grade.
func TestReceiptVerdictCarriesTheStrictTrustState(t *testing.T) {
	now := time.Now()
	rc := agents.Receipt{Reason: "done", RunID: "r-9",
		Gate: passedGate(gatecontract.ClaimResult{ClaimID: "c", Status: gatecontract.ResultPassed})}
	v := ReceiptVerdict(rc, now)
	if v.Outcome != "verified" {
		t.Fatalf("frozen outcome changed: %+v", v)
	}
	if v.TrustState != "check_passed_unproven" || v.Trust != "unverified" {
		t.Fatalf("trust = %q/%q, want unverified/check_passed_unproven: %+v", v.Trust, v.TrustState, v)
	}
	if v.TrustLabel != "Check passed, not shown to discriminate" || !strings.Contains(v.KnownBy, "no base arm ran") {
		t.Fatalf("label %q known_by %q", v.TrustLabel, v.KnownBy)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"outcome":"verified"`, `"gate_state":"passed"`, `"gate_source":"outcome_gate"`,
		`"trust":"unverified"`, `"trust_state":"check_passed_unproven"`, `"trust_label":`, `"known_by":`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("verdict JSON %s lacks %s", raw, key)
		}
	}
	// The stop reason "verified" (an in-loop verify command passed) is not a
	// graded check: nothing evaluated the work.
	if v := ReceiptVerdict(agents.Receipt{Reason: "verified", RunID: "r-10"}, now); v.TrustState != "claimed" {
		t.Fatalf("stop reason verified: trust_state = %q, want claimed", v.TrustState)
	}
}

// The human Debrief text never prints the frozen stop reason "verified" as
// the word. It prints the trust label from the one rule; --json keeps the
// machine value and gains an additive trust object.
func TestRenderPrintsTheTrustLabelNotTheStopReason(t *testing.T) {
	rc := baseReceipt()
	rc.Reason, rc.Graded = "verified", "pass"
	d := Build(Inputs{Now: now, Run: baseRun(), Receipt: rc})
	if d.Result.Reason != "verified" {
		t.Fatalf("frozen result.reason changed: %q", d.Result.Reason)
	}
	if d.Trust == nil || d.Trust.TrustState != "check_passed_unproven" || d.Trust.Trust != "unverified" {
		t.Fatalf("trust = %+v, want unverified/check_passed_unproven", d.Trust)
	}
	text := Render(d)
	if strings.Contains(text, "(verified)") || strings.Contains(strings.ToLower(text), "completed (verified") {
		t.Fatalf("text prints the stop reason as the word:\n%s", text)
	}
	for _, want := range []string{"Trust:     Check passed, not shown to discriminate", "How known: project tests, run r-1", "(verify command passed)"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	// No receipt: nothing to grade, and the text says so without a label.
	bare := Build(Inputs{Now: now, Run: baseRun()})
	if bare.Trust != nil {
		t.Fatalf("a run with no receipt got a trust reading: %+v", bare.Trust)
	}
}
