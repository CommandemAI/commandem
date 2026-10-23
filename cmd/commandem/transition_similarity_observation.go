package main

import (
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// transitionSimilarityObservation copies only bounded closed BASE scorer
// fields at the NEW source snapshot boundary. It describes the whole graph
// build, not selected candidates, provider calls or a later learned overlay.
// Existing transition kind/version/ranking decisions remain independent.
func transitionSimilarityObservation(graph sessiongraph.Graph) *contextmanifest.MatrixSimilarityObservation {
	if graph.Scorer == nil {
		return contextmanifest.NewLegacyMatrixSimilarityObservation()
	}
	source := graph.Scorer
	value := &contextmanifest.MatrixSimilarityObservation{
		SchemaVersion: contextmanifest.MatrixSimilarityObservationSchemaVersion,
		Scope:         contextmanifest.MatrixSimilarityObservationScope,
		State:         "recorded", AlgorithmRevision: source.Revision,
		ConfiguredBackend: source.ConfiguredBackend,
		AttemptedBackend:  source.AttemptedBackend,
		EffectiveBackend:  source.EffectiveBackend,
		CosinePairs:       source.CosinePairs, LexicalPairs: source.LexicalPairs,
		FallbackPairs: source.FallbackPairs, SkippedLexicalPairs: source.SkippedLexicalPairs,
	}
	return contextmanifest.NormalizeMatrixSimilarityObservation(value)
}
