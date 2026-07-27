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

import "math"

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
}

// PairUp folds raw results into per-artifact paired counts. A pair exists
// only when the same (task, trial) has an error-free result in BOTH arms;
// unpaired or errored rows are excluded (an unreachable provider is not
// evidence).
func PairUp(results []Result) map[string]PairCounts {
	type key struct {
		task  string
		trial int
	}
	type cell struct {
		with, without       bool
		withSet, withoutSet bool
	}
	byArt := map[string]map[key]*cell{}
	for _, r := range results {
		if r.Err != "" {
			continue
		}
		m := byArt[r.Artifact]
		if m == nil {
			m = map[key]*cell{}
			byArt[r.Artifact] = m
		}
		k := key{r.Task, r.Trial}
		c := m[k]
		if c == nil {
			c = &cell{}
			m[k] = c
		}
		if r.Arm == ArmWith {
			c.with, c.withSet = r.Pass, true
		} else {
			c.without, c.withoutSet = r.Pass, true
		}
	}
	out := map[string]PairCounts{}
	for art, m := range byArt {
		var pc PairCounts
		for _, c := range m {
			if !c.withSet || !c.withoutSet {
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
