package missionstep

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/missiongrade"
	"github.com/CommandemAI/commandem/internal/registry"
)

// The trust word on the Mission card is decided by ONE rule,
// missiongrade.Trust. These tests pin the card against it on the real
// evidence shapes (receipts and operation lane verdicts).
//
// Seen red on unchanged main (bc6e6d1fe) before the rule was wired: a passed
// project test and a passed receipt gate both read "verified" there.

func receiptInput(id string, rec agents.Receipt) Input {
	proj := fixtureProject()
	rec.Project, rec.MissionRef = proj.Name, proj.Name+"@"+id
	return Input{Project: proj, Mission: fixtureMission(id, "now"), Receipts: []agents.Receipt{rec}}
}

func verdictInput(t *testing.T, reason string) Input {
	t.Helper()
	item := fixtureOperationVerdict(t, "m-00000001")
	item.Verdict.Reason = reason
	return operationInput(item)
}

const (
	reasonVerified   = "verified: an approved check passed (verifier outcome: verified)"
	reasonUnapproved = "passed_unapproved: passed a check nobody approved (verifier outcome: passed_unapproved)"
)

func TestPassedProjectTestWithoutVerifierOutcomeIsNotVerified(t *testing.T) {
	got := Derive(receiptInput("m-0000000e", agents.Receipt{RunID: "r-e", Graded: "pass"}))
	if got.Trust == TrustVerified {
		t.Fatalf("a passed project test with no verifier outcome read verified: %+v", got)
	}
	if got.TrustState != string(missiongrade.TrustStateCheckPassedUnproven) || got.Trust != TrustUnverified {
		t.Fatalf("state/trust = %q/%q, want check_passed_unproven/unverified", got.TrustState, got.Trust)
	}
	if got.Step != StepVerify || got.Source != SourceProjectTests {
		t.Fatalf("step/source = %s/%s, want verify/project_tests (a check did run and pass)", got.Step, got.Source)
	}
	for _, want := range []string{"project tests", "run r-e", "no base arm ran"} {
		if !strings.Contains(got.KnownBy, want) {
			t.Errorf("known_by %q does not name %q", got.KnownBy, want)
		}
	}
}

func TestPassedReceiptGateWithoutBaseArmIsNotVerified(t *testing.T) {
	got := Derive(receiptInput("m-0000000c", agents.Receipt{RunID: "r-c",
		Gate: &gatecontract.GateResult{Status: gatecontract.ResultPassed, ContractID: "ship-it"}}))
	if got.Trust == TrustVerified {
		t.Fatalf("a passed receipt gate with no base arm read verified: %+v", got)
	}
	if got.TrustState != string(missiongrade.TrustStateCheckPassedUnproven) {
		t.Fatalf("state = %q, want check_passed_unproven", got.TrustState)
	}
	for _, want := range []string{"outcome gate ship-it", "run r-c", "no base arm ran"} {
		if !strings.Contains(got.KnownBy, want) {
			t.Errorf("known_by %q does not name %q", got.KnownBy, want)
		}
	}
}

func TestDiscriminatingVerifierPassIsVerified(t *testing.T) {
	got := Derive(verdictInput(t, reasonVerified))
	if got.Trust != TrustVerified || got.TrustState != string(missiongrade.TrustStateVerified) || got.Source != SourceGate {
		t.Fatalf("a verifier-verified lane (red on base, green on work, approved) did not read verified: %+v", got)
	}
	for _, want := range []string{"outcome gate mission-outcome", "op recorded-op stage 0 lane s0-l0", "failed on base", "passed on work", "check mission-outcome"} {
		if !strings.Contains(got.KnownBy, want) {
			t.Errorf("known_by %q does not name %q", got.KnownBy, want)
		}
	}
	if got.TrustLabel != "Verified by an approved check" || !got.CheckApproved {
		t.Errorf("label %q approved %v, want the approved mark", got.TrustLabel, got.CheckApproved)
	}
	if !strings.Contains(got.KnownBy, "approval not confirmed") {
		t.Errorf("known_by %q hides that no approval proof exists yet", got.KnownBy)
	}
}

