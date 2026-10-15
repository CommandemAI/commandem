// Package report exports bounded frozen metadata and checks supplied synthetic
// discrimination evidence. It never discovers data, trains, or promotes models.
package report

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"

	core "github.com/CommandemAI/commandem/internal/matrixtraining"
)

type Verdict string

const (
	Pass    Verdict = "PASS"
	Fail    Verdict = "FAIL"
	Unknown Verdict = "UNKNOWN"
)

type Drop struct {
	EvidenceID string `json:"evidence_id"`
	Signal     string `json:"signal"`
	Reason     string `json:"reason"`
}
type Input struct {
	Spec              core.RunSpec
	Admission         core.Admission
	InputHash         string
	JoinRule          string
	JoinWindowSeconds int64
	Drops             []Drop
}
type Dataset struct {
	Seed string              `json:"seed"`
	Fold string              `json:"fold"`
	Rows []core.AdmittedWeak `json:"rows"`
	Hash string              `json:"hash"`
}
type Band struct {
	Index     int `json:"index"`
	Count     int `json:"count"`
	Related   int `json:"related"`
	Unrelated int `json:"unrelated"`
}
type SignalBands struct {
	Signal     string  `json:"signal"`
	Verdict    Verdict `json:"verdict"`
	Count      int     `json:"count"`
	Related    int     `json:"related"`
	Known      int     `json:"known"`
	Unknown    int     `json:"unknown"`
	Degenerate bool    `json:"degenerate"`
	Bands      []Band  `json:"bands"`
}
type ScoreBands struct {
	Verdict    Verdict       `json:"verdict"`
	Known      int           `json:"known"`
	Unknown    int           `json:"unknown"`
	Degenerate bool          `json:"degenerate"`
	Bands      []Band        `json:"bands"`
	Signals    []SignalBands `json:"signals"`
}
type Export struct {
	SchemaVersion       int                    `json:"schema_version"`
	Frozen              core.RunSpec           `json:"frozen"`
	InputHash           string                 `json:"input_hash"`
	JoinRule            string                 `json:"join_rule"`
	JoinWindowSeconds   int64                  `json:"join_window_seconds"`
	DefaultWithW3       Dataset                `json:"default_with_w3"`
	WithoutW3           Dataset                `json:"without_w3"`
	Gold                []core.AdmittedGold    `json:"gold"`
	SampledGold         []core.AdmittedGold    `json:"sampled_gold"`
	Participation       []core.ProjectDecision `json:"participation"`
	Rejected            []core.Rejection       `json:"rejected"`
	Drops               []Drop                 `json:"drops"`
	L1                  ScoreBands             `json:"l1"`
	Qualification       Qualification          `json:"qualification"`
	ResearchReady       bool                   `json:"research_ready"`
	PromotionAuthorized bool                   `json:"promotion_authorized"`
	TrainingExecuted    bool                   `json:"training_executed"`
	EvaluationExecuted  bool                   `json:"evaluation_executed"`
	ProviderCalls       int                    `json:"provider_calls"`
}

