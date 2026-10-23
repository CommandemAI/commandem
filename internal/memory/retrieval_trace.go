package memory

import "strings"

const searchAlgorithmRevision = "memory-scoped-ranking-v1"

// SearchTrace describes the query-ranking branch used by one search. It does
// not attest provider requests, model identity, vector compatibility, or the
// scoring method of each individual result.
type SearchTrace struct {
	// ConfiguredBackend is the requested route: none, apple, or remote. It
	// remains apple or remote when that route is unavailable.
	ConfiguredBackend string `json:"configured_backend"`
	// Attempted means the search called Embed, not that a provider received it.
	Attempted bool `json:"attempted"`
	// EffectiveRanker is none before ranking, term-overlap, or embedding.
	// embedding names the existing hybrid algorithm: cosine for embedded rows
	// and keyword fallback for rows without vectors, including an empty result.
	EffectiveRanker string `json:"effective_ranker"`
	// FallbackReason is empty, embedding_unavailable, query_embedding_failed,
	// or empty_query_embedding. Raw backend errors are never retained here.
	FallbackReason string `json:"fallback_reason,omitempty"`
	// AlgorithmRevision identifies Commandem's ranking code, not a model.
	AlgorithmRevision string `json:"algorithm_revision"`
	// ModelRevision remains unknown because embedding responses do not attest it.
	ModelRevision string `json:"model_revision"`
}

func newSearchTrace() SearchTrace {
	backend := "remote"
	switch strings.ToLower(strings.TrimSpace(embedModel())) {
	case "":
		backend = "none"
	case "apple":
		backend = "apple"
	}
	return SearchTrace{ConfiguredBackend: backend, EffectiveRanker: "none",
		AlgorithmRevision: searchAlgorithmRevision, ModelRevision: "unknown"}
}
