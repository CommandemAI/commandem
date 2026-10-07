package wasteanalysis

import (
	"fmt"

	"github.com/CommandemAI/commandem/internal/tokens"
)

// KindLowCacheHitRate is detector #2 (Mission 673.6): a session whose prompt-
// cache hit rate (tokens.Row.CacheHitRate) falls well below what a session
// with that many turns should plausibly achieve. It reads the SAME per-session
// rows detector #1 reads (tokens.Build), so wiring it into `commandem waste`
// costs nothing new on the read side -- just another Kind in Analyze's output.
//
// MECHANISM: in a healthy multi-turn session, each turn resends the growing
// conversation prefix, and (while the cache stays warm) everything but that
// turn's new content should come back as a cache read. Modeling each turn as
// adding roughly one constant-size increment, turn t's context is ~t parts,
// of which (t-1) are cacheable (everything before this turn) and 1 is fresh.
// Summed across a T-turn session, cache-read tokens grow like T(T-1)/2 while
// fresh tokens grow like T, so the CUMULATIVE hit rate converges to
// (T-1)/(T+1): turn 1 is an unavoidable full miss, and every later turn's
// miss is one increment against a cache-read total that grows combinatorially.
// idealCacheHitRate implements that curve.
//
// HONEST LIMIT: this is a DERIVED, turn-count-only model, not a measured
// baseline. It assumes roughly steady per-turn content size and a cache that
// never gets evicted. A session that genuinely doesn't fit that shape --
// resumed after compaction (the pre-compaction prefix's cache value is gone,
// so the post-compaction turns start cold even though nothing was wasted), a
// long idle gap past the cache's ~5-minute TTL, or one that legitimately pastes
// large, disjoint content each turn -- will read as "low" against the curve
// even when nothing was actually wasted. A flagged session is therefore a
// lead, not a verdict, exactly like detector #1's.
const KindLowCacheHitRate = "low_cache_hit_rate"

// minTurnsForCacheJudgment is the ABSTAIN floor: with fewer turns than this,
// the cache has not had the chance to build up (a session's first turn is
// always a full miss -- there is nothing earlier to have cached), so a low
// rate is the expected shape, not a signal. Mirrors detector #1's
// insufficient-signal abstentions (minTaskWords, looksLikeNonTask).
const minTurnsForCacheJudgment = 4

// lowCacheHitRateFloorFraction is the fraction of the ideal curve below which
// a session is flagged at all -- a deliberately generous margin (half of
// ideal, not all of it) so the curve's own approximation error does not
// dominate the flag.
const lowCacheHitRateFloorFraction = 0.5

// lowCacheHitRateHighConfFraction is the fraction of ideal below which a
// flagged session is HIGH rather than medium confidence -- the same
// gap-graded-confidence discipline detector #1 uses (tier-gap >= 2 => high),
// ported from a discrete tier gap to a continuous hit-rate-ratio gap.
const lowCacheHitRateHighConfFraction = 0.25

// idealCacheHitRate is the derived (T-1)/(T+1) curve described above. T < 1
// has no turns to judge and returns 0 (evaluateCacheHitRate never calls it
// below minTurnsForCacheJudgment, but the function stays total).
func idealCacheHitRate(turns int) float64 {
	if turns < 1 {
		return 0
	}
	t := float64(turns)
	return (t - 1) / (t + 1)
}

// evaluateCacheHitRate is the per-session decision for detector #2, isolated
// so the accuracy corpus can drive the exact production path (mirrors
// evaluateSession). It flags a session only when its actual hit rate falls
// below lowCacheHitRateFloorFraction of its own turn-count ideal.
func evaluateCacheHitRate(row tokens.Row) (Finding, bool) {
	if row.Turns < minTurnsForCacheJudgment {
		return Finding{}, false // caching hasn't had the chance to build up: abstain
	}
	ctx := row.Usage.Input + row.Usage.CacheCreate + row.Usage.CacheRead
	if ctx == 0 {
		return Finding{}, false // no context usage recorded: nothing to judge
	}

	ideal := idealCacheHitRate(row.Turns)
	actual := row.CacheHitRate()
	floor := ideal * lowCacheHitRateFloorFraction
	if actual >= floor {
		return Finding{}, false // at or above the floor: not flagged
	}

	conf := ConfidenceMedium
	if actual < ideal*lowCacheHitRateHighConfFraction {
		conf = ConfidenceHigh
	}

	// What this session would have cost had it just cleared the floor: hold
	// total context tokens + output fixed, and move the gap between the
	// floor's cache-read share and the actual one from "fresh" to CacheRead
	// pricing. This is a repricing APPROXIMATION like detector #1's: every
	// non-cache-read token is priced here as fresh Input, even though some of
	// it may actually have been the pricier CacheCreate write, so a
	// cache-write-heavy session has its recoverable waste slightly overstated.
	targetCacheRead := int64(float64(ctx) * floor)
	if targetCacheRead < row.Usage.CacheRead {
		targetCacheRead = row.Usage.CacheRead
	}
	hypo := tokens.Usage{
		Input:     ctx - targetCacheRead,
		Output:    row.Usage.Output,
		CacheRead: targetCacheRead,
	}
	expectedCost := tokens.Cost(hypo, row.Model)
	wasted := row.CostUSD - expectedCost
	if wasted < 0 {
		wasted = 0 // the approximation above can make the repriced estimate exceed actual
	}

	return Finding{
		Kind:                 KindLowCacheHitRate,
		SessionKey:           row.Key,
		Project:              row.Project,
		Label:                row.Label,
		ActualModel:          row.Model,
		Confidence:           conf,
		Turns:                row.Turns,
		ActualCostUSD:        row.CostUSD,
		ExpectedCostUSD:      expectedCost,
		WastedUSD:            wasted,
		CacheHitRate:         actual,
		ExpectedCacheHitRate: floor,
		Explanation: fmt.Sprintf(
			"cache hit rate %.1f%% over %d turns is below the %.1f%% floor (ideal ~%.1f%% for this many turns); "+
				"repricing at the floor would cost ~$%.2f vs ~$%.2f",
			actual*100, row.Turns, floor*100, ideal*100, expectedCost, row.CostUSD),
	}, true
}