// Build freezes caller-supplied admitted metadata; it performs no data discovery
// or evaluation. UNKNOWN is intentional until a separate evaluator exists.
func Build(input Input) (Export, error) {
	if !validHash(input.InputHash) || !validHash(input.Spec.FeatureHash) || input.Spec.InputHashes["frozen_input"] != input.InputHash {
		return Export{}, errors.New("report needs the exact frozen input and feature hash bindings")
	}
	if input.Spec.Revision == "" || input.Spec.Seed == "" || input.Spec.Fold == "" || input.Spec.EffectiveAt.IsZero() || input.Spec.Cutoff.Before(input.Spec.EffectiveAt) {
		return Export{}, errors.New("report needs explicit revision, effective date, cutoff, seed and fold")
	}
	if input.JoinRule == "" || input.JoinRule != input.Spec.W3JoinRule || input.JoinWindowSeconds <= 0 {
		return Export{}, errors.New("report handoff join is not bound to the frozen run")
	}
	for _, hash := range input.Spec.InputHashes {
		if !validHash(hash) {
			return Export{}, errors.New("invalid frozen input hash")
		}
	}
	want, err := json.Marshal(input.Spec)
	if err != nil {
		return Export{}, err
	}
	got, err := json.Marshal(input.Admission.Spec)
	if err != nil {
		return Export{}, err
	}
	if !bytes.Equal(want, got) {
		return Export{}, errors.New("admission and report frozen specs differ")
	}
	// A typed JSON copy detaches every nested map, slice, time and baseline
	// pointer from caller-owned inputs without admitting arbitrary wire blobs.
	raw, err := json.Marshal(input)
	if err != nil {
		return Export{}, err
	}
	var frozen Input
	if err := json.Unmarshal(raw, &frozen); err != nil {
		return Export{}, err
	}
	sortWeak(frozen.Admission.Weak)
	sortWeak(frozen.Admission.WithoutW3)
	if err := validateAblation(frozen.Admission.Weak, frozen.Admission.WithoutW3); err != nil {
		return Export{}, err
	}
	sort.Slice(frozen.Admission.Gold, func(i, j int) bool { return stableKey(frozen.Admission.Gold[i]) < stableKey(frozen.Admission.Gold[j]) })
	sort.Slice(frozen.Admission.SampledGold, func(i, j int) bool {
		return stableKey(frozen.Admission.SampledGold[i]) < stableKey(frozen.Admission.SampledGold[j])
	})
	sort.Slice(frozen.Admission.Participation, func(i, j int) bool {
		return frozen.Admission.Participation[i].Project < frozen.Admission.Participation[j].Project
	})
	sort.Slice(frozen.Admission.Rejected, func(i, j int) bool {
		return stableKey(frozen.Admission.Rejected[i]) < stableKey(frozen.Admission.Rejected[j])
	})
	sort.Slice(frozen.Drops, func(i, j int) bool { return stableKey(frozen.Drops[i]) < stableKey(frozen.Drops[j]) })
	return Export{SchemaVersion: 1, Frozen: frozen.Spec, InputHash: frozen.InputHash,
		JoinRule: frozen.JoinRule, JoinWindowSeconds: frozen.JoinWindowSeconds,
		DefaultWithW3: dataset(frozen.Spec, frozen.Admission.Weak), WithoutW3: dataset(frozen.Spec, frozen.Admission.WithoutW3),
		Gold: frozen.Admission.Gold, SampledGold: frozen.Admission.SampledGold, Participation: frozen.Admission.Participation,
		Rejected: frozen.Admission.Rejected, Drops: frozen.Drops, L1: scoreBands(frozen.Spec, frozen.Admission.Weak),
		Qualification: Qualify(EvaluationEvidence{})}, nil
}

