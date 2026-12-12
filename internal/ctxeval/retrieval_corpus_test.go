package ctxeval_test

// Retrieval-quality benchmark for the cross-project memory ranker (roadmap
// B3). The memory-seed is the ONE context artifact measured to HELP (+100pt in
// the with/without A/B), yet the retrieval that feeds `recall` /
// `autopilot --seed` was itself unmeasured. This test measures the TERM-OVERLAP
// ranker (the always-available, no-dependency path) against a hand-authored
// labelled corpus and GATES it: a future ranker change that silently degrades
// retrieval fails here.
//
// It lives in ctxeval (not internal/memory) on purpose: ctxeval already
// depends on memory transitively (ctxeval -> brief -> memory), so importing
// memory here is acyclic, whereas a test IN internal/memory importing ctxeval
// would be a cycle. The metrics under test (PrecisionAtK / MRR / NDCGAtK /
// EvalRetrieval) are the ones defined in retrieval.go.
//
// Hermetic + deterministic: a SELF-CONTAINED synthetic fixture (never the
// user's real memory.jsonl), an isolated temp HOME, and CreatedAt pinned to a
// fixed reference time so the recency tiebreak is stable across machines and
// clocks. The embedding variants (remote / apple) need external services, so
// they are OPT-IN behind the same COMMANDEM_EMBED_MODEL config the rest of the
// codebase uses -- see TestRetrievalQualityEmbedding, skipped when unconfigured.
//
// Baselines and metric definitions are documented in the retrieval quality note (internal);
// keep them in sync when the fixture or ranker changes.

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/memory"
)

// evalRefTime pins the fixture's recency signal. Entries are dated relative to
// it so the term-overlap score()'s recency tiebreak is deterministic; queries
// are authored so relevance is decided by term overlap, with recency only
// breaking genuine ties (as in production).
var evalRefTime = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)

// fixtureEntry is a corpus lesson with a STABLE id (so relevance labels can
// reference it) and an age-in-days offset from evalRefTime.
type fixtureEntry struct {
	id      string
	project string
	kind    string
	text    string
	tags    []string
	ageDays int
}

// retrievalFixture is a small, realistic, SYNTHETIC memory store: 14 lessons
// across several projects and topics, hand-authored so each labelled query has
// a known-relevant answer set. It deliberately includes near-miss distractors
// (entries sharing a word with a query but not truly relevant) so the metrics
// have something to discriminate.
var retrievalFixture = []fixtureEntry{
	// -- retry / flaky-test cluster --
	{"retry-mutex", "beacon", memory.KindFix, "the flaky retry race was a missing mutex on the stdin queue", []string{"concurrency", "flaky"}, 3},
	{"retry-backoff", "climber", memory.KindPattern, "retry with exponential backoff for the network calls", []string{"network"}, 10},
	{"retry-jitter", "polaris", memory.KindPattern, "add jitter to retry backoff so clients do not stampede the server", nil, 20},
	// -- deadlock cluster --
	{"deadlock-pool", "beacon", memory.KindMistake, "deadlock in the worker pool when a channel closed under load", []string{"concurrency"}, 5},
	{"deadlock-lock-order", "polaris", memory.KindFix, "fixed a deadlock by taking the two mutexes in a fixed lock order", []string{"concurrency"}, 15},
	// -- swiftui / menubar render cluster --
	{"render-storm", "polaris", memory.KindFix, "the render storm came from a Menu building its content eagerly on every body eval", []string{"swiftui", "perf"}, 2},
	{"render-observable", "polaris", memory.KindPattern, "make the model Observable so a change re-renders only the views that read it", []string{"swiftui", "perf"}, 8},
	{"menubar-swift", "polaris", memory.KindNote, "the menubar is a SwiftUI app that consumes the stream NDJSON", []string{"swiftui"}, 30},
	// -- secrets / redaction cluster --
	{"secrets-redact", "polaris", memory.KindPattern, "redact API keys and tokens from log and diff output before display", []string{"security"}, 12},
	{"secrets-gitignore", "climber", memory.KindDecision, "keep credentials in a gitignored env file, never commit a token", []string{"security"}, 40},
	// -- json / contract cluster --
	{"json-additive", "polaris", memory.KindDecision, "state file evolution is additive only so an older binary never strips new fields", []string{"contract"}, 25},
	{"json-quarantine", "polaris", memory.KindPattern, "quarantine a corrupt json state file to name.corrupt and self-heal empty", []string{"contract"}, 18},
	// -- distractors (share a token with a query but are not the target) --
	{"queue-drain", "polaris", memory.KindNote, "the runner drains the agent queue single-flight under a quota flock", []string{"agent"}, 6},
	{"stdin-autoqueue", "polaris", memory.KindNote, "claude auto-queues a mid-turn stdin message as the next turn", nil, 22},
}

