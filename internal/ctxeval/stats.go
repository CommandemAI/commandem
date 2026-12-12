package ctxeval

// Paired statistics for the with/without A/B -- the publication-grade layer.
//
// Design: each (task, trial) yields a PAIRED binary outcome (the same task,
// same trial index, run once with the artifact and once without), so the
// correct significance test is McNemar's on the DISCORDANT pairs -- the
// cases where exactly one arm passed. We use the EXACT (binomial) form, not
// the chi-square approximation: n here is small by design (a battery of
// micro-tasks x a handful of trials), which is precisely where the
// approximation is invalid. Two-sided p = P(X <= min(b,c) or X >= max(b,c))
// for X ~ Binomial(b+c, 1/2).
//
// Per-arm uncertainty is reported as a Wilson score interval (not the
// normal/Wald interval, which degenerates at the 0%/100% rates these
// batteries actually produce).
//
// Verdicts become claims only with evidence: HELPS/HURTS require p <= alpha;
// otherwise a nonzero delta stays INERT (not distinguishable from noise),
// and too few discordant-capable pairs is UNDERPOWERED -- an honest "run
// more trials", never a quiet INERT.

import (
	"fmt"
	"math"
	"sort"
)

// Alpha is the significance level verdicts use. A constant, not a knob:
// changing it per-run would invite p-hacking the showcase table.
const Alpha = 0.05

// MinPairs is the paired-sample floor below which a verdict is UNDERPOWERED.
// With fewer than 6 pairs, even a perfect sweep (b=6, c=0) is the smallest
// n where exact McNemar can reach p < 0.05 (2 * 0.5^6 = 0.031).
const MinPairs = 6

// PairCounts are the McNemar cell counts for one artifact.
type PairCounts struct {
	Pairs       int `json:"pairs"`        // complete (task, trial) pairs
	Both        int `json:"both"`         // both arms passed
	WithOnly    int `json:"with_only"`    // b: passed only WITH the artifact
	WithoutOnly int `json:"without_only"` // c: passed only WITHOUT
	Neither     int `json:"neither"`
	Ambiguous   int `json:"ambiguous,omitempty"`
}

type pairKey struct {
	task, runID, model, battery, definition, artifact string
	trial                                             int
}

func identityOfPair(r Result) pairKey {
	return pairKey{task: r.Task, trial: r.Trial, runID: r.RunID, model: r.Model,
		battery: r.Battery, definition: r.DefinitionDigest, artifact: r.Artifact}
}

// legacyGroupKey is identityOfPair's key with runID dropped -- the one field
// a row logged before run_id existed (every `measure --execute` before
// 2026-10-03, commit 0027f9029) cannot carry.
type legacyGroupKey struct {
	task, model, battery, definition, artifact string
	trial                                      int
}

func legacyGroupOf(r Result) legacyGroupKey {
	return legacyGroupKey{task: r.Task, model: r.Model, battery: r.Battery,
		definition: r.DefinitionDigest, artifact: r.Artifact, trial: r.Trial}
}

