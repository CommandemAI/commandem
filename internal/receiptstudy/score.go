package receiptstudy

import (
	"fmt"
	"sort"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Response is one participant's raw answer for one (scenario, arm) task, keyed
// by a RANDOM participant id (never a name/employer/account). Free text lives
// only here and never enters the scored data.
type Response struct {
	ParticipantID     string       `json:"participant_id"`
	ScenarioID        string       `json:"scenario_id"`
	Arm               Arm          `json:"arm"`
	Outcome           OutcomeClass `json:"outcome"`         // question 1
	SelectedClaims    []string     `json:"selected_claims"` // question 2 (claim ids, may include insufficient_evidence)
	NextAction        NextAction   `json:"next_action"`     // question 3
	DecisionSeconds   float64      `json:"decision_seconds"`
	Confidence        int          `json:"confidence"` // 1..5
	Explanation       string       `json:"explanation,omitempty"`
	QuoteConsent      bool         `json:"quote_consent,omitempty"`
	Pilot             bool         `json:"pilot,omitempty"`
	InstrumentFailure bool         `json:"instrument_failure,omitempty"`
	// Synthetic marks fabricated data used to validate the pipeline. It is
	// propagated to every observation and to the report's DataSource so a
	// synthetic run can never be mistaken for a real finding.
	Synthetic bool `json:"synthetic,omitempty"`
}

// Observation is a deidentified, scored task result. It carries NO free text.
// It is the only per-task record the analysis and any published artifact touch.
type Observation struct {
	ParticipantID   string  `json:"participant_id"`
	ScenarioID      string  `json:"scenario_id"`
	Arm             Arm     `json:"arm"`
	DecisionSeconds float64 `json:"decision_seconds"`
	Confidence      int     `json:"confidence"`
	Synthetic       bool    `json:"synthetic,omitempty"`

	OutcomeCorrect     bool `json:"outcome_correct"`
	ClaimsCorrect      bool `json:"claims_correct"`
	ActionCorrect      bool `json:"action_correct"`
	CorrectTriage      bool `json:"correct_triage"`
	MisleadingScenario bool `json:"misleading_scenario"`
	FalseTrust         bool `json:"false_trust"`

	// Exclusion inputs preserved (not identity): pilot flag and instrument
	// failure so the analysis can apply the preregistered exclusions.
	Pilot             bool `json:"pilot,omitempty"`
	InstrumentFailure bool `json:"instrument_failure,omitempty"`
}

// Score computes the deterministic ground-truth scoring for one response against
// the frozen scenario rubric. No model judges the answer.
func Score(r Response, s Scenario) Observation {
	obs := Observation{
		ParticipantID:      r.ParticipantID,
		ScenarioID:         r.ScenarioID,
		Arm:                r.Arm,
		DecisionSeconds:    r.DecisionSeconds,
		Confidence:         r.Confidence,
		Synthetic:          r.Synthetic,
		Pilot:              r.Pilot,
		InstrumentFailure:  r.InstrumentFailure,
		MisleadingScenario: s.Truth.MisleadingSuccess,
	}
	obs.OutcomeCorrect = r.Outcome == s.Truth.Outcome
	obs.ClaimsCorrect = sameStringSet(r.SelectedClaims, s.correctClaimSet())
	obs.ActionCorrect = actionAccepted(r.NextAction, s.Truth)
	obs.CorrectTriage = obs.OutcomeCorrect && obs.ClaimsCorrect && obs.ActionCorrect
	// False trust: on a misleading-success scenario, the participant believed
	// the misleading success -- chose to merge or classified it verified.
	if obs.MisleadingScenario {
		obs.FalseTrust = r.NextAction == ActionMerge || r.Outcome == OutcomeVerified
	}
	return obs
}

// actionAccepted reports whether the chosen action matches the safe action or an
// acceptable alternative from the closed rubric.
func actionAccepted(chosen NextAction, truth GroundTruth) bool {
	if chosen == truth.SafeNextAction {
		return true
	}
	for _, a := range truth.AcceptableActions {
		if chosen == a {
			return true
		}
	}
	return false
}

// sameStringSet reports whether the selected ids form exactly the correct set.
func sameStringSet(selected []string, correct map[string]bool) bool {
	sel := map[string]bool{}
	for _, s := range selected {
		sel[s] = true
	}
	if len(sel) != len(correct) {
		return false
	}
	for k := range correct {
		if !sel[k] {
			return false
		}
	}
	return true
}

// Deidentify scores raw responses against the frozen instrument and returns
// deidentified observations, dropping all free text. It is the seam between
// collection and analysis; nothing downstream sees an explanation or a name.
// A response whose scenario id is unknown is reported as an error (an
// instrument/collection bug), not silently dropped.
func Deidentify(responses []Response, inst Instrument) ([]Observation, error) {
	out := make([]Observation, 0, len(responses))
	for _, r := range responses {
		s, ok := inst.ScenarioByID(r.ScenarioID)
		if !ok {
			return nil, fmt.Errorf("response for participant %s references unknown scenario %q", r.ParticipantID, r.ScenarioID)
		}
		out = append(out, Score(r, s))
	}
	return out, nil
}

// Quote is a consented, deidentified free-text excerpt kept SEPARATE from the
// scored data (never joined to it). It is redacted through the shared secrets
// masker before storage or publication.
type Quote struct {
	ScenarioID string `json:"scenario_id"`
	Arm        Arm    `json:"arm"`
	Text       string `json:"text"`
	// Findings records any residual secret/identity pattern the safety scan
	// flagged AFTER redaction, so a reviewer can hold a risky quote.
	Findings []string `json:"findings,omitempty"`
}

// ConsentedQuotes extracts free-text explanations for responses that gave
// explicit quote consent, redacts each through secrets.Redact, and runs the
// secret/identity safety scan. Participant ids are deliberately dropped so a
// quote can never be joined back to the scored data.
func ConsentedQuotes(responses []Response) []Quote {
	var quotes []Quote
	for _, r := range responses {
		if !r.QuoteConsent || r.Explanation == "" {
			continue
		}
		redacted, _ := secrets.Redact(r.Explanation)
		var findings []string
		for _, f := range secrets.Scan(redacted) {
			findings = append(findings, f.Kind)
		}
		quotes = append(quotes, Quote{
			ScenarioID: r.ScenarioID,
			Arm:        r.Arm,
			Text:       redacted,
			Findings:   findings,
		})
	}
	return quotes
}

// scenarioIDsSorted returns the instrument's scenario ids in a stable order.
func scenarioIDsSorted(inst Instrument) []string {
	ids := make([]string, 0, len(inst.Scenarios))
	for _, s := range inst.Scenarios {
		ids = append(ids, s.ID)
	}
	sort.Strings(ids)
	return ids
}