func validHash(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "sha256:"))
	return err == nil
}
func stableKey(value any) string { encoded, _ := json.Marshal(value); return string(encoded) }
func sortWeak(rows []core.AdmittedWeak) {
	sort.Slice(rows, func(i, j int) bool { return stableKey(rows[i]) < stableKey(rows[j]) })
}
func pairKey(pair core.Pair) string {
	// Aliases and timestamps are not different session identities.
	keys := []string{stableKey([]string{pair.A.Provider, pair.A.Account, pair.A.NativeID, pair.A.Project}), stableKey([]string{pair.B.Provider, pair.B.Account, pair.B.NativeID, pair.B.Project})}
	sort.Strings(keys)
	return stableKey(keys)
}
func validateAblation(with, without []core.AdmittedWeak) error {
	all := make(map[string]core.AdmittedWeak)
	for _, row := range with {
		key := pairKey(row.Pair)
		if _, exists := all[key]; exists {
			return errors.New("default dataset repeats a session pair")
		}
		all[key] = row
	}
	seen := make(map[string]bool)
	for _, row := range without {
		key := pairKey(row.Pair)
		original, exists := all[key]
		if row.Signal == core.W3 || seen[key] {
			return errors.New("without-W3 dataset contains a handoff or duplicate observation")
		}
		// Core independently dedupes both datasets from pre-dedupe evidence.
		// Removing W3 can restore a pair absent from default because W1/W3
		// conflicted at equal judgment time. The caller's admitted result is
		// trusted here; this export API has no raw evidence to redo that audit.
		if exists && original.Signal != core.W3 && stableKey(row) != stableKey(original) {
			return errors.New("without-W3 changed a non-handoff observation")
		}
		seen[key] = true
	}
	for key, row := range all {
		if row.Signal != core.W3 && !seen[key] {
			return errors.New("mandatory without-W3 dataset omitted a non-handoff observation")
		}
	}
	return nil
}
func dataset(spec core.RunSpec, rows []core.AdmittedWeak) Dataset {
	if rows == nil {
		rows = []core.AdmittedWeak{}
	}
	encoded, _ := json.Marshal(rows)
	return Dataset{Seed: spec.Seed, Fold: spec.Fold, Rows: rows, Hash: core.BytesDigest(encoded)}
}
func newBands() []Band {
	bands := make([]Band, 10)
	for i := range bands {
		bands[i].Index = i
	}
	return bands
}
func validOffer(spec core.RunSpec, row core.AdmittedWeak) bool {
	offer := row.BaselineAtOffer
	return offer != nil && offer.ScorerKind == core.DeterministicBaseline && offer.Revision == spec.Revision &&
		offer.FeatureSnapshotHash == row.Features.Hash && validHash(offer.FeatureSnapshotHash) &&
		!offer.ObservedAt.IsZero() && !offer.ObservedAt.Before(spec.EffectiveAt) && !offer.ObservedAt.After(spec.Cutoff) &&
		!offer.ObservedAt.After(row.JudgmentAt) && finite(offer.Score) && offer.Score >= 0 && offer.Score <= 1
}
func scoreBands(spec core.RunSpec, rows []core.AdmittedWeak) ScoreBands {
	out := ScoreBands{Verdict: Pass, Bands: newBands(), Signals: []SignalBands{}}
	signals := make(map[string]*SignalBands)
	for _, row := range rows {
		if signals[row.Signal] == nil {
			signals[row.Signal] = &SignalBands{Signal: row.Signal, Verdict: Pass, Bands: newBands()}
		}
		signal := signals[row.Signal]
		signal.Count++
		if row.Related {
			signal.Related++
		}
		if !validOffer(spec, row) {
			out.Unknown++
			signal.Unknown++
			continue
		}
		index := int(math.Floor(row.BaselineAtOffer.Score * 10))
		if index == 10 {
			index = 9
		}
		out.Known++
		signal.Known++
		for _, band := range []*Band{&out.Bands[index], &signal.Bands[index]} {
			band.Count++
			if row.Related {
				band.Related++
			} else {
				band.Unrelated++
			}
		}
	}
	names := make([]string, 0, len(signals))
	for name := range signals {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		signal := signals[name]
		signal.Degenerate = signal.Related*100 > signal.Count*95 || (signal.Count-signal.Related)*100 > signal.Count*95
		if signal.Degenerate {
			signal.Verdict = Fail
			out.Degenerate = true
		}
		if signal.Unknown > 0 {
			signal.Verdict = Unknown
		}
		out.Signals = append(out.Signals, *signal)
	}
	if out.Degenerate {
		out.Verdict = Fail
	}
	if len(rows) == 0 || out.Unknown > 0 {
		out.Verdict = Unknown
	}
	return out
}
func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

type Binding struct{ InputHash, FeatureHash, GoldHash, Revision, Seed, Fold string }
type TrainingEvidence struct {
	Binding     Binding
	ReceiptHash string
}
type Metrics struct {
	BaselineLogLoss, CandidateLogLoss, BaselineAccuracy, CandidateAccuracy float64
	ProjectFolds, ImprovedFolds                                            int
	CrossProviderBaselineLogLoss, CrossProviderCandidateLogLoss            float64
}
type ControlScores struct{ Baseline, Candidate float64 }
type EvaluationRun struct {
	Binding                      Binding
	ReceiptHash, Set             string
	Combined, Sampled, WithoutW3 *Metrics
	KnownRelated, KnownUnrelated *ControlScores
}
type EvaluationEvidence struct {
	Expected                       Binding
	Training, ShuffledTraining     *TrainingEvidence
	Evaluation, ShuffledEvaluation *EvaluationRun
}
type Qualification struct {
	Verdict              Verdict  `json:"verdict"`
	Reasons              []string `json:"reasons"`
	SuppliedEvidenceOnly bool     `json:"supplied_evidence_only"`
	ExecutionVerified    bool     `json:"execution_verified"`
	PromotionAuthorized  bool     `json:"promotion_authorized"`
}