// resolveLegacyRunIDs recovers pairing provenance for rows logged before
// run_id existed, so accumulated pre-2026-10-03 history is not silently
// collapsed to NO-DATA by the ambiguous-identity guard (identityOfPair keys
// on run_id, and every legacy row shares the same empty one).
//
// The recovery is possible because Run (ctxeval.go RunWithOptions) executes
// one invocation SERIALLY: for a given task/trial it queries the without arm,
// then the with arm, back to back, before moving on. So within one real
// invocation the without and with rows are temporally ADJACENT; a second
// invocation of the same task/trial (minutes, hours, or days later -- this is
// a foreground CLI command, never self-concurrent) starts a fresh
// without/with pair after. Grouping legacy rows by the same identity fields
// identityOfPair uses minus run_id, sorting each group by ts, and reading off
// without,with,without,with,... in that order recovers exactly the pairing
// run_id would have recorded -- using only fields already on Result (ts,
// task, model, battery, artifact, trial, arm), inventing no outcome data.
//
// This is a documented EMPIRICAL claim, not an assumption taken on faith: of
// the 974 real rows on file when this was written, 934 carry no run_id, and
// every one of the resulting 309 legacy groups alternates without/with
// perfectly when sorted by ts -- zero anomalies (see
// the measurement note (internal)'s "Recovering pre-run_id history" section for the
// audit). The function still
// defends against the case that audit did not have to exercise:
//
//   - A tie: two rows in the same group sharing an identical ts cannot be
//     ordered at all (this is exactly degenerate test fixtures and any future
//     clock-resolution collision), so the WHOLE group is left untouched --
//     its rows keep run_id "" and fall through to the existing exact
//     same-identity ambiguity guard, same as today.
//   - A break in the alternation (two withouts, or two withs, adjacent in
//     time with no partner between them) means the serial-invocation
//     assumption does not hold for that occurrence. Each such row gets its
//     own unique synthetic id rather than being guessed into a pair, so it
//     is excluded exactly like any other incomplete observation -- never
//     silently paired with an unrelated occurrence.
//
// Rows that already carry a run_id are returned unchanged; only rows with
// RunID == "" are touched, and only their RunID field changes (never Pass,
// Arm, TS, or any other field).
func resolveLegacyRunIDs(results []Result) []Result {
	type idxTS struct {
		idx int
		r   Result
	}
	groups := map[legacyGroupKey][]idxTS{}
	var order []legacyGroupKey
	for i, r := range results {
		if r.RunID != "" {
			continue
		}
		if r.Arm != ArmWith && r.Arm != ArmWithout {
			continue
		}
		k := legacyGroupOf(r)
		if _, seen := groups[k]; !seen {
			order = append(order, k)
		}
		groups[k] = append(groups[k], idxTS{idx: i, r: r})
	}

	out := append([]Result(nil), results...)
	pairSeq := 0
	for _, k := range order {
		rows := groups[k]
		sort.SliceStable(rows, func(a, b int) bool { return rows[a].r.TS.Before(rows[b].r.TS) })

		// A tie anywhere makes ordering this group untrustworthy -- leave
		// every row in it as RunID "" (today's exact-identity behavior).
		tied := false
		for i := 1; i < len(rows); i++ {
			if rows[i].r.TS.Equal(rows[i-1].r.TS) {
				tied = true
				break
			}
		}
		if tied {
			continue
		}

		var pendingWithout *idxTS
		orphan := func(ir idxTS, reason string) {
			out[ir.idx].RunID = fmt.Sprintf("legacy-orphan-%d-%s", ir.idx, reason)
		}
		for i := range rows {
			cur := rows[i]
			switch cur.r.Arm {
			case ArmWithout:
				if pendingWithout != nil {
					orphan(*pendingWithout, "unmatched-without")
				}
				c := cur
				pendingWithout = &c
			case ArmWith:
				if pendingWithout == nil {
					orphan(cur, "unmatched-with")
					continue
				}
				pairSeq++
				runID := fmt.Sprintf("legacy-%s-%d", pendingWithout.r.TS.UTC().Format("20060102T150405.000000000"), pairSeq)
				out[pendingWithout.idx].RunID = runID
				out[cur.idx].RunID = runID
				pendingWithout = nil
			}
		}
		if pendingWithout != nil {
			orphan(*pendingWithout, "trailing-without")
		}
	}
	return out
}

// Duplicate arms make the entire pair's provenance ambiguous, not just its
// significance test. Exclude their counterparts from calibration rates too.
func ambiguousPairs(results []Result) map[pairKey]bool {
	type armKey struct {
		pair pairKey
		arm  string
	}
	seen := make(map[armKey]bool)
	ambiguous := make(map[pairKey]bool)
	for _, r := range results {
		if r.Arm != ArmWith && r.Arm != ArmWithout {
			continue
		}
		id := identityOfPair(r)
		arm := armKey{pair: id, arm: r.Arm}
		if seen[arm] {
			ambiguous[id] = true
		}
		seen[arm] = true
	}
	return ambiguous
}

