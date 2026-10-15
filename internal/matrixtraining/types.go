// Package matrixtraining admits explicit, frozen offline evidence. It neither
// discovers live ledgers nor trains, activates, or promotes a scorer.
package matrixtraining

import "time"

const (
	W1                    = "W1"
	W2                    = "W2"
	W3                    = "W3"
	GoldSampled           = "sampled"
	GoldExplicit          = "explicit"
	GoldInline            = "inline"
	DeterministicBaseline = "deterministic-baseline"
)

type SessionRef struct {
	Provider string `json:"provider,omitempty"`
	Account  string `json:"account,omitempty"`
	NativeID string `json:"native_id,omitempty"`
	MatrixID string `json:"matrix_id,omitempty"`
}

type Session struct {
	Provider  string    `json:"provider"`
	Account   string    `json:"account"`
	NativeID  string    `json:"native_id"`
	MatrixID  string    `json:"matrix_id,omitempty"`
	Aliases   []string  `json:"aliases,omitempty"`
	Project   string    `json:"project"`
	StartedAt time.Time `json:"started_at"`
}

type Pair struct {
	A Session `json:"a"`
	B Session `json:"b"`
}

type RunSpec struct {
	Revision        string            `json:"revision"`
	EffectiveAt     time.Time         `json:"effective_at"`
	Cutoff          time.Time         `json:"cutoff"`
	Seed            string            `json:"seed"`
	Fold            string            `json:"fold"`
	HeldOutProjects []string          `json:"held_out_projects"`
	Participation   map[string]bool   `json:"participation"`
	InputHashes     map[string]string `json:"input_hashes"`
	FeatureHash     string            `json:"feature_hash"`
	W3JoinRule      string            `json:"w3_join_rule"`
}

type FeatureSnapshot struct {
	Revision string             `json:"revision"`
	Hash     string             `json:"hash"`
	Values   map[string]float64 `json:"values"`
}

type ReadField struct {
	Source string `json:"source"`
	Field  string `json:"field"`
}

type BaselineOffer struct {
	Score               float64   `json:"score"`
	ScorerKind          string    `json:"scorer_kind"`
	Revision            string    `json:"revision"`
	ObservedAt          time.Time `json:"observed_at"`
	FeatureSnapshotHash string    `json:"feature_snapshot_hash"`
}

type WeakRow struct {
	ID              string          `json:"id"`
	JudgmentEventID string          `json:"judgment_event_id"`
	Signal          string          `json:"signal"`
	Left            SessionRef      `json:"left"`
	Right           SessionRef      `json:"right"`
	Related         bool            `json:"related"`
	Confidence      float64         `json:"confidence"`
	JudgmentAt      time.Time       `json:"judgment_at"`
	Features        FeatureSnapshot `json:"features"`
	Reads           []ReadField     `json:"reads"`
	BaselineAtOffer *BaselineOffer  `json:"baseline_at_offer,omitempty"`
}

type GoldRow struct {
	ID         string     `json:"id"`
	Provenance string     `json:"provenance"`
	Left       SessionRef `json:"left"`
	Right      SessionRef `json:"right"`
	Related    *bool      `json:"related"`
	JudgmentAt time.Time  `json:"judgment_at"`
}

type ProjectDecision struct {
	Project  string `json:"project"`
	Included bool   `json:"included"`
	Reason   string `json:"reason"`
}

type AdmittedWeak struct {
	WeakRow
	Pair Pair `json:"pair"`
}

type AdmittedGold struct {
	GoldRow
	Pair Pair `json:"pair"`
}

type Rejection struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

type Admission struct {
	Spec          RunSpec           `json:"spec"`
	Participation []ProjectDecision `json:"participation"`
	Gold          []AdmittedGold    `json:"gold"`
	SampledGold   []AdmittedGold    `json:"sampled_gold"`
	Weak          []AdmittedWeak    `json:"weak"`
	WithoutW3     []AdmittedWeak    `json:"without_w3"`
	Rejected      []Rejection       `json:"rejected"`
}
