package sessiongraph

import (
	"math"
	"strings"
)

// SimilarityScorerRevision identifies the similarity algorithm and its
// item-local fallback policy, not an embedding model or learned link model.
const SimilarityScorerRevision = "matrix-similarity-v2-local-fallback"

// BackendDescriptor is caller-supplied backend identity. Unknown fields stay
// explicitly unknown; configuration alone does not establish model revision.
type BackendDescriptor struct {
	Backend  string `json:"backend"`
	Model    string `json:"model"`
	Revision string `json:"revision"`
}

type GenerateOptions struct {
	EmbeddingBackend BackendDescriptor
}

// LexicalSummaryCoverage observes the existing ASCII word-set representation.
// Its bins do not classify language or claim that a pair was lexically scored.
// RepeatedMeaningfulSummaries counts meaningful signature recurrence, not the
// existing pair-level boilerplate decisions (which also see empty signatures).
// A missing optional observation in historical graphs means unknown, not zero.
type LexicalSummaryCoverage struct {
	Tokenizer                   string `json:"tokenizer"`
	Summaries                   int    `json:"summaries"`
	EmptyWordSets               int    `json:"empty_word_sets"`
	ThinNonemptyWordSets        int    `json:"thin_nonempty_word_sets"`
	MeaningfulWordSets          int    `json:"meaningful_word_sets"`
	RepeatedMeaningfulSummaries int    `json:"repeated_meaningful_summaries"`
}

// ScorerProvenance records actual pair scoring, even when no edge survives its
// threshold. It is separate from Edge.ScoreSource's later learned-model stage.
type ScorerProvenance struct {
	Revision                  string                  `json:"revision"`
	ConfiguredBackend         string                  `json:"configured_backend"`
	AttemptedBackend          string                  `json:"attempted_backend"`
	EffectiveBackend          string                  `json:"effective_backend"`
	EmbeddingBackend          BackendDescriptor       `json:"embedding_backend"`
	EmbeddingCallbackAttempts int                     `json:"embedding_callback_attempts"`
	UsableEmbeddings          int                     `json:"usable_embeddings"`
	ItemFailureCauses         map[string]int          `json:"item_failure_causes"`
	CosinePairs               int                     `json:"cosine_pairs"`
	LexicalPairs              int                     `json:"lexical_pairs"`
	FallbackPairs             int                     `json:"fallback_pairs"`
	PairFallbackCauses        map[string]int          `json:"pair_fallback_causes"`
	SkippedLexicalPairs       int                     `json:"skipped_lexical_pairs"`
	LexicalSummaryCoverage    *LexicalSummaryCoverage `json:"lexical_summary_coverage,omitempty"`
}

// observeLexicalSummaryCoverage consumes already-built sets and frequencies.
// It never changes those maps or the scoring/suppression policy that uses them.
func observeLexicalSummaryCoverage(sets []map[string]bool, signatures map[string]int) *LexicalSummaryCoverage {
	coverage := &LexicalSummaryCoverage{Tokenizer: "ascii-word-set-v1", Summaries: len(sets)}
	for _, words := range sets {
		switch {
		case len(words) == 0:
			coverage.EmptyWordSets++
		case len(words) < minMeaningfulWords:
			coverage.ThinNonemptyWordSets++
		default:
			coverage.MeaningfulWordSets++
			if signatures[signature(words)] >= boilerplateMin {
				coverage.RepeatedMeaningfulSummaries++
			}
		}
	}
	return coverage
}

func newScorerProvenance(embedConfigured bool, opts GenerateOptions) *ScorerProvenance {
	knownOrUnknown := func(value string) string {
		if strings.TrimSpace(value) == "" {
			return "unknown"
		}
		return value
	}
	descriptor := opts.EmbeddingBackend
	descriptor.Backend = knownOrUnknown(descriptor.Backend)
	descriptor.Model = knownOrUnknown(descriptor.Model)
	descriptor.Revision = knownOrUnknown(descriptor.Revision)
	configured := "lexical_weighted_jaccard"
	if embedConfigured {
		configured = "embedding_cosine"
	}
	return &ScorerProvenance{
		Revision:           SimilarityScorerRevision,
		ConfiguredBackend:  configured,
		AttemptedBackend:   "not_attempted",
		EffectiveBackend:   "not_scored",
		EmbeddingBackend:   descriptor,
		ItemFailureCauses:  map[string]int{},
		PairFallbackCauses: map[string]int{},
	}
}

func (s *ScorerProvenance) finalize() {
	if s == nil {
		return
	}
	switch {
	case s.EmbeddingCallbackAttempts > 0:
		s.AttemptedBackend = "embedding_cosine"
	case s.LexicalPairs > 0:
		s.AttemptedBackend = "lexical_weighted_jaccard"
	default:
		s.AttemptedBackend = "not_attempted"
	}
	switch {
	case s.CosinePairs > 0 && s.LexicalPairs > 0:
		s.EffectiveBackend = "mixed"
	case s.CosinePairs > 0:
		s.EffectiveBackend = "embedding_cosine"
	case s.LexicalPairs > 0:
		s.EffectiveBackend = "lexical_weighted_jaccard"
	default:
		s.EffectiveBackend = "not_scored"
	}
}

// validateEmbeddingVector reports a closed, content-free item failure cause.
// Dimensions are compared per pair; this never establishes a global dimension
// from whichever item happened to appear first.
func validateEmbeddingVector(vector []float32) string {
	if len(vector) == 0 {
		return "empty_vector"
	}
	var squaredNorm float64
	for _, component := range vector {
		value := float64(component)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return "nonfinite_vector"
		}
		squaredNorm += value * value
	}
	if math.IsNaN(squaredNorm) || math.IsInf(squaredNorm, 0) {
		return "nonfinite_vector"
	}
	if squaredNorm <= 0 {
		return "zero_norm"
	}
	return ""
}
