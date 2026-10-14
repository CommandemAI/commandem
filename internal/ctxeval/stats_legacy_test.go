package ctxeval

import (
	"testing"
	"time"
)

// These tests cover resolveLegacyRunIDs: the fallback that recovers pairing
// provenance for rows logged before run_id existed (every `measure --execute`
// before 2026-10-03, commit 0027f9029). 934 of the 974 real rows on file when
// this was written carry no run_id; without the fallback, identityOfPair
// collapses every one of them onto the same empty-run_id key per legacy
// identity, which the ambiguous-identity guard (added by that same commit,
// correctly, to stop a real latest-wins data-loss bug) then excludes wholesale
// -- including the "cross-project memory seed" row that is the headline
// evidence for the README's "Measured, not stockpiled" claim.

func legacyTS(base time.Time, offsetSeconds float64) time.Time {
	return base.Add(time.Duration(offsetSeconds * float64(time.Second)))
}

// TestResolveLegacyRunIDsRecoversMultiSessionAccumulation reproduces the real
// shape found in measurements.jsonl: several separate `measure --execute`
// invocations, each contributing one without-then-with pair for the same
// task/trial identity, spread days apart, none carrying a run_id. Before this
// fix, Summarize reported NO-DATA for this exact pattern (the claude
// cross-project-memory-seed row, confirmed against the real archive); the fix
// must recover all N pairs.
func TestResolveLegacyRunIDsRecoversMultiSessionAccumulation(t *testing.T) {
	mk := func(ts time.Time, arm string, pass bool) Result {
		return Result{Task: "seed-nonderivable", Artifact: "cross-project memory seed",
			Model: "claude", Battery: "v1", Trial: 1, TS: ts, Arm: arm, Pass: pass}
	}
	var rows []Result
	day := time.Date(2026, 7, 25, 22, 25, 0, 0, time.UTC)
	// Six separate invocations, days apart (as in the real archive), each
	// contributing one without-then-with pair at trial=1. MinPairs is 6 --
	// below that even a perfect sweep reports UNDERPOWERED by design, so six
	// sessions is the smallest fixture that can honestly reach HELPS.
	for i := 0; i < 6; i++ {
		session := day.Add(time.Duration(i) * 11 * 24 * time.Hour)
		rows = append(rows, mk(session, ArmWithout, false), mk(legacyTS(session, 5), ArmWith, true))
	}

	sums := Summarize(rows, []Task{{ID: "seed-nonderivable", Artifact: "cross-project memory seed"}})
	if len(sums) != 1 {
		t.Fatalf("got %d summaries, want 1: %+v", len(sums), sums)
	}
	s := sums[0]
	if s.WithN != 6 || s.WithPass != 6 || s.WithoutN != 6 || s.WithoutPass != 0 {
		t.Fatalf("counts not recovered: with=%d/%d without=%d/%d", s.WithPass, s.WithN, s.WithoutPass, s.WithoutN)
	}
	if s.Pairs != 6 || s.AmbiguousPairs != 0 {
		t.Fatalf("pairs=%d ambiguous=%d, want 6 pairs / 0 ambiguous", s.Pairs, s.AmbiguousPairs)
	}
	if s.Verdict != "HELPS" {
		t.Errorf("verdict = %q, want HELPS (6/6 with vs 0/6 without, all discordant)", s.Verdict)
	}
}

// TestResolveLegacyRunIDsLeavesModernRowsUntouched: a row that already
// carries a run_id must never be re-keyed by the fallback, even when a
// legacy row for the identical identity sits right next to it in time (the
// fallback only fires on RunID == "").
func TestResolveLegacyRunIDsLeavesModernRowsUntouched(t *testing.T) {
	base := time.Date(2026, 10, 13, 10, 0, 0, 0, time.UTC)
	modernWithout := Result{Task: "t", Artifact: "A", Model: "claude", Battery: "v2", Trial: 1,
		RunID: "run-xyz", TS: base, Arm: ArmWithout, Pass: false}
	modernWith := Result{Task: "t", Artifact: "A", Model: "claude", Battery: "v2", Trial: 1,
		RunID: "run-xyz", TS: legacyTS(base, 3), Arm: ArmWith, Pass: true}
	rows := []Result{modernWithout, modernWith}

	out := resolveLegacyRunIDs(rows)
	if out[0].RunID != "run-xyz" || out[1].RunID != "run-xyz" {
		t.Fatalf("modern run_id rewritten: %+v", out)
	}
	pc := PairUp(out)["A"]
	if pc.Pairs != 1 || pc.WithOnly != 1 {
		t.Fatalf("modern pair not preserved: %+v", pc)
	}
}