// Owner decision 2026-11-13: "Verified = fails on base, passes on work;
// approval optional". A sound lane verdict records both arms as typed gate
// results (base rejected, branch passed; operationVerdictProblem refuses
// anything less), so it is the discriminating evidence itself and reads
// verified with or without a verifier outcome tag. Approval is only a mark.
func TestDiscriminatingPassIsVerifiedWithoutApproval(t *testing.T) {
	for name, reason := range map[string]string{"no verifier outcome": "", "passed_unapproved": reasonUnapproved} {
		got := Derive(verdictInput(t, reason))
		if got.Trust != TrustVerified || got.TrustState != string(missiongrade.TrustStateVerified) {
			t.Fatalf("%s: %s/%s, want verified/verified", name, got.Trust, got.TrustState)
		}
		if got.CheckApproved || got.TrustLabel != "Verified by check" {
			t.Errorf("%s: approved %v label %q, want the unapproved verified label", name, got.CheckApproved, got.TrustLabel)
		}
		for _, want := range []string{"failed on base", "passed on work", "check "} {
			if !strings.Contains(got.KnownBy, want) {
				t.Errorf("%s: known_by %q does not say %q", name, got.KnownBy, want)
			}
		}
	}
	if kb := Derive(verdictInput(t, "")).KnownBy; !strings.Contains(kb, "no verifier outcome is recorded") {
		t.Errorf("known_by %q does not say no verifier outcome exists", kb)
	}
}

func TestVerifierProblemOutcomesEachHaveTheirOwnState(t *testing.T) {
	seen := map[string]string{}
	for outcome, reason := range map[string]string{
		"tampered":           "branch_gate_tampered: check files changed (verifier outcome: tampered)",
		"could_not_run":      "branch_gate_infrastructure-error: tool missing (verifier outcome: could_not_run)",
		"not_discriminating": "vacuous_gate: base arm passed (verifier outcome: not_discriminating)",
	} {
		got := Derive(verdictInput(t, reason))
		if got.TrustState != outcome {
			t.Errorf("%s: trust_state = %q, want its own named state", outcome, got.TrustState)
		}
		if got.Trust != TrustIntegrityWarning {
			t.Errorf("%s: trust = %q, want integrity_warning (the card word is unchanged)", outcome, got.Trust)
		}
		if prior, dup := seen[got.TrustLabel]; dup || got.TrustLabel == "" {
			t.Errorf("%s shares label %q with %s (or it is empty)", outcome, got.TrustLabel, prior)
		}
		seen[got.TrustLabel] = outcome
		if !strings.Contains(got.KnownBy, "op recorded-op stage 0 lane s0-l0") {
			t.Errorf("%s: known_by %q does not name the lane", outcome, got.KnownBy)
		}
	}
}

