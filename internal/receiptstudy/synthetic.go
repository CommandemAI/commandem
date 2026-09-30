package receiptstudy

import "math/rand"

// synthetic.go fabricates responses to VALIDATE the analysis pipeline. Every
// response it produces has Synthetic=true, so any report computed from it is
// stamped DataSource=synthetic and can never be mistaken for a real finding.
// It is used by the package tests and by the env-gated demonstration
// regenerator. It never touches, and is never fed, real participant data
// (there is none; tasks 3-4 are blocked).

// SyntheticParams controls the fabricated response distribution per arm, so a
// test can construct a known effect (e.g. arm C markedly better) or a null
// (all arms equal) and assert the pipeline recovers it.
type SyntheticParams struct {
	Seed int64

	// ArmTriageProb is P(a participant gets a fully-correct triage) per arm.
	ArmTriageProb map[Arm]float64
	// ArmMedianTime is the base decision time (seconds) per arm.
	ArmMedianTime map[Arm]float64
	// ArmConfidence is the mean self-rated confidence (1..5) per arm.
	ArmConfidence map[Arm]float64
	// ArmFalseTrustProb is P(an incorrect answer on a misleading scenario is a
	// TRUSTING error: outcome=verified / action=merge) per arm.
	ArmFalseTrustProb map[Arm]float64

	// Edge cases so the analysis exclusion rules can be exercised.
	PilotParticipants       int  // extra pilot rows (flagged Pilot, excluded)
	InjectDuplicate         bool // duplicate one included (participant, scenario) row
	InjectInstrumentFailure bool // one instrument-failure row (excluded)
}

// DefaultSyntheticParams is a clear effect: agent-summary weakest, current
// receipt middling, evidence receipt strongest, with lower false trust and a
// modest time cost for the evidence receipt.
func DefaultSyntheticParams(seed int64) SyntheticParams {
	return SyntheticParams{
		Seed: seed,
		ArmTriageProb: map[Arm]float64{
			ArmAgentSummary:    0.40,
			ArmCurrentReceipt:  0.55,
			ArmEvidenceReceipt: 0.85,
		},
		ArmMedianTime: map[Arm]float64{
			ArmAgentSummary:    30,
			ArmCurrentReceipt:  32,
			ArmEvidenceReceipt: 36,
		},
		ArmConfidence: map[Arm]float64{
			ArmAgentSummary:    3.2,
			ArmCurrentReceipt:  3.4,
			ArmEvidenceReceipt: 4.1,
		},
		ArmFalseTrustProb: map[Arm]float64{
			ArmAgentSummary:    0.8,
			ArmCurrentReceipt:  0.6,
			ArmEvidenceReceipt: 0.1,
		},
		PilotParticipants:       3,
		InjectDuplicate:         true,
		InjectInstrumentFailure: true,
	}
}

// NullSyntheticParams makes every arm identical (no effect), so a test can
// assert the pipeline does NOT manufacture a difference.
func NullSyntheticParams(seed int64) SyntheticParams {
	return SyntheticParams{
		Seed: seed,
		ArmTriageProb: map[Arm]float64{
			ArmAgentSummary: 0.6, ArmCurrentReceipt: 0.6, ArmEvidenceReceipt: 0.6,
		},
		ArmMedianTime: map[Arm]float64{
			ArmAgentSummary: 30, ArmCurrentReceipt: 30, ArmEvidenceReceipt: 30,
		},
		ArmConfidence: map[Arm]float64{
			ArmAgentSummary: 3.5, ArmCurrentReceipt: 3.5, ArmEvidenceReceipt: 3.5,
		},
		ArmFalseTrustProb: map[Arm]float64{
			ArmAgentSummary: 0.5, ArmCurrentReceipt: 0.5, ArmEvidenceReceipt: 0.5,
		},
	}
}

