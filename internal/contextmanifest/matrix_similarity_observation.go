package contextmanifest

const (
	MatrixSimilarityObservationSchemaVersion = 1
	MatrixSimilarityObservationScope         = "graph_build"
	// This identifies the shared observation's currently admitted algorithm,
	// not a provider/model, per-edge method, learned overlay or feature schema.
	MatrixSimilarityObservationAlgorithm = "matrix-similarity-v2-local-fallback"
)

// MatrixSimilarityObservation is graph-wide BASE similarity provenance.
// Unknown states have zero counters because no counts are asserted; these are
// not measured-zero claims. No per-candidate or provider-call claim is made.
// Keep this a plain value: JSON/hash validation must not canonicalize incoming
// plan or preview fields before the existing integrity guards compare them.
type MatrixSimilarityObservation struct {
	SchemaVersion       int    `json:"schema_version"`
	Scope               string `json:"scope"`
	State               string `json:"state"`
	AlgorithmRevision   string `json:"algorithm_revision"`
	ConfiguredBackend   string `json:"configured_backend"`
	AttemptedBackend    string `json:"attempted_backend"`
	EffectiveBackend    string `json:"effective_backend"`
	CosinePairs         int    `json:"cosine_pairs"`
	LexicalPairs        int    `json:"lexical_pairs"`
	FallbackPairs       int    `json:"fallback_pairs"`
	SkippedLexicalPairs int    `json:"skipped_lexical_pairs"`
}

// CopyMatrixSimilarityObservation makes an independent value copy, preserving
// nil and every existing field verbatim. Use this for already-hashed plan ->
// preview -> manifest propagation, not Normalize, so tampering is still visible.
func CopyMatrixSimilarityObservation(value *MatrixSimilarityObservation) *MatrixSimilarityObservation {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func matrixUnknownSimilarityObservation(state string) *MatrixSimilarityObservation {
	return &MatrixSimilarityObservation{
		SchemaVersion: MatrixSimilarityObservationSchemaVersion,
		Scope:         MatrixSimilarityObservationScope, State: state,
		AlgorithmRevision: "unknown", ConfiguredBackend: "unknown",
		AttemptedBackend: "unknown", EffectiveBackend: "unknown",
	}
}

// NewLegacyMatrixSimilarityObservation records explicit absence of source
// graph provenance. Omitted fields in old plans remain nil unless a producer
// explicitly constructs this new observation.
func NewLegacyMatrixSimilarityObservation() *MatrixSimilarityObservation {
	return matrixUnknownSimilarityObservation("legacy_unknown")
}

// NormalizeMatrixSimilarityObservation admits NEW source-bound observations
// only. Unsupported/malformed provenance becomes closed invalid_recorded
// metadata, never an error, grant, refusal or ranking decision. Do not call this
// on incoming already-hashed plans/previews; copy those verbatim instead.
func NormalizeMatrixSimilarityObservation(value *MatrixSimilarityObservation) *MatrixSimilarityObservation {
	if value == nil {
		return nil
	}
	invalid := matrixUnknownSimilarityObservation("invalid_recorded")
	if value.SchemaVersion != MatrixSimilarityObservationSchemaVersion || value.Scope != MatrixSimilarityObservationScope {
		return invalid
	}
	switch value.State {
	case "legacy_unknown":
		legacy := NewLegacyMatrixSimilarityObservation()
		if *value == *legacy {
			return CopyMatrixSimilarityObservation(value)
		}
		return invalid
	case "invalid_recorded":
		return invalid
	case "recorded":
		if matrixRecordedSimilarityValid(*value) {
			return CopyMatrixSimilarityObservation(value)
		}
	}
	return invalid
}

func matrixRecordedSimilarityValid(value MatrixSimilarityObservation) bool {
	if value.AlgorithmRevision != MatrixSimilarityObservationAlgorithm || value.CosinePairs < 0 || value.LexicalPairs < 0 || value.FallbackPairs < 0 || value.SkippedLexicalPairs < 0 {
		return false
	}
	expected := "not_scored"
	if value.CosinePairs > 0 && value.LexicalPairs > 0 {
		expected = "mixed"
	} else if value.CosinePairs > 0 {
		expected = "embedding_cosine"
	} else if value.LexicalPairs > 0 {
		expected = "lexical_weighted_jaccard"
	}
	if value.EffectiveBackend != expected {
		return false
	}
	switch value.ConfiguredBackend {
	case "lexical_weighted_jaccard":
		if value.CosinePairs != 0 || value.FallbackPairs != 0 {
			return false
		}
		if value.LexicalPairs > 0 {
			return value.AttemptedBackend == "lexical_weighted_jaccard"
		}
		// The source counter deliberately excludes skipped boilerplate pairs.
		return value.AttemptedBackend == "not_attempted"
	case "embedding_cosine":
		if value.FallbackPairs != value.LexicalPairs {
			return false
		}
		if value.AttemptedBackend == "embedding_cosine" {
			return true
		}
		// Empty graph: no callback. A one-node graph can have all pair counts zero
		// but an actual embedding attempt, which is admitted by the branch above.
		return value.AttemptedBackend == "not_attempted" && value.CosinePairs == 0 && value.LexicalPairs == 0 && value.SkippedLexicalPairs == 0
	default:
		return false
	}
}