// TestTrustMappingTable pins the whole mapping from evidence to the card
// word, the named state and the "how it is known" text.
func TestTrustMappingTable(t *testing.T) {
	gate := func(s gatecontract.ResultStatus) agents.Receipt {
		return agents.Receipt{RunID: "r-1", Gate: &gatecontract.GateResult{Status: s, ContractID: "ship-it"}}
	}
	done := func(in Input, comments bool) Input {
		in.Mission.Status = "done"
		in.EarliestTrailerAt = fixtureCutoff
		if comments {
			in.Mission.Comments = []registry.MissionComment{{At: "2026-06-01T00:00:00Z"}}
		}
		return in
	}
	bare := Input{Project: fixtureProject(), Mission: fixtureMission("m-00000001", "now")}
	landed := bare
	landed.Land = LandInfo{Landed: true, SHA: "1a2b3c4d5e6f"}

	cases := []struct {
		name               string
		in                 Input
		state, trust, step string
		knownBy            string
	}{
		{"verifier verified", verdictInput(t, reasonVerified), "verified", TrustVerified, StepVerify, "the check is approved (approval not confirmed)"},
		{"verifier passed_unapproved", verdictInput(t, reasonUnapproved), "verified", TrustVerified, StepVerify, "the check is not approved"},
		{"discriminating pass, no verifier outcome", verdictInput(t, ""), "verified", TrustVerified, StepVerify, "no verifier outcome is recorded"},
		{"verifier tampered", verdictInput(t, "branch_gate_tampered: x (verifier outcome: tampered)"), "tampered", TrustIntegrityWarning, StepBuild, "was changed"},
		{"verifier could_not_run", verdictInput(t, "baseline_gate_infrastructure-error: x (verifier outcome: could_not_run)"), "could_not_run", TrustIntegrityWarning, StepBuild, "could not run"},
		{"verifier no_check", verdictInput(t, "vacuous_gate: x (verifier outcome: no_check)"), "no_check", TrustIntegrityWarning, StepBuild, "no check of the Mission's own"},
		{"verifier not_discriminating", verdictInput(t, "vacuous_gate: x (verifier outcome: not_discriminating)"), "not_discriminating", TrustIntegrityWarning, StepBuild, "passes without the change"},
		{"verifier needs_person", verdictInput(t, "branch_gate_inconclusive: x (verifier outcome: needs_person)"), "needs_person", TrustIntegrityWarning, StepBuild, "manual review"},
		{"verifier failed", verdictInput(t, "branch_gate_rejected: x (verifier outcome: failed)"), "failed", TrustFailed, StepBuild, "rejected on the work arm"},
		{"refused verdict, no outcome", verdictInput(t, "branch_gate_infrastructure-error: checked HEAD moved"), "record_untrusted", TrustIntegrityWarning, StepBuild, "integrator refused"},
		{"receipt gate passed", receiptInput("m-00000001", gate(gatecontract.ResultPassed)), "check_passed_unproven", TrustUnverified, StepVerify, "no base arm ran"},
		{"receipt gate rejected", receiptInput("m-00000001", gate(gatecontract.ResultRejected)), "failed", TrustFailed, StepBuild, "rejected on the work arm"},
		{"receipt gate vacuous", receiptInput("m-00000001", gate(gatecontract.ResultVacuous)), "not_discriminating", TrustIntegrityWarning, StepBuild, "passes without the change"},
		{"receipt gate tampered", receiptInput("m-00000001", gate(gatecontract.ResultTampered)), "tampered", TrustIntegrityWarning, StepBuild, "was changed"},
		{"receipt gate infrastructure error", receiptInput("m-00000001", gate(gatecontract.ResultInfrastructureError)), "could_not_run", TrustIntegrityWarning, StepBuild, "could not run"},
		{"receipt gate inconclusive", receiptInput("m-00000001", gate(gatecontract.ResultInconclusive)), "needs_person", TrustIntegrityWarning, StepBuild, "inconclusive"},
		{"project tests passed", receiptInput("m-00000001", agents.Receipt{RunID: "r-1", Graded: "pass"}), "check_passed_unproven", TrustUnverified, StepVerify, "no base arm ran"},
		{"project tests failed", receiptInput("m-00000001", agents.Receipt{RunID: "r-1", Graded: "fail"}), "failed", TrustFailed, StepBuild, "rejected on the work arm"},
		{"project tests vacuous", receiptInput("m-00000001", agents.Receipt{RunID: "r-1", Graded: "pass", VacuousVerify: true}), "not_discriminating", TrustIntegrityWarning, StepBuild, "diff was empty"},
		{"project tests with restored test files", receiptInput("m-00000001", agents.Receipt{RunID: "r-1", Graded: "pass", TestsRestored: 2}), "tampered", TrustIntegrityWarning, StepBuild, "test file"},
		{"run with no check", receiptInput("m-00000001", agents.Receipt{RunID: "r-1"}), "claimed", TrustUngated, StepBuild, "run r-1 names this Mission; no check evaluated it"},
		{"landed commit with no check", landed, "claimed", TrustUngated, StepLand, "commit 1a2b3c4 on the default branch names this Mission"},
		{"nothing", bare, "unknown", TrustUnknown, StepShape, "no run, receipt, lane or commit"},
		{"declared done, recent", done(bare, true), "declared_done", TrustUnverified, StepShape, "status was set to done"},
		{"declared done, predates tracking", done(bare, false), "legacy", TrustLegacy, StepShape, "before this project recorded Missions"},
		{"declared done over a verified lane", done(verdictInput(t, reasonVerified), true), "declared_done", TrustUnverified, StepVerify, "status was set to done"},
	}
	covered := map[string]bool{}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Derive(c.in)
			if got.TrustState != c.state || got.Trust != c.trust || got.Step != c.step {
				t.Fatalf("state/trust/step = %q/%q/%q, want %q/%q/%q (%+v)", got.TrustState, got.Trust, got.Step, c.state, c.trust, c.step, got)
			}
			if !strings.Contains(got.KnownBy, c.knownBy) {
				t.Errorf("known_by %q does not contain %q", got.KnownBy, c.knownBy)
			}
			if got.TrustLabel == "" || got.Why == "" {
				t.Errorf("label or why is empty: %+v", got)
			}
			if (got.Trust == TrustVerified) != (c.state == "verified") {
				t.Errorf("the card word verified must appear only for state verified: %+v", got)
			}
			if strings.Contains(strings.ToLower(got.Why+got.TrustLabel), "verified") && c.state != "verified" {
				t.Errorf("state %s prints the word verified: why=%q label=%q", c.state, got.Why, got.TrustLabel)
			}
		})
		covered[c.state] = true
	}
	for _, s := range missiongrade.AllTrustStates() {
		if !covered[s] {
			t.Errorf("state %q has no row in the mapping table", s)
		}
	}
}

