package debrief

import (
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/missiongrade"
	"github.com/CommandemAI/commandem/internal/missionstep"
)

// Verdict is the one reading of a finished run's receipt that every compact
// surface (the Overview tiles, chart and badges) shares, so they cannot
// disagree. It reuses Build's own gate reading; it adds no second classifier.
//
// Outcome is "verified" for a passed outcome gate or qualifying two-arm
// Operation evidence. A passing plain verify command or --until command, and a vacuous
// gate, are "unverified" and carry a Note naming what did pass. "failed" is a
// failing gate or a run that ended in an error-like reason. "unknown" is a
// receipt whose reason this build does not recognise and that no gate passed.
//
// Outcome is a frozen wire value and is NOT a grade: its "verified" predates
// the one definition (docs/architecture/DECISIONS.md decision 5) and means a
// gate passed on the work with no base run. The strict state rides beside it
// in the additive trust fields (2026-11-13), decided by the same rule as the
// Mission card (missionstep.ReceiptTrust, missiongrade). Trust is the card
// word (mission_trust), TrustState the named state (mission_trust_states),
// TrustLabel that state in plain words and KnownBy which check, run and arm
// it rests on. A client shows TrustLabel and KnownBy as given.
type Verdict struct {
	Outcome    string `json:"outcome"`
	GateState  string `json:"gate_state"`
	GateSource string `json:"gate_source"`
	Note       string `json:"note,omitempty"`
	Trust      string `json:"trust,omitempty"`
	TrustState string `json:"trust_state,omitempty"`
	TrustLabel string `json:"trust_label,omitempty"`
	KnownBy    string `json:"known_by,omitempty"`
}

var verdictFailedReasons = map[string]bool{
	"error": true, "quota_exhausted": true, "blocked": true, "gate-rejected": true,
	"gate-tampered": true, "gate-infrastructure-error": true, "budget": true,
}

var verdictUnverifiedReasons = map[string]bool{
	"done": true, "sentinel": true, "verified": true, "until": true,
	"gate-vacuous": true, "gate-inconclusive": true, "max-turns": true, "stopped": true,
}

// operationVerified is the one reading of an operation receipt's stored
// verdict (check failed on the base, passed on the work): Review's verdict and
// Debrief's gate both use it, so the two screens cannot disagree.
func operationVerified(rc agents.Receipt) bool {
	return rc.Kind == "op" && rc.OperationVerdict.Verified() &&
		missionstep.ReceiptTrust(rc).State == missiongrade.TrustStateVerified
}

func operationGateSource(rc agents.Receipt) string {
	if rc.OperationVerdict != nil && rc.OperationVerdict.GateID != "" {
		return "outcome_gate"
	}
	return "verify_command"
}

// ReceiptVerdict classifies one receipt. now only phrases evidence age inside
// the gate; it does not change the outcome.
func ReceiptVerdict(rc agents.Receipt, now time.Time) Verdict {
	g := Build(Inputs{Now: now, Receipt: &rc}).Gate
	v := Verdict{GateState: g.State, GateSource: g.Source}
	tr := missionstep.ReceiptTrust(rc)
	v.Trust, v.TrustState, v.TrustLabel, v.KnownBy = tr.Card, string(tr.State), tr.Label, tr.KnownBy
	switch {
	case operationVerified(rc):
		v.Outcome, v.GateState, v.GateSource = "verified", "passed", operationGateSource(rc)
	case g.State == "passed" && g.Source == "outcome_gate":
		v.Outcome = "verified"
	case g.State == "failed" || verdictFailedReasons[rc.Reason]:
		v.Outcome = "failed"
	case verdictUnverifiedReasons[rc.Reason] || g.State == "passed" || g.State == "vacuous" || g.State == "none" || g.State == "unknown":
		v.Outcome = "unverified"
		switch {
		case g.State == "passed":
			v.Note = "Verify command passed (not an outcome gate)"
		case g.State == "vacuous":
			v.Note = "Vacuous gate (no real change)"
		}
	default:
		v.Outcome = "unknown"
	}
	// An unrecognised reason with no passing evidence is unknown, not
	// "unverified": only a known reason or a recorded gate state earns that.
	if v.Outcome == "unverified" && !verdictUnverifiedReasons[rc.Reason] && g.State == "unknown" {
		v.Outcome = "unknown"
	}
	return v
}
