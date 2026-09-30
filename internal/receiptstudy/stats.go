package receiptstudy

import (
	"math/rand"
	"sort"
)

// stats.go holds the stdlib-only statistical primitives the analysis uses:
// means, medians, percentiles, a cluster bootstrap that resamples PARTICIPANTS
// (not observations -- nine answers from one person are not independent), and a
// within-participant arm-label permutation test. Both resampling procedures take
// a fixed seed so intervals and p-values are reproducible from one command.

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

// median of a copy of xs (xs is not mutated).
func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	cp := append([]float64(nil), xs...)
	sort.Float64s(cp)
	return percentileSorted(cp, 0.5)
}

// percentileSorted returns the linear-interpolated q-quantile (q in [0,1]) of an
// already-sorted slice.
func percentileSorted(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	if q <= 0 {
		return sorted[0]
	}
	if q >= 1 {
		return sorted[n-1]
	}
	pos := q * float64(n-1)
	lo := int(pos)
	frac := pos - float64(lo)
	if lo+1 >= n {
		return sorted[n-1]
	}
	return sorted[lo]*(1-frac) + sorted[lo+1]*frac
}

// Interval is a bootstrap confidence interval for a point estimate.
type Interval struct {
	Point float64 `json:"point"`
	Lo    float64 `json:"lo"`
	Hi    float64 `json:"hi"`
	// ExcludesZero is a convenience: the 95% interval does not contain 0.
	ExcludesZero bool `json:"excludes_zero"`
}

// clusterBootstrap resamples participants with replacement `iterations` times,
// recomputes `stat` on each resample, and returns the observed point estimate
// with a 95% percentile interval. `byParticipant` maps a participant id to its
// observations; `stat` is computed over a resampled map.
func clusterBootstrap(participantIDs []string, byParticipant map[string][]Observation, stat func(map[string][]Observation) float64, iterations int, seed int64) Interval {
	point := stat(byParticipant)
	if iterations <= 0 || len(participantIDs) == 0 {
		return Interval{Point: point, Lo: point, Hi: point}
	}
	rng := rand.New(rand.NewSource(seed))
	samples := make([]float64, 0, iterations)
	n := len(participantIDs)
	for i := 0; i < iterations; i++ {
		resample := make(map[string][]Observation, n)
		// A resampled participant can be drawn more than once; key each draw
		// distinctly so its observations are counted with multiplicity.
		for d := 0; d < n; d++ {
			pid := participantIDs[rng.Intn(n)]
			key := pid + "#" + itoa(d)
			resample[key] = byParticipant[pid]
		}
		samples = append(samples, stat(resample))
	}
	sort.Float64s(samples)
	lo := percentileSorted(samples, 0.025)
	hi := percentileSorted(samples, 0.975)
	return Interval{Point: point, Lo: lo, Hi: hi, ExcludesZero: lo > 0 || hi < 0}
}

// permuteArmsWithinParticipant returns a copy of obs with arm labels randomly
// permuted WITHIN each participant, preserving the per-participant per-arm counts
// and the participant clustering. This is the null for the randomization check:
// arm labels carry no signal.
func permuteArmsWithinParticipant(byParticipant map[string][]Observation, rng *rand.Rand) map[string][]Observation {
	out := make(map[string][]Observation, len(byParticipant))
	// Stable participant order so the permutation stream is reproducible.
	pids := make([]string, 0, len(byParticipant))
	for pid := range byParticipant {
		pids = append(pids, pid)
	}
	sort.Strings(pids)
	for _, pid := range pids {
		obs := byParticipant[pid]
		// Random bijection of the arm set.
		perm := append([]Arm(nil), Arms...)
		rng.Shuffle(len(perm), func(i, j int) { perm[i], perm[j] = perm[j], perm[i] })
		remap := map[Arm]Arm{}
		for i, a := range Arms {
			remap[a] = perm[i]
		}
		relabeled := make([]Observation, len(obs))
		for i, o := range obs {
			o.Arm = remap[o.Arm]
			relabeled[i] = o
		}
		out[pid] = relabeled
	}
	return out
}

// permutationTest returns a two-sided p-value: the fraction of arm-label
// permutations whose |statistic| is at least the observed |statistic|.
func permutationTest(byParticipant map[string][]Observation, stat func(map[string][]Observation) float64, iterations int, seed int64) float64 {
	observed := abs(stat(byParticipant))
	if iterations <= 0 {
		return 1
	}
	rng := rand.New(rand.NewSource(seed))
	atLeast := 1 // include the observed arrangement (standard +1 correction)
	for i := 0; i < iterations; i++ {
		permuted := permuteArmsWithinParticipant(byParticipant, rng)
		if abs(stat(permuted)) >= observed {
			atLeast++
		}
	}
	return float64(atLeast) / float64(iterations+1)
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}