// A weaker pass never hides a problem with other evidence for the Mission.
func TestUnprovenPassDoesNotHideAProblem(t *testing.T) {
	in := verdictInput(t, "branch_gate_tampered: x (verifier outcome: tampered)")
	in.Receipts = []agents.Receipt{{Project: "demo", MissionRef: "demo@m-00000001", RunID: "r-1", Graded: "pass"}}
	got := Derive(in)
	if got.TrustState != "tampered" || got.Trust != TrustIntegrityWarning {
		t.Fatalf("a passing project test hid a tampered check: %+v", got)
	}
	if !strings.Contains(strings.Join(got.Reasons, "|"), "project tests passed") {
		t.Errorf("the passing project test was dropped from reasons: %v", got.Reasons)
	}
}

// ReceiptTrust is what a receipt row shows (queue --receipts --json
// verdict.trust_state, the weekly review's receipt). It must agree with the
// card for the same receipt, so no surface holds a second rule.
func TestReceiptTrustAgreesWithTheCard(t *testing.T) {
	cases := []struct {
		name  string
		rec   agents.Receipt
		state missiongrade.TrustState
	}{
		{"passed gate, no base arm", agents.Receipt{RunID: "r-1", Reason: "done",
			Gate: &gatecontract.GateResult{Status: gatecontract.ResultPassed, ContractID: "ship-it"}},
			missiongrade.TrustStateCheckPassedUnproven},
		{"passed project tests", agents.Receipt{RunID: "r-2", Reason: "done", Graded: "pass"},
			missiongrade.TrustStateCheckPassedUnproven},
		{"stop reason verified, nothing graded", agents.Receipt{RunID: "r-3", Reason: "verified"},
			missiongrade.TrustStateClaimed},
		{"vacuous verify", agents.Receipt{RunID: "r-4", Reason: "verified", VacuousVerify: true},
			missiongrade.TrustStateNotDiscriminating},
		{"restored tests", agents.Receipt{RunID: "r-5", Reason: "done", Graded: "pass", TestsRestored: 2},
			missiongrade.TrustStateTampered},
		{"rejected gate", agents.Receipt{RunID: "r-6", Reason: "done",
			Gate: &gatecontract.GateResult{Status: gatecontract.ResultRejected}},
			missiongrade.TrustStateFailed},
	}
	for _, c := range cases {
		got := ReceiptTrust(c.rec)
		if got.State != c.state {
			t.Errorf("%s: state = %s, want %s", c.name, got.State, c.state)
		}
		if got.State == missiongrade.TrustStateVerified || got.Card == TrustVerified {
			t.Errorf("%s: a receipt alone read verified: %+v", c.name, got)
		}
		if got.Label == "" || got.KnownBy == "" || !strings.Contains(got.KnownBy, "run "+c.rec.RunID) {
			t.Errorf("%s: label %q known_by %q must be set and name the run", c.name, got.Label, got.KnownBy)
		}
		if c.state == missiongrade.TrustStateClaimed {
			continue // the card words a no-check Mission differently; state is compared below
		}
		card := Derive(receiptInput("m-0000000f", c.rec))
		if card.TrustState != string(got.State) || card.Trust != got.Card || card.TrustLabel != got.Label {
			t.Errorf("%s: card %s/%s/%q disagrees with receipt %s/%s/%q", c.name,
				card.TrustState, card.Trust, card.TrustLabel, got.State, got.Card, got.Label)
		}
	}
}