// retrievalCases are the labelled (query, relevant-id) pairs. Relevance is
// hand-authored: the ids a good ranker SHOULD surface at the top for the query.
var retrievalCases = []ctxeval.RetrievalCase{
	{Query: "flaky retry race condition", Relevant: []string{"retry-mutex", "retry-backoff", "retry-jitter"}},
	{Query: "retry backoff jitter for network calls", Relevant: []string{"retry-backoff", "retry-jitter"}},
	{Query: "deadlock in the worker pool", Relevant: []string{"deadlock-pool", "deadlock-lock-order"}},
	{Query: "fix a mutex lock order deadlock", Relevant: []string{"deadlock-lock-order", "deadlock-pool"}},
	{Query: "swiftui render storm performance", Relevant: []string{"render-storm", "render-observable"}},
	{Query: "make the model observable to reduce re-renders", Relevant: []string{"render-observable"}},
	{Query: "redact secrets tokens from output", Relevant: []string{"secrets-redact", "secrets-gitignore"}},
	{Query: "never commit credentials keep them gitignored", Relevant: []string{"secrets-gitignore"}},
	{Query: "additive json state file contract", Relevant: []string{"json-additive", "json-quarantine"}},
	{Query: "quarantine a corrupt state file and self-heal", Relevant: []string{"json-quarantine"}},
}

// evalK is the cutoff for precision@k / nDCG@k. Chosen at 3: the memory-seed
// injects a handful of lessons (buildMemorySeed caps at 3), so top-3 quality
// is what actually reaches the agent.
const evalK = 3

// seedFixture writes the synthetic corpus into an isolated temp HOME (never the
// real store) and returns a ranker over the real memory.Search term-overlap
// path.
func seedFixture(t *testing.T) ctxeval.RankFn {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	// Force term-overlap: no embedding backend configured.
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	t.Setenv("COMMANDEM_EMBED_URL", "")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	for _, fe := range retrievalFixture {
		_, err := memory.Add(memory.Entry{
			ID:        fe.id,
			Project:   fe.project,
			Kind:      fe.kind,
			Text:      fe.text,
			Tags:      fe.tags,
			CreatedAt: evalRefTime.AddDate(0, 0, -fe.ageDays),
		})
		if err != nil {
			t.Fatalf("seed %s: %v", fe.id, err)
		}
	}
	return func(query string) []string {
		res, err := memory.Search(query, "", 0) // cross-project, unlimited
		if err != nil {
			t.Fatalf("Search(%q): %v", query, err)
		}
		ids := make([]string, len(res))
		for i, r := range res {
			ids[i] = r.ID
		}
		return ids
	}
}

