package ctxeval

import (
	"math"
	"testing"
)

func rel(ids ...string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func approx(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %.12f, want %.12f", name, got, want)
	}
}

func TestPrecisionAtK(t *testing.T) {
	ranked := []string{"a", "b", "c", "d"}
	r := rel("a", "c")
	// top-1: a is relevant -> 1/1
	approx(t, "p@1", PrecisionAtK(ranked, r, 1), 1.0)
	// top-2: a relevant, b not -> 1/2
	approx(t, "p@2", PrecisionAtK(ranked, r, 2), 0.5)
	// top-3: a, c relevant -> 2/3
	approx(t, "p@3", PrecisionAtK(ranked, r, 3), 2.0/3.0)
	// k past the list: 2 relevant / denominator 6 (missing count as miss)
	approx(t, "p@6", PrecisionAtK(ranked, r, 6), 2.0/6.0)
	// k<=0
	approx(t, "p@0", PrecisionAtK(ranked, r, 0), 0.0)
	// no relevant
	approx(t, "p none", PrecisionAtK(ranked, rel("z"), 3), 0.0)
}

func TestReciprocalRank(t *testing.T) {
	ranked := []string{"a", "b", "c"}
	approx(t, "rr first", ReciprocalRank(ranked, rel("a")), 1.0)
	approx(t, "rr second", ReciprocalRank(ranked, rel("b")), 0.5)
	approx(t, "rr third", ReciprocalRank(ranked, rel("c")), 1.0/3.0)
	// first relevant wins even if more follow
	approx(t, "rr first-of-many", ReciprocalRank(ranked, rel("b", "c")), 0.5)
	// none relevant
	approx(t, "rr none", ReciprocalRank(ranked, rel("z")), 0.0)
	// empty list
	approx(t, "rr empty", ReciprocalRank(nil, rel("a")), 0.0)
}

func TestNDCGAtK(t *testing.T) {
	// Perfect ranking: relevant items first -> nDCG 1.
	ranked := []string{"a", "b", "c", "d"}
	approx(t, "ndcg perfect", NDCGAtK(ranked, rel("a", "b"), 4), 1.0)

	// One relevant at position 2 (0-based idx 1): DCG = 1/log2(3).
	// Only one relevant item -> IDCG = 1/log2(2) = 1. nDCG = 1/log2(3).
	want := (1 / math.Log2(3)) / 1.0
	approx(t, "ndcg pos2", NDCGAtK(ranked, rel("b"), 4), want)

	// Two relevant, at positions 1 and 3 (idx 0 and 2):
	// DCG = 1/log2(2) + 1/log2(4) = 1 + 0.5 = 1.5
	// IDCG (both at top) = 1/log2(2) + 1/log2(3) = 1 + 1/log2(3)
	dcg := 1.0 + 1.0/math.Log2(4)
	idcg := 1.0 + 1.0/math.Log2(3)
	approx(t, "ndcg a,c", NDCGAtK(ranked, rel("a", "c"), 4), dcg/idcg)

	// No relevant -> 0, not NaN.
	approx(t, "ndcg none", NDCGAtK(ranked, rel("z"), 4), 0.0)

	// k clamps IDCG: with k=1 and two relevant, IDCG uses one slot.
	// ranked top-1 is "a" (relevant) -> DCG = 1, IDCG = 1 -> 1.0
	approx(t, "ndcg k1 hit", NDCGAtK(ranked, rel("a", "c"), 1), 1.0)
	// top-1 is "a", but "a" not relevant here -> DCG 0 -> 0
	approx(t, "ndcg k1 miss", NDCGAtK(ranked, rel("c", "d"), 1), 0.0)
}

func TestRankedIDs(t *testing.T) {
	ids := []string{"a", "b", "c"}
	scores := []float64{0.1, 0.9, 0.5}
	got := RankedIDs(ids, scores)
	want := []string{"b", "c", "a"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("RankedIDs = %v, want %v", got, want)
		}
	}
	// Stable on ties: equal scores keep input order.
	got2 := RankedIDs([]string{"x", "y", "z"}, []float64{1, 1, 1})
	for i, w := range []string{"x", "y", "z"} {
		if got2[i] != w {
			t.Fatalf("tie-stable RankedIDs = %v", got2)
		}
	}
}

func TestEvalRetrievalAggregates(t *testing.T) {
	cases := []RetrievalCase{
		{Query: "q1", Relevant: []string{"a"}}, // perfect
		{Query: "q2", Relevant: []string{"b"}}, // relevant at rank 2
	}
	// Deterministic ranker: q1 -> [a,x], q2 -> [x,b].
	rank := func(q string) []string {
		if q == "q1" {
			return []string{"a", "x"}
		}
		return []string{"x", "b"}
	}
	m := EvalRetrieval(cases, 2, rank)
	if m.Cases != 2 || m.K != 2 {
		t.Fatalf("meta: cases=%d k=%d", m.Cases, m.K)
	}
	// p@2: q1 = 1/2 (a hit, x miss), q2 = 1/2 (x miss, b hit) -> mean 0.5
	approx(t, "mean p@2", m.PrecisionAtK, 0.5)
	// MRR: q1 = 1, q2 = 1/2 -> mean 0.75
	approx(t, "mean mrr", m.MRR, 0.75)
	// nDCG@2: q1 = 1 (a at top), q2 = (1/log2(3))/1 (b at pos2)
	nq2 := (1 / math.Log2(3))
	approx(t, "mean ndcg", m.NDCGAtK, (1.0+nq2)/2.0)

	// Empty corpus is a zero struct, no panic.
	if z := EvalRetrieval(nil, 3, rank); z.Cases != 0 {
		t.Errorf("empty corpus: %+v", z)
	}
}