// An untagged lane verdict (written before the verifier tagged outcomes)
// whose base arm "rejected" only because the command could not start is not
// red on the base: exit 126 (not executable), 127 (not found) or a negative
// exit (killed by a signal) says nothing about the unchanged project. It
// reads could_not_run, never verified. A tagged verdict is left to the
// verifier, which already applied the same test.
func TestUntaggedBaseArmThatCouldNotRunIsNotRed(t *testing.T) {
	for _, exit := range []int{126, 127, -1} {
		in := verdictInput(t, "")
		item := in.VerdictByMission["demo@m-00000001"][0]
		code := exit
		item.Verdict.BaseGate.Claims[0].Checks[0].ExitCode = &code
		in.VerdictByMission["demo@m-00000001"][0] = item
		got := Derive(in)
		if got.Trust == TrustVerified || got.TrustState != string(missiongrade.TrustStateCouldNotRun) {
			t.Fatalf("base arm exit %d: %s/%s, want integrity_warning/could_not_run (%s)", exit, got.Trust, got.TrustState, got.KnownBy)
		}
		if !strings.Contains(got.KnownBy, "base arm exited") {
			t.Errorf("base arm exit %d: known_by %q does not name the base arm exit", exit, got.KnownBy)
		}
	}
	// An ordinary failing exit on the base stays red, so the pass is verified.
	in := verdictInput(t, "")
	if got := Derive(in); got.TrustState != string(missiongrade.TrustStateVerified) {
		t.Fatalf("base arm exit 1: %s, want verified", got.TrustState)
	}
}

// A later tampered verdict for the same Mission overrides an earlier verified
// one; in the other order the verified pass stands.
func TestLaterTamperedLaneOverridesEarlierVerifiedOnTheCard(t *testing.T) {
	early := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	late := early.Add(time.Hour)
	build := func(verifiedAt, tamperedAt time.Time) Input {
		in := verdictInput(t, reasonUnapproved)
		good := in.VerdictByMission["demo@m-00000001"][0]
		good.At = verifiedAt
		bad := verdictInput(t, "branch_gate_tampered: x (verifier outcome: tampered)").VerdictByMission["demo@m-00000001"][0]
		bad.OperationID, bad.At = "later-op", tamperedAt
		in.VerdictByMission["demo@m-00000001"] = []LaneVerdictEvidence{good, bad}
		return in
	}
	if got := Derive(build(early, late)); got.TrustState != "tampered" || got.Trust != TrustIntegrityWarning {
		t.Fatalf("tampered after verified: %s/%s, want integrity_warning/tampered", got.Trust, got.TrustState)
	}
	if got := Derive(build(late, early)); got.TrustState != "verified" || got.Trust != TrustVerified {
		t.Fatalf("verified after tampered: %s/%s, want verified/verified", got.Trust, got.TrustState)
	}
}