// TestRetrievalQualityBaseline is the REGRESSION GATE. It measures the term-
// overlap ranker over the labelled fixture and asserts precision@3, MRR, and
// nDCG@3 do not fall below the documented baseline. The floors sit just under
// the measured values (recorded in the retrieval quality note (internal)), so ordinary
// noise passes but a real degradation (a ranker change that mis-orders the
// corpus) fails.
func TestRetrievalQualityBaseline(t *testing.T) {
	rank := seedFixture(t)
	m := ctxeval.EvalRetrieval(retrievalCases, evalK, rank)

	t.Logf("term-overlap retrieval over %d cases @k=%d: precision@k=%.4f MRR=%.4f nDCG@k=%.4f",
		m.Cases, m.K, m.PrecisionAtK, m.MRR, m.NDCGAtK)

	// Documented baselines (see the retrieval quality note (internal)). These are floors:
	// the measured values are at or above them. Bump the doc AND these floors
	// together when a deliberate ranker improvement raises the measured score.
	// Measured on this fixture (2026-10-15, after the D10-part-2 IDF-weighting
	// change -- see internal/memory's score() doc comment for the mechanism
	// and the retrieval quality note (internal) for the before/after table):
	// precision@3=0.5667, MRR=1.0000, nDCG@3=0.9533 (previously 0.5333 /
	// 1.0000 / 0.9226 under raw-hit-count term weighting). precision@3 is
	// capped below 1.0 by construction -- several queries have only 1-2 truly
	// relevant items, so a perfect ranker still scores <1 at k=3 (missing
	// relevant items count as misses in the k denominator). The floors sit a
	// small margin under the measured values.
	const (
		minPrecisionAtK = 0.56
		minMRR          = 0.95
		minNDCGAtK      = 0.93
	)
	if m.Cases != len(retrievalCases) {
		t.Fatalf("evaluated %d cases, want %d", m.Cases, len(retrievalCases))
	}
	if m.PrecisionAtK < minPrecisionAtK {
		t.Errorf("precision@%d = %.4f dropped below baseline %.2f", evalK, m.PrecisionAtK, minPrecisionAtK)
	}
	if m.MRR < minMRR {
		t.Errorf("MRR = %.4f dropped below baseline %.2f", m.MRR, minMRR)
	}
	if m.NDCGAtK < minNDCGAtK {
		t.Errorf("nDCG@%d = %.4f dropped below baseline %.2f", evalK, m.NDCGAtK, minNDCGAtK)
	}
}

// TestRetrievalQualityEmbedding runs the SAME corpus + metrics against the
// SEMANTIC ranker when an embedding backend is configured (COMMANDEM_EMBED_MODEL
// + a URL, or =apple with the helper installed). It is OPT-IN: skipped when
// unconfigured, so the default suite stays hermetic. This is the seam
// benchmark-roadmap B3 asks for -- term-overlap vs embeddings vs the apple
// on-device embedder on one corpus.
//
// It does NOT gate (embedding quality is model-dependent); it reports the three
// metrics for comparison against the term-overlap baseline above.
func TestRetrievalQualityEmbedding(t *testing.T) {
	if !memory.EmbedAvailable() {
		t.Skip("no embedding backend configured (set COMMANDEM_EMBED_MODEL + URL, or =apple); skipping semantic variant")
	}
	// Seed with embeddings ON: Add computes an embedding per entry when
	// EmbedAvailable, so Search takes the semantic path.
	t.Setenv("HOME", t.TempDir())
	for _, fe := range retrievalFixture {
		if _, err := memory.Add(memory.Entry{
			ID: fe.id, Project: fe.project, Kind: fe.kind, Text: fe.text,
			Tags: fe.tags, CreatedAt: evalRefTime.AddDate(0, 0, -fe.ageDays),
		}); err != nil {
			t.Fatalf("seed %s: %v", fe.id, err)
		}
	}
	rank := func(query string) []string {
		res, err := memory.Search(query, "", 0)
		if err != nil {
			t.Fatalf("Search(%q): %v", query, err)
		}
		ids := make([]string, len(res))
		for i, r := range res {
			ids[i] = r.ID
		}
		return ids
	}
	m := ctxeval.EvalRetrieval(retrievalCases, evalK, rank)
	t.Logf("SEMANTIC retrieval over %d cases @k=%d: precision@k=%.4f MRR=%.4f nDCG@k=%.4f",
		m.Cases, m.K, m.PrecisionAtK, m.MRR, m.NDCGAtK)
}
