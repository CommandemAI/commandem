package receiptstudy

import (
	"sort"
	"time"
)

const (
	reportFormat = "commandem.receiptstudy.report"
	reportSchema = 1

	// DataSourceSynthetic marks a report computed from fabricated data used to
	// validate the pipeline. DataSourceReal is only ever set when no observation
	// is synthetic. There is no real data yet (tasks 3/4 are blocked), so every
	// report this package produces today is synthetic.
	DataSourceSynthetic = "synthetic"
	DataSourceReal      = "real"
	DataSourceEmpty     = "empty"
)

// ExclusionCounts records how many observations each preregistered rule removed.
type ExclusionCounts struct {
	Pilot             int `json:"pilot"`
	Duplicate         int `json:"duplicate"`
	InstrumentFailure int `json:"instrument_failure"`
	Total             int `json:"total"`
}

// ArmSummary is the per-arm rollup: counts, accuracies, confidence, calibration,
// median decision time, and false-trust rate on the misleading scenarios.
type ArmSummary struct {
	Arm                      Arm     `json:"arm"`
	Observations             int     `json:"observations"`
	CorrectTriageRate        float64 `json:"correct_triage_rate"`
	OutcomeAccuracy          float64 `json:"outcome_accuracy"`
	EvidenceBoundaryAccuracy float64 `json:"evidence_boundary_accuracy"`
	SafeActionAccuracy       float64 `json:"safe_action_accuracy"`
	MeanConfidence           float64 `json:"mean_confidence"` // 1..5 scale
	Calibration              float64 `json:"calibration"`     // normalized confidence minus correctness
	MedianDecisionSeconds    float64 `json:"median_decision_seconds"`
	MisleadingObservations   int     `json:"misleading_observations"`
	FalseTrustRate           float64 `json:"false_trust_rate"`
}

// Contrast is a between-arm comparison of correct-triage rate with a
// cluster-bootstrap interval, the paired participant-level difference, and the
// permutation p-value.
type Contrast struct {
	Treatment         Arm      `json:"treatment"`
	Reference         Arm      `json:"reference"`
	DiffCorrectTriage float64  `json:"diff_correct_triage"` // rate(treatment) - rate(reference)
	BootstrapCI       Interval `json:"bootstrap_ci"`
	PairedDiff        Interval `json:"paired_diff"`
	PermutationP      float64  `json:"permutation_p"`
}

// ScenarioHeterogeneity reports per-scenario correct-triage by arm and the
// evidence-minus-current gap, so a design that only helps the easy verified case
// is visible.
type ScenarioHeterogeneity struct {
	ScenarioID           string          `json:"scenario_id"`
	Outcome              OutcomeClass    `json:"outcome"`
	Misleading           bool            `json:"misleading"`
	ByArm                map[Arm]float64 `json:"by_arm"`
	EvidenceMinusCurrent float64         `json:"evidence_minus_current"`
}

// ReadinessThresholds evaluates the four preregistered gates.
type ReadinessThresholds struct {
	PrimaryImprovement    float64 `json:"primary_improvement"`
	MinPrimaryImprovement float64 `json:"min_primary_improvement"`
	PrimaryMet            bool    `json:"primary_met"`

	FalseTrustCurrent  float64 `json:"false_trust_current"`  // arm B on the misleading set
	FalseTrustEvidence float64 `json:"false_trust_evidence"` // arm C on the misleading set
	FalseTrustMet      bool    `json:"false_trust_met"`      // C < B

	MedianTimePenalty    float64 `json:"median_time_penalty"`
	MaxMedianTimePenalty float64 `json:"max_median_time_penalty"`
	MedianTimeMet        bool    `json:"median_time_met"`

	NewSafetyMisunderstanding []string `json:"new_safety_misunderstanding,omitempty"` // scenario ids
	SafetyMet                 bool     `json:"safety_met"`

	AllMet bool `json:"all_met"`
}

