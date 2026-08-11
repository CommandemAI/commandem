package ctxeval

// Retrieval-quality metrics -- the IR half of the measurement layer (roadmap
// B3). These score a RANKED result list against a labelled relevant set for a
// single query. They are deterministic, pure, and dependency-free (no LLM
// judge, per the harness doctrine), so the ranker under test -- commandem's
// cross-project memory (internal/memory) -- can be regression-gated on
// standard numbers instead of a vibe.
//
// A query's ground truth is a SET of relevant ids (binary relevance: an id is
// relevant or it is not). The ranked list is the ordered ids the ranker
// returned, best first. All three metrics are in [0, 1], higher is better.

import (
	"math"
	"sort"
)

// PrecisionAtK is the fraction of the top-k results that are relevant. When k
// exceeds the number of results the denominator stays k (missing results
// count as non-relevant), which is the standard precision@k definition -- a
// ranker that returns too few relevant items is penalized, not flattered.
// k<=0 returns 0.
func PrecisionAtK(ranked []string, relevant map[string]bool, k int) float64 {
	if k <= 0 {
		return 0
	}
	hits := 0
	for i := 0; i < k && i < len(ranked); i++ {
		if relevant[ranked[i]] {
			hits++
		}
	}
	return float64(hits) / float64(k)
}

// ReciprocalRank is 1/rank of the FIRST relevant result (rank counted from 1),
// or 0 if none of the ranked results are relevant. This is the per-query term
// MRR averages.
func ReciprocalRank(ranked []string, relevant map[string]bool) float64 {
	for i, id := range ranked {
		if relevant[id] {
			return 1 / float64(i+1)
		}
	}
	return 0
}

// NDCGAtK is the normalized discounted cumulative gain at k for BINARY
// relevance: DCG = sum over the top-k of rel_i / log2(i+2) (i 0-based, so the
// first position's discount is log2(2)=1), divided by the ideal DCG (the same
// gains sorted best-first). Returns 0 when no relevant items exist for the
// query (an undefined IDCG is reported as 0, not NaN). k<=0 uses len(ranked).
func NDCGAtK(ranked []string, relevant map[string]bool, k int) float64 {
	if k <= 0 || k > len(ranked) {
		k = len(ranked)
	}
	var dcg float64
	for i := 0; i < k; i++ {
		if relevant[ranked[i]] {
			dcg += 1 / math.Log2(float64(i+2))
		}
	}
	// Ideal DCG: as many relevant items as exist, packed at the top, but no
	// more than k positions can be filled.
	nrel := len(relevant)
	if nrel > k {
		nrel = k
	}
	var idcg float64
	for i := 0; i < nrel; i++ {
		idcg += 1 / math.Log2(float64(i+2))
	}
	if idcg == 0 {
		return 0
	}
	return dcg / idcg
}

// RetrievalCase is one labelled (query, relevant-ids) example.
type RetrievalCase struct {
	Query    string   // human query the ranker is fed
	Relevant []string // ids that SHOULD rank at the top (binary relevance)
}

// RetrievalMetrics is the aggregate over a corpus of cases.
type RetrievalMetrics struct {
	Cases        int     `json:"cases"`
	K            int     `json:"k"`
	PrecisionAtK float64 `json:"precision_at_k"` // mean over cases
	MRR          float64 `json:"mrr"`            // mean reciprocal rank
	NDCGAtK      float64 `json:"ndcg_at_k"`      // mean nDCG@k
}

// RankFn returns the ranked ids (best first) for a query. The ranker under
// test is injected so the corpus runner stays independent of internal/memory
// (which would be an import cycle -- memory is the consumer here).
type RankFn func(query string) []string

// EvalRetrieval runs rank over every case and averages the three metrics at k.
// A corpus with no cases returns a zero-valued struct (Cases 0), never a
// division by zero.
func EvalRetrieval(cases []RetrievalCase, k int, rank RankFn) RetrievalMetrics {
	m := RetrievalMetrics{K: k}
	if len(cases) == 0 {
		return m
	}
	var sumP, sumRR, sumN float64
	for _, c := range cases {
		rel := make(map[string]bool, len(c.Relevant))
		for _, id := range c.Relevant {
			rel[id] = true
		}
		ranked := rank(c.Query)
		sumP += PrecisionAtK(ranked, rel, k)
		sumRR += ReciprocalRank(ranked, rel)
		sumN += NDCGAtK(ranked, rel, k)
	}
	n := float64(len(cases))
	m.Cases = len(cases)
	m.PrecisionAtK = sumP / n
	m.MRR = sumRR / n
	m.NDCGAtK = sumN / n
	return m
}

// RankedIDs is a helper for callers that already have (id, score) pairs: it
// returns the ids sorted by score descending (stable), which is the ranked
// list the metrics consume.
func RankedIDs(ids []string, scores []float64) []string {
	type pair struct {
		id string
		s  float64
	}
	ps := make([]pair, 0, len(ids))
	for i := range ids {
		var sc float64
		if i < len(scores) {
			sc = scores[i]
		}
		ps = append(ps, pair{ids[i], sc})
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].s > ps[j].s })
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.id
	}
	return out
}
