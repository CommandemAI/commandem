package memory

import (
	"math"
	"sort"
	"strings"
	"time"
)

// Semantic-ranking tuning. Cosine similarities for related text typically land
// well above semanticFloor; keywordFallbackBase sits just below the semantic
// band so a not-yet-reindexed entry (no embedding) still surfaces on a keyword
// hit, ranked beneath true semantic matches. Recency is only a faint tiebreak.
const (
	semanticFloor       = 0.20 // minimum cosine to count as related
	keywordFallbackBase = 0.15 // base score for a keyword-only (un-embedded) hit
	recencyWeight       = 0.02 // tiebreaker weight; relevance stays primary
)

// rankSemantic is the pure vector-ranking helper. Production retrieval adds
// namespace admission through rankSemanticWithAdmission. Invalid vectors use
// the existing low term-overlap fallback, preserving the original Entry bytes.
func rankSemantic(pool []Entry, qv []float32, terms []string, now time.Time, limit int) []Scored {
	return rankSemanticWithAdmission(pool, qv, terms, now, limit, nil)
}

func rankSemanticWithAdmission(pool []Entry, qv []float32, terms []string, now time.Time, limit int, admit func(Entry) bool) []Scored {
	var scored []Scored
	for _, e := range pool {
		var s float64
		if ValidateVector(qv, 0) == nil && ValidateVector(e.Embedding, len(qv)) == nil && (admit == nil || admit(e)) {
			c := cosine(qv, e.Embedding)
			if c < semanticFloor {
				continue // unrelated; drop
			}
			s = c
		} else {
			hay := tokenSet(e.Text + " " + strings.Join(e.Tags, " ") + " " + e.Kind)
			var hits float64
			for _, t := range terms {
				if hay[t] {
					hits++
				}
			}
			if hits == 0 {
				continue
			}
			s = keywordFallbackBase + 0.01*hits
		}
		s += recencyWeight * recencyNorm(e.CreatedAt, now)
		scored = append(scored, Scored{Entry: e, Score: s})
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	if limit > 0 && len(scored) > limit {
		scored = scored[:limit]
	}
	return scored
}

// Missing vectors already use lexical fallback. Retained vectors that cannot
// be compared need an explicit rebuild, not a guessed namespace or zero score.
func embeddingEntryFallbackReason(e Entry, querySpace EmbeddingSpace) string {
	if len(e.Embedding) == 0 {
		return ""
	}
	if ValidateVector(e.Embedding, 0) != nil {
		return "invalid_row_embedding"
	}
	if e.EmbeddingSpace == nil || !e.EmbeddingSpace.Compatible(*e.EmbeddingSpace) {
		return "unknown_embedding_namespace"
	}
	if ValidateVector(e.Embedding, e.EmbeddingSpace.Dimensions) != nil {
		return "invalid_row_embedding"
	}
	if !querySpace.Compatible(*e.EmbeddingSpace) {
		return "incompatible_embedding_namespace"
	}
	return ""
}

func embeddingPoolFallbackReason(pool []Entry, space EmbeddingSpace) string {
	priority := map[string]int{"": 0, "incompatible_embedding_namespace": 1, "unknown_embedding_namespace": 2, "invalid_row_embedding": 3}
	reason := ""
	for _, e := range pool {
		if candidate := embeddingEntryFallbackReason(e, space); priority[candidate] > priority[reason] {
			reason = candidate
		}
	}
	return reason
}

// recencyNorm is 1 for a just-now entry decaying linearly to 0 by ~90 days.
func recencyNorm(t, now time.Time) float64 {
	d := now.Sub(t).Hours() / 24 / 90
	if d < 0 {
		d = 0
	}
	if d > 1 {
		d = 1
	}
	return 1 - d
}

// cosine is the cosine similarity of two equal-length vectors, in [-1, 1].
// Invalid inputs return 0. Callers must admit namespace compatibility separately;
// a shared dimension is not evidence that two vectors use the same model.
func cosine(a, b []float32) float64 {
	if ValidateVector(a, 0) != nil || ValidateVector(b, len(a)) != nil {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