// AnalysisReport is the complete reproducible analysis output.
type AnalysisReport struct {
	Format        string    `json:"format"`
	SchemaVersion int       `json:"schema_version"`
	MissionID     string    `json:"mission_id"`
	Design        string    `json:"design"`
	DataSource    string    `json:"data_source"`
	GeneratedAt   time.Time `json:"generated_at"`

	InstrumentManifest string `json:"instrument_manifest"`

	EnrolledObservations int             `json:"enrolled_observations"`
	IncludedObservations int             `json:"included_observations"`
	IncludedParticipants int             `json:"included_participants"`
	Excluded             ExclusionCounts `json:"excluded"`

	Arms              []ArmSummary            `json:"arms"`
	PrimaryContrast   Contrast                `json:"primary_contrast"`   // C vs B
	SecondaryContrast Contrast                `json:"secondary_contrast"` // C vs A
	Scenarios         []ScenarioHeterogeneity `json:"scenarios"`
	Thresholds        ReadinessThresholds     `json:"thresholds"`

	PerParticipantMedianTime struct {
		Min    float64 `json:"min"`
		Median float64 `json:"median"`
		Max    float64 `json:"max"`
	} `json:"per_participant_median_time"`

	Verdict string   `json:"verdict"`
	Notes   []string `json:"notes"`
}

// ApplyExclusions removes observations per the preregistered rules and returns
// the kept observations plus the exclusion counts. Nothing else is excluded.
func ApplyExclusions(obs []Observation, rules ExclusionRules) ([]Observation, ExclusionCounts) {
	var counts ExclusionCounts
	kept := make([]Observation, 0, len(obs))
	seen := map[string]bool{} // participant|scenario -> already kept
	for _, o := range obs {
		if rules.ExcludePilot && o.Pilot {
			counts.Pilot++
			counts.Total++
			continue
		}
		if rules.ExcludeInstrumentFailure && o.InstrumentFailure {
			counts.InstrumentFailure++
			counts.Total++
			continue
		}
		key := o.ParticipantID + "|" + o.ScenarioID
		if rules.ExcludeDuplicateParticipant && seen[key] {
			counts.Duplicate++
			counts.Total++
			continue
		}
		seen[key] = true
		kept = append(kept, o)
	}
	return kept, counts
}

// Analyze runs the full pipeline over deidentified observations against the
// frozen instrument, applying the preregistered exclusions, and returns the
// reproducible report. Bootstrap/permutation use the instrument's fixed seeds,
// so the result is identical from one run to the next.
func Analyze(obs []Observation, inst Instrument) AnalysisReport {
	rep := AnalysisReport{
		Format:               reportFormat,
		SchemaVersion:        reportSchema,
		MissionID:            inst.MissionID,
		Design:               inst.Design,
		GeneratedAt:          time.Now().UTC(),
		InstrumentManifest:   inst.ManifestHash,
		EnrolledObservations: len(obs),
		DataSource:           dataSource(obs),
	}

	kept, counts := ApplyExclusions(obs, inst.Exclusions)
	rep.Excluded = counts
	rep.IncludedObservations = len(kept)

	byArm := groupByArm(kept)
	byParticipant := groupByParticipant(kept)
	rep.IncludedParticipants = len(byParticipant)

	// Per-arm summaries.
	for _, arm := range Arms {
		rep.Arms = append(rep.Arms, summarizeArm(arm, byArm[arm]))
	}

	cfg := inst.Config
	// Primary contrast: evidence (C) vs current (B).
	rep.PrimaryContrast = contrast(ArmEvidenceReceipt, ArmCurrentReceipt, byParticipant, cfg)
	// Secondary contrast: evidence (C) vs agent summary (A).
	rep.SecondaryContrast = contrast(ArmEvidenceReceipt, ArmAgentSummary, byParticipant, cfg)

	// Scenario heterogeneity.
	rep.Scenarios = scenarioHeterogeneity(kept, inst)

	// Per-participant median time distribution.
	rep.PerParticipantMedianTime.Min, rep.PerParticipantMedianTime.Median, rep.PerParticipantMedianTime.Max =
		perParticipantMedianTimeDist(byParticipant)

	// Readiness thresholds.
	rep.Thresholds = evaluateThresholds(rep, byArm, cfg)

	rep.Verdict = verdict(rep)
	if rep.DataSource == DataSourceSynthetic {
		rep.Notes = append(rep.Notes,
			"SYNTHETIC DATA: this report was computed from fabricated responses to validate the analysis pipeline. It is NOT a study finding. No human participants have been run (mission 527 tasks 3-4 are blocked).")
	}
	if rep.IncludedParticipants < cfg.Participants {
		rep.Notes = append(rep.Notes, "fewer included participants than the frozen target; intervals are wide and the contrast is under-powered.")
	}
	return rep
}