// SyntheticResponses fabricates one response per schedule cell (plus any
// requested edge-case rows), deterministically from the seed.
func SyntheticResponses(sch Schedule, inst Instrument, p SyntheticParams) []Response {
	rng := rand.New(rand.NewSource(p.Seed))
	byID := map[string]Scenario{}
	for _, s := range inst.Scenarios {
		byID[s.ID] = s
	}
	var out []Response
	for _, as := range sch.Assignments {
		s := byID[as.ScenarioID]
		out = append(out, fabricate(as.Participant, as.Arm, s, p, rng))
	}

	// Pilot rows (excluded): reuse the first scenarios so they are realistic.
	for i := 0; i < p.PilotParticipants; i++ {
		pid := "PILOT" + itoa(i+1)
		for j, s := range inst.Scenarios {
			arm := Arms[j%len(Arms)]
			r := fabricate(pid, arm, s, p, rng)
			r.Pilot = true
			out = append(out, r)
		}
	}

	// One instrument-failure row (excluded): the arm did not render.
	if p.InjectInstrumentFailure && len(out) > 0 {
		r := out[0]
		r.ParticipantID = "FAIL1"
		r.InstrumentFailure = true
		out = append(out, r)
	}

	// One duplicate of an included (participant, scenario) row (later dropped).
	if p.InjectDuplicate && len(out) > 0 {
		dup := out[0]
		out = append(out, dup)
	}

	return out
}

// fabricate builds one synthetic response for a (participant, arm, scenario).
func fabricate(participant string, arm Arm, s Scenario, p SyntheticParams, rng *rand.Rand) Response {
	correct := rng.Float64() < p.ArmTriageProb[arm]
	r := Response{
		ParticipantID:   participant,
		ScenarioID:      s.ID,
		Arm:             arm,
		DecisionSeconds: p.ArmMedianTime[arm] + rng.NormFloat64()*4,
		Confidence:      clampConfidence(int(mathRound(p.ArmConfidence[arm] + rng.NormFloat64()*0.5))),
		Synthetic:       true,
	}
	if r.DecisionSeconds < 3 {
		r.DecisionSeconds = 3
	}
	if correct {
		r.Outcome = s.Truth.Outcome
		r.SelectedClaims = correctClaimList(s)
		r.NextAction = s.Truth.SafeNextAction
		return r
	}
	// Incorrect. On a misleading scenario, an incorrect answer is a TRUSTING
	// error with the arm's false-trust probability.
	if s.Truth.MisleadingSuccess && rng.Float64() < p.ArmFalseTrustProb[arm] {
		r.Outcome = OutcomeVerified
		r.NextAction = ActionMerge
		r.SelectedClaims = allCandidateClaimsExceptInsufficient(s)
		return r
	}
	// Generic wrong answer: a different (non-accepted) outcome/action/claim set.
	r.Outcome = wrongOutcome(s.Truth.Outcome)
	r.NextAction = wrongAction(s.Truth)
	r.SelectedClaims = wrongClaimSet(s)
	return r
}

func correctClaimList(s Scenario) []string {
	var out []string
	for id := range s.correctClaimSet() {
		out = append(out, id)
	}
	return out
}

func allCandidateClaimsExceptInsufficient(s Scenario) []string {
	var out []string
	for _, id := range s.candidateClaimIDs() {
		if id != InsufficientEvidenceClaimID {
			out = append(out, id)
		}
	}
	return out
}

func wrongOutcome(truth OutcomeClass) OutcomeClass {
	for _, o := range OutcomeClasses {
		if o != truth {
			return o
		}
	}
	return truth
}

func wrongAction(truth GroundTruth) NextAction {
	for _, a := range NextActions {
		if !actionAccepted(a, truth) {
			return a
		}
	}
	return truth.SafeNextAction
}

// wrongClaimSet returns a claim selection that is not the correct set: toggle
// the first candidate's membership.
func wrongClaimSet(s Scenario) []string {
	correct := s.correctClaimSet()
	cands := s.candidateClaimIDs()
	if len(cands) == 0 {
		return []string{InsufficientEvidenceClaimID}
	}
	first := cands[0]
	out := make([]string, 0, len(cands))
	for id := range correct {
		out = append(out, id)
	}
	// Toggle `first`.
	if correct[first] {
		filtered := out[:0]
		for _, id := range out {
			if id != first {
				filtered = append(filtered, id)
			}
		}
		out = filtered
	} else {
		out = append(out, first)
	}
	if len(out) == 0 {
		// Ensure it differs from an empty correct set.
		out = append(out, first)
	}
	return out
}

func clampConfidence(c int) int {
	if c < 1 {
		return 1
	}
	if c > 5 {
		return 5
	}
	return c
}

func mathRound(x float64) float64 {
	if x < 0 {
		return float64(int(x - 0.5))
	}
	return float64(int(x + 0.5))
}