// PairUp folds raw results into per-artifact paired counts. A pair exists
// only when the same (task, trial) has an error-free result in BOTH arms;
// unpaired or errored rows are excluded (an unreachable provider is not
// evidence).
func PairUp(results []Result) map[string]PairCounts {
	type cell struct {
		with, without       bool
		withSet, withoutSet bool
		ambiguous, errored  bool
	}
	byArt := map[string]map[pairKey]*cell{}
	for _, r := range results {
		if r.Arm != ArmWith && r.Arm != ArmWithout {
			continue
		}
		m := byArt[r.Artifact]
		if m == nil {
			m = map[pairKey]*cell{}
			byArt[r.Artifact] = m
		}
		k := identityOfPair(r)
		c := m[k]
		if c == nil {
			c = &cell{}
			m[k] = c
		}
		if r.Arm == ArmWith {
			if c.withSet {
				c.ambiguous = true
			}
			c.with, c.withSet = r.Pass, true
		} else {
			if c.withoutSet {
				c.ambiguous = true
			}
			c.without, c.withoutSet = r.Pass, true
		}
		if r.Err != "" {
			c.errored = true
		}
	}
	out := map[string]PairCounts{}
	for art, m := range byArt {
		var pc PairCounts
		for _, c := range m {
			if c.ambiguous {
				pc.Ambiguous++
				continue
			}
			if c.errored || !c.withSet || !c.withoutSet {
				continue
			}
			pc.Pairs++
			switch {
			case c.with && c.without:
				pc.Both++
			case c.with:
				pc.WithOnly++
			case c.without:
				pc.WithoutOnly++
			default:
				pc.Neither++
			}
		}
		out[art] = pc
	}
	return out
}

// McNemarExact returns the two-sided exact p-value for discordant counts
// b (with-only) and c (without-only): the binomial sign test on b+c flips
// with p=1/2. b+c == 0 (no discordant pairs at all) returns 1 -- the arms
// never disagreed, so there is no evidence of a difference.
func McNemarExact(b, c int) float64 {
	n := b + c
	if n == 0 {
		return 1
	}
	k := b
	if c < b {
		k = c
	}
	// Two-sided: double the smaller tail, capped at 1.
	var tail float64
	for i := 0; i <= k; i++ {
		tail += binomPMF(n, i)
	}
	p := 2 * tail
	// b == c means the observation IS the median: p is exactly 1 (the
	// doubled tail overcounts the center term).
	if b == c {
		return 1
	}
	if p > 1 {
		p = 1
	}
	return p
}

// binomPMF is C(n,k) * 0.5^n computed in log space so n up to a few
// thousand cannot overflow.
func binomPMF(n, k int) float64 {
	lg := lgammaf(n+1) - lgammaf(k+1) - lgammaf(n-k+1) + float64(n)*math.Log(0.5)
	return math.Exp(lg)
}

func lgammaf(x int) float64 {
	v, _ := math.Lgamma(float64(x))
	return v
}

// Wilson returns the 95% Wilson score interval for pass/n. Chosen over the
// Wald interval because batteries routinely produce 0/6 and 6/6 rates,
// where Wald collapses to a zero-width lie.
func Wilson(pass, n int) (lo, hi float64) {
	if n == 0 {
		return 0, 1
	}
	const z = 1.959963984540054
	p := float64(pass) / float64(n)
	nf := float64(n)
	denom := 1 + z*z/nf
	center := p + z*z/(2*nf)
	half := z * math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf))
	lo = (center - half) / denom
	hi = (center + half) / denom
	if lo < 0 {
		lo = 0
	}
	if hi > 1 {
		hi = 1
	}
	return lo, hi
}