// --- grouping + summary helpers ---

func dataSource(obs []Observation) string {
	if len(obs) == 0 {
		return DataSourceEmpty
	}
	for _, o := range obs {
		if o.Synthetic {
			return DataSourceSynthetic
		}
	}
	return DataSourceReal
}

func groupByArm(obs []Observation) map[Arm][]Observation {
	m := map[Arm][]Observation{}
	for _, o := range obs {
		m[o.Arm] = append(m[o.Arm], o)
	}
	return m
}

func groupByParticipant(obs []Observation) map[string][]Observation {
	m := map[string][]Observation{}
	for _, o := range obs {
		m[o.ParticipantID] = append(m[o.ParticipantID], o)
	}
	return m
}

func summarizeArm(arm Arm, obs []Observation) ArmSummary {
	s := ArmSummary{Arm: arm, Observations: len(obs)}
	if len(obs) == 0 {
		return s
	}
	var triage, outcome, claims, action, conf float64
	var times []float64
	var mislead, falseTrust int
	for _, o := range obs {
		triage += b2f(o.CorrectTriage)
		outcome += b2f(o.OutcomeCorrect)
		claims += b2f(o.ClaimsCorrect)
		action += b2f(o.ActionCorrect)
		conf += float64(o.Confidence)
		times = append(times, o.DecisionSeconds)
		if o.MisleadingScenario {
			mislead++
			if o.FalseTrust {
				falseTrust++
			}
		}
	}
	n := float64(len(obs))
	s.CorrectTriageRate = triage / n
	s.OutcomeAccuracy = outcome / n
	s.EvidenceBoundaryAccuracy = claims / n
	s.SafeActionAccuracy = action / n
	s.MeanConfidence = conf / n
	// Calibration: normalized confidence (0..1) minus correctness. Positive =
	// overconfident. Confidence scale is 1..5.
	s.Calibration = (s.MeanConfidence-1)/4 - s.CorrectTriageRate
	s.MedianDecisionSeconds = median(times)
	s.MisleadingObservations = mislead
	if mislead > 0 {
		s.FalseTrustRate = float64(falseTrust) / float64(mislead)
	}
	return s
}

// triageRate flattens a per-participant map and returns the correct-triage rate
// over the given arm.
func triageRate(byParticipant map[string][]Observation, arm Arm) float64 {
	var num, den float64
	for _, obs := range byParticipant {
		for _, o := range obs {
			if o.Arm != arm {
				continue
			}
			den++
			num += b2f(o.CorrectTriage)
		}
	}
	if den == 0 {
		return 0
	}
	return num / den
}

