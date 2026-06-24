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

// rankSemantic scores pool against a query embedding: cosine for entries that
// HAVE an embedding, a low term-overlap fallback for those that don't (so an
// entry recorded before embeddings were configured still appears, ranked below
// real semantic matches). Pure -- no network -- so it is unit-tested with
// fixture vectors. After `recall --reindex` every entry has an embedding and
// this is pure cosine.
func rankSemantic(pool []Entry, qv []float32, terms []string, now time.Time, limit int) []Scored {
	var scored []Scored
	for _, e := range pool {
		var s float64
		if len(e.Embedding) > 0 {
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
// Mismatched lengths (e.g. an entry embedded by a different model) or a zero
// vector return 0, so such an entry is simply treated as unrelated.
func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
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