// minCalibrationN is the smallest WITHOUT-arm sample size a rung needs before
// Calibrate will call it informative OR uninformative. Below this, a single
// trial (n=1) makes every rate exactly 0 or 1, which would print as "every
// rung floors/ceilings" -- a claim n=1 cannot support. Below the floor the
// rung is reported as neither, with the n that was actually seen.
const minCalibrationN = 5

// CalibratedRung is one ladder family's informative-rung finding for a model
// (benchmark-v2 stage 1, item 2: "record which rung was informative"). The
// informative rung is the one whose WITHOUT-arm baseline pass rate sits
// nearest 50%, which is where the paired McNemar test has the most
// discordant pairs available to find. A family that floors or ceilings at
// every rung on this model reports Informative=false rather than silently
// picking the least-bad rung as if it discriminated. BaselineN below
// minCalibrationN reports InsufficientN=true instead of a verdict either way.
type CalibratedRung struct {
	Family        string  `json:"family"`
	Model         string  `json:"model"`
	Rung          int     `json:"rung"`
	RungName      string  `json:"rung_name"`
	Artifact      string  `json:"artifact"`
	BaselineRate  float64 `json:"baseline_rate"`  // WITHOUT-arm pass rate, 0..1
	BaselineN     int     `json:"baseline_n"`     // WITHOUT-arm trial count backing BaselineRate
	Informative   bool    `json:"informative"`    // false when every rung in the family floors/ceilings, or n is insufficient
	InsufficientN bool    `json:"insufficient_n"` // true when BaselineN < minCalibrationN: no verdict is claimable yet
}

// Calibrate groups summaries by ladder Family and, for each, reports the rung
// whose baseline pass rate is nearest 50% -- the per-model calibration record
// stage 1 requires. Summaries with Family == "" (not part of a ladder) or
// WithoutN == 0 (no data yet) are skipped. Order follows first appearance in
// summaries, so it is stable given a stable Battery() order.
func Calibrate(summaries []ArtifactSummary, model string) []CalibratedRung {
	byFamily := map[string][]ArtifactSummary{}
	var order []string
	for _, s := range summaries {
		if s.Family == "" || s.WithoutN == 0 {
			continue
		}
		if _, seen := byFamily[s.Family]; !seen {
			order = append(order, s.Family)
		}
		byFamily[s.Family] = append(byFamily[s.Family], s)
	}
	var out []CalibratedRung
	for _, fam := range order {
		rungs := byFamily[fam]
		best := rungs[0]
		bestDist := math.Abs(float64(best.WithoutPass)/float64(best.WithoutN) - 0.5)
		for _, s := range rungs[1:] {
			rate := float64(s.WithoutPass) / float64(s.WithoutN)
			if d := math.Abs(rate - 0.5); d < bestDist {
				best, bestDist = s, d
			}
		}
		rate := float64(best.WithoutPass) / float64(best.WithoutN)
		insufficientN := best.WithoutN < minCalibrationN
		out = append(out, CalibratedRung{
			Family: fam, Model: model, Rung: best.Rung, RungName: best.RungName,
			Artifact: best.Artifact, BaselineRate: rate, BaselineN: best.WithoutN,
			Informative:   !insufficientN && rate > 0 && rate < 1,
			InsufficientN: insufficientN,
		})
	}
	return out
}

// StatVerdict turns paired counts into the claim the table prints.
// Precedence: no pairs -> NO-DATA; too few -> UNDERPOWERED; significant
// positive/negative -> HELPS/HURTS; else INERT.
func StatVerdict(pc PairCounts) string {
	if pc.Pairs == 0 {
		return "NO-DATA"
	}
	if pc.Pairs < MinPairs {
		return "UNDERPOWERED"
	}
	p := McNemarExact(pc.WithOnly, pc.WithoutOnly)
	if p <= Alpha {
		if pc.WithOnly > pc.WithoutOnly {
			return "HELPS"
		}
		return "HURTS"
	}
	return "INERT"
}