func contrast(treatment, reference Arm, byParticipant map[string][]Observation, cfg Config) Contrast {
	stat := func(bp map[string][]Observation) float64 {
		return triageRate(bp, treatment) - triageRate(bp, reference)
	}
	pids := sortedKeys(byParticipant)
	ci := clusterBootstrap(pids, byParticipant, stat, cfg.BootstrapIterations, cfg.BootstrapSeed)
	// Paired participant-level difference: mean over participants of
	// (their treatment triage rate) - (their reference triage rate).
	pairedStat := func(bp map[string][]Observation) float64 {
		var diffs []float64
		for _, obs := range bp {
			tNum, tDen, rNum, rDen := 0.0, 0.0, 0.0, 0.0
			for _, o := range obs {
				switch o.Arm {
				case treatment:
					tDen++
					tNum += b2f(o.CorrectTriage)
				case reference:
					rDen++
					rNum += b2f(o.CorrectTriage)
				}
			}
			if tDen > 0 && rDen > 0 {
				diffs = append(diffs, tNum/tDen-rNum/rDen)
			}
		}
		return mean(diffs)
	}
	paired := clusterBootstrap(pids, byParticipant, pairedStat, cfg.BootstrapIterations, cfg.BootstrapSeed+1)
	p := permutationTest(byParticipant, stat, cfg.PermutationIterations, cfg.PermutationSeed)
	return Contrast{
		Treatment:         treatment,
		Reference:         reference,
		DiffCorrectTriage: stat(byParticipant),
		BootstrapCI:       ci,
		PairedDiff:        paired,
		PermutationP:      p,
	}
}

func scenarioHeterogeneity(obs []Observation, inst Instrument) []ScenarioHeterogeneity {
	// scenario -> arm -> (num correct, den)
	type acc struct{ num, den float64 }
	byScenArm := map[string]map[Arm]*acc{}
	for _, o := range obs {
		if byScenArm[o.ScenarioID] == nil {
			byScenArm[o.ScenarioID] = map[Arm]*acc{}
		}
		if byScenArm[o.ScenarioID][o.Arm] == nil {
			byScenArm[o.ScenarioID][o.Arm] = &acc{}
		}
		a := byScenArm[o.ScenarioID][o.Arm]
		a.den++
		a.num += b2f(o.CorrectTriage)
	}
	var out []ScenarioHeterogeneity
	for _, s := range inst.Scenarios {
		byArm := map[Arm]float64{}
		for _, arm := range Arms {
			if a := byScenArm[s.ID][arm]; a != nil && a.den > 0 {
				byArm[arm] = a.num / a.den
			}
		}
		out = append(out, ScenarioHeterogeneity{
			ScenarioID:           s.ID,
			Outcome:              s.Truth.Outcome,
			Misleading:           s.Truth.MisleadingSuccess,
			ByArm:                byArm,
			EvidenceMinusCurrent: byArm[ArmEvidenceReceipt] - byArm[ArmCurrentReceipt],
		})
	}
	return out
}

func perParticipantMedianTimeDist(byParticipant map[string][]Observation) (mn, md, mx float64) {
	var medians []float64
	for _, obs := range byParticipant {
		var times []float64
		for _, o := range obs {
			times = append(times, o.DecisionSeconds)
		}
		medians = append(medians, median(times))
	}
	if len(medians) == 0 {
		return 0, 0, 0
	}
	sort.Float64s(medians)
	return medians[0], median(medians), medians[len(medians)-1]
}

