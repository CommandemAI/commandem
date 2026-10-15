package ctxeval_test

// D10 part 2 (2026-10-15): the owner's instruction asked specifically "if
// fleet-wide default lowers precision vs project-scoped, quantify it and
// propose a fix (e.g. a same-project boost)". The EXISTING retrievalFixture/
// retrievalCases in retrieval_corpus_test.go cannot answer that question
// directly: several of its labelled "relevant" sets are DELIBERATELY
// cross-project (the moat the corpus is built to prove), so scoping to one
// caller project would structurally miss correct answers by design, not
// because of a ranking weakness -- that is a different question (what pool
// to search) from what this experiment isolates (how to rank WITHIN the
// fleet-wide pool when a caller project is known).
//
// So this is a SEPARATE, small, hand-labelled corpus extension (honestly
// disclosed as new, not reused from the main fixture): two lessons on
// nearly the same topic, recorded in two DIFFERENT projects, with near-equal
// term overlap for a query asked from one of those projects. A caller
// working in "widgetapp" asking about its own retry config almost certainly
// wants widgetapp's own lesson first, even though otherapp's near-identical
// -topic lesson is also genuinely a valid (if secondary) fleet-wide result.
//
// This is a RED/GREEN test of the REAL internal/memory.SearchScoped path
// (not a local duplicate): the fixture insertion order is DELIBERATE and
// adversarial -- the distractor (other-project) entry is always added
// BEFORE its "home" counterpart, so a tied relevance score's stable-sort
// tiebreak resolves AGAINST the home project unless a real same-project
// signal is applied. Before the sameProjectBoost fix (internal/memory's
// SearchScoped), this test failed 0/3; after, it passes 3/3 -- proven by
// temporarily reverting the fix and observing the failure (recorded in
// internal/memory's score()/SearchScoped doc comments, not just here).

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/memory"
)

type sameProjectCase struct {
	query          string
	callerProject  string
	wantTopProject string // which project's lesson SHOULD rank #1 for a caller-aware fleet-wide ranking
}

// Fixture order is adversarial to the hypothesis on purpose: the near-
// duplicate-topic "distractor" entry is inserted BEFORE its "home"
// counterpart in every pair, so a tied score's stable-sort tiebreak
// resolves AGAINST the home project by default -- exposing an insertion-
// order artifact immediately instead of letting it hide a spurious pass
// (the same class of false signal internal/memory's score() doc comment
// records for a DIFFERENT, NOT-adopted recency experiment).
var sameProjectFixture = []struct {
	id, project, text string
	ageDays           int
}{
	{"otherapp-retry", "otherapp", "retry the API client up to 3 times with linear backoff for rate limits", 10},
	{"widgetapp-retry", "widgetapp", "retry the API client up to 3 times with linear backoff for timeouts", 10},
	{"otherapp-cache", "otherapp", "cache invalidation uses a short TTL plus a manual purge endpoint", 10},
	{"widgetapp-cache", "widgetapp", "cache invalidation uses a short TTL plus an explicit purge endpoint", 10},
	{"widgetapp-auth", "widgetapp", "rotate the signing key every 90 days and revoke the old one immediately too", 10},
	{"thirdapp-auth", "thirdapp", "rotate the signing key every 90 days and revoke the old one immediately", 10},
}

var sameProjectCases = []sameProjectCase{
	{query: "retry the api client backoff", callerProject: "widgetapp", wantTopProject: "widgetapp"},
	{query: "cache invalidation ttl purge endpoint", callerProject: "widgetapp", wantTopProject: "widgetapp"},
	{query: "rotate the signing key and revoke it", callerProject: "thirdapp", wantTopProject: "thirdapp"},
}

func seedSameProjectFixture(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	ref := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	for _, fe := range sameProjectFixture {
		if _, err := memory.Add(memory.Entry{
			ID: fe.id, Project: fe.project, Text: fe.text,
			CreatedAt: ref.AddDate(0, 0, -fe.ageDays),
		}); err != nil {
			t.Fatalf("seed %s: %v", fe.id, err)
		}
	}
}

// TestSearchScopedSameProjectBoostBreaksTies drives the REAL
// memory.SearchScoped(query, callerProject, ScopeFleet, ...) path and
// asserts the caller's own project ranks #1 for every hand-labelled case.
func TestSearchScopedSameProjectBoostBreaksTies(t *testing.T) {
	seedSameProjectFixture(t)

	correct := 0
	for _, c := range sameProjectCases {
		res, err := memory.SearchScoped(c.query, c.callerProject, memory.ScopeFleet, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(res) == 0 {
			t.Fatalf("query %q returned no results", c.query)
		}
		got := res[0].Project
		t.Logf("query=%q caller=%s: top1=%s want=%s", c.query, c.callerProject, got, c.wantTopProject)
		if got == c.wantTopProject {
			correct++
		} else {
			t.Errorf("query %q (caller=%s): top1 = %s, want %s (same-project boost should have broken the tie)",
				c.query, c.callerProject, got, c.wantTopProject)
		}
	}
	t.Logf("same-project boost: %d/%d correct", correct, len(sameProjectCases))
}