// TestResolveLegacyRunIDsStillExcludesDegenerateTies pins the exact
// adversarial fixture TestPairUpRefusesAmbiguousLegacyDuplicates uses (four
// rows, same identity, no distinguishing timestamp -- the historical bug the
// run_id/ambiguity guard was built to catch) through the fallback directly.
// Equal timestamps cannot be ordered, so the whole group must be left alone:
// no fabricated pairing, same outcome as before this fix existed.
func TestResolveLegacyRunIDsStillExcludesDegenerateTies(t *testing.T) {
	rows := []Result{
		{Task: "same", Artifact: "A", Trial: 1, Arm: ArmWithout, Pass: true},
		{Task: "same", Artifact: "A", Trial: 1, Arm: ArmWith, Pass: false},
		{Task: "same", Artifact: "A", Trial: 1, Arm: ArmWithout, Pass: false},
		{Task: "same", Artifact: "A", Trial: 1, Arm: ArmWith, Pass: true},
	}
	out := resolveLegacyRunIDs(rows)
	for i, r := range out {
		if r.RunID != "" {
			t.Fatalf("row %d got a synthetic run_id from a tied-timestamp group: %+v", i, r)
		}
	}
	if pairs := PairUp(out)["A"].Pairs; pairs != 0 {
		t.Fatalf("tied-timestamp duplicates produced %d fabricated pairs, want 0", pairs)
	}
}

// TestResolveLegacyRunIDsOrphansBrokenAlternation is the genuinely ambiguous
// case the task calls for: real, DISTINCT timestamps, but the alternation
// breaks (two withouts with no with between them -- e.g. an invocation whose
// with-arm call never made it into the log). The two withouts must NOT be
// treated as a pair, and must not silently consume the with-arm row that
// follows; only the legitimately alternating pairs in the group may count.
func TestResolveLegacyRunIDsOrphansBrokenAlternation(t *testing.T) {
	base := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	rows := []Result{
		// A clean pair first.
		{Task: "t", Artifact: "A", Trial: 1, TS: legacyTS(base, 0), Arm: ArmWithout, Pass: true},
		{Task: "t", Artifact: "A", Trial: 1, TS: legacyTS(base, 5), Arm: ArmWith, Pass: false},
		// Then two withouts in a row (broken alternation): neither may pair.
		{Task: "t", Artifact: "A", Trial: 1, TS: legacyTS(base, 100), Arm: ArmWithout, Pass: false},
		{Task: "t", Artifact: "A", Trial: 1, TS: legacyTS(base, 110), Arm: ArmWithout, Pass: true},
		// Its eventual with-arm partner is consumed as a pair with the SECOND
		// pending without (the one immediately preceding it), per the
		// documented rule -- the first without of the broken run is an
		// orphan, not silently fused with an unrelated with two slots away.
		{Task: "t", Artifact: "A", Trial: 1, TS: legacyTS(base, 115), Arm: ArmWith, Pass: true},
	}
	out := resolveLegacyRunIDs(rows)

	// Row 0 (the clean pair) and row 1 share one run_id.
	if out[0].RunID == "" || out[0].RunID != out[1].RunID {
		t.Fatalf("clean pair not recovered: %+v / %+v", out[0], out[1])
	}
	// Row 2 (orphaned without) must carry a run_id unique to itself (never
	// shared with another row), so it cannot accidentally pair with anything.
	for i, r := range out {
		if i == 2 {
			continue
		}
		if r.RunID == out[2].RunID {
			t.Fatalf("orphaned without at row 2 collided with row %d: %+v", i, r)
		}
	}
	// Row 3 and row 4 pair with each other (the alternation resumes cleanly
	// from row 3's without).
	if out[3].RunID == "" || out[3].RunID != out[4].RunID {
		t.Fatalf("recoverable second pair not matched: %+v / %+v", out[3], out[4])
	}

	pc := PairUp(out)["A"]
	if pc.Pairs != 2 {
		t.Fatalf("pairs = %d, want 2 (the orphan must not inflate or corrupt the count)", pc.Pairs)
	}
}

// TestResolveLegacyRunIDsGroupsByFullIdentity: rows that share a task/trial
// but differ in model, battery, or artifact must never be cross-paired --
// the fallback must scope exactly like identityOfPair (minus run_id), not
// just by task/trial.
func TestResolveLegacyRunIDsGroupsByFullIdentity(t *testing.T) {
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	rows := []Result{
		{Task: "t", Artifact: "A", Model: "claude", Battery: "v1", Trial: 1, TS: legacyTS(base, 0), Arm: ArmWithout, Pass: false},
		{Task: "t", Artifact: "A", Model: "apple", Battery: "v1", Trial: 1, TS: legacyTS(base, 1), Arm: ArmWith, Pass: true},
	}
	// Each row is alone in its own (model-scoped) group -- a lone row can
	// still get tagged as an orphan (so it never silently pairs with
	// anything), but the two rows must never share that id with EACH OTHER,
	// since they belong to different models.
	out := resolveLegacyRunIDs(rows)
	if out[0].RunID != "" && out[0].RunID == out[1].RunID {
		t.Fatalf("rows for different models were paired across models: %+v", out)
	}
	if pairs := PairUp(out)["A"].Pairs; pairs != 0 {
		t.Fatalf("cross-model rows formed %d pairs, want 0", pairs)
	}
}