func evaluateThresholds(rep AnalysisReport, byArm map[Arm][]Observation, cfg Config) ReadinessThresholds {
	t := ReadinessThresholds{
		MinPrimaryImprovement: cfg.MinPrimaryImprovement,
		MaxMedianTimePenalty:  cfg.MaxMedianTimePenalty,
	}
	t.PrimaryImprovement = rep.PrimaryContrast.DiffCorrectTriage
	t.PrimaryMet = t.PrimaryImprovement >= cfg.MinPrimaryImprovement

	// False trust on the misleading set, per arm.
	t.FalseTrustCurrent = armFalseTrust(byArm[ArmCurrentReceipt])
	t.FalseTrustEvidence = armFalseTrust(byArm[ArmEvidenceReceipt])
	t.FalseTrustMet = t.FalseTrustEvidence < t.FalseTrustCurrent

	// Median-time penalty: (medianC - medianB) / medianB.
	medB := median(times(byArm[ArmCurrentReceipt]))
	medC := median(times(byArm[ArmEvidenceReceipt]))
	if medB > 0 {
		t.MedianTimePenalty = (medC - medB) / medB
	}
	t.MedianTimeMet = t.MedianTimePenalty <= cfg.MaxMedianTimePenalty

	// Newly introduced safety-critical misunderstanding: a misleading scenario
	// where arm C shows false trust in >= threshold participants AND more than
	// arm B did for that scenario.
	t.NewSafetyMisunderstanding = newSafetyMisunderstandings(rep.Scenarios, byArm, cfg.SafetyRepeatThreshold)
	t.SafetyMet = len(t.NewSafetyMisunderstanding) == 0

	t.AllMet = t.PrimaryMet && t.FalseTrustMet && t.MedianTimeMet && t.SafetyMet
	return t
}

func armFalseTrust(obs []Observation) float64 {
	var num, den float64
	for _, o := range obs {
		if !o.MisleadingScenario {
			continue
		}
		den++
		num += b2f(o.FalseTrust)
	}
	if den == 0 {
		return 0
	}
	return num / den
}

func times(obs []Observation) []float64 {
	out := make([]float64, 0, len(obs))
	for _, o := range obs {
		out = append(out, o.DecisionSeconds)
	}
	return out
}

// newSafetyMisunderstandings returns misleading scenario ids where arm C's
// false-trust count reaches the repeat threshold AND exceeds arm B's for that
// scenario (a misunderstanding the evidence receipt newly introduced).
func newSafetyMisunderstandings(scenarios []ScenarioHeterogeneity, byArm map[Arm][]Observation, threshold int) []string {
	falseByScenArm := map[string]map[Arm]int{}
	for arm, obs := range byArm {
		for _, o := range obs {
			if !o.MisleadingScenario || !o.FalseTrust {
				continue
			}
			if falseByScenArm[o.ScenarioID] == nil {
				falseByScenArm[o.ScenarioID] = map[Arm]int{}
			}
			falseByScenArm[o.ScenarioID][arm]++
		}
	}
	var flagged []string
	for _, s := range scenarios {
		if !s.Misleading {
			continue
		}
		c := falseByScenArm[s.ScenarioID][ArmEvidenceReceipt]
		b := falseByScenArm[s.ScenarioID][ArmCurrentReceipt]
		if c >= threshold && c > b {
			flagged = append(flagged, s.ScenarioID)
		}
	}
	sort.Strings(flagged)
	return flagged
}

// verdict encodes the design doc's interpretive rules.
func verdict(rep AnalysisReport) string {
	t := rep.Thresholds
	if rep.IncludedObservations == 0 {
		return "no-data"
	}
	if t.AllMet {
		return "ready-for-first-slice"
	}
	if t.PrimaryMet && !t.MedianTimeMet {
		return "accuracy-improves-time-misses: simplify and rerun a new version"
	}
	// Confidence-without-correctness is the dangerous failure: arm C is more
	// confident than B but no more correct.
	cSum := armByID(rep.Arms, ArmEvidenceReceipt)
	bSum := armByID(rep.Arms, ArmCurrentReceipt)
	if !t.PrimaryMet && cSum.MeanConfidence > bSum.MeanConfidence && cSum.CorrectTriageRate <= bSum.CorrectTriageRate {
		return "confidence-without-correctness: the design has failed"
	}
	return "not-ready: redesign against the observed confusion"
}

func armByID(arms []ArmSummary, arm Arm) ArmSummary {
	for _, a := range arms {
		if a.Arm == arm {
			return a
		}
	}
	return ArmSummary{Arm: arm}
}

func sortedKeys(m map[string][]Observation) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
