package agents

// Phase 3: an EMPIRICAL headroom estimate, learned from observed
// history — never presented as ground truth.
//
// The one honest anchor we have is claude's own `isUsingOverage`: it
// flips true when the window's INCLUDED allowance is spent. At that
// instant, commandem-observed consumption in that window is a *lower
// bound* on the real ceiling (commandem is blind to claude.ai / other
// CLI use, which draws the same quota). So a "% used" computed
// against samples of that bound is an UPPER bound on true usage —
// deliberately conservative (it errs toward "you may be closer to the
// limit than this shows"). With zero observed flips there is no
// estimate; we only ever show the phase-1/2 hard facts.

import (
	"encoding/json"
	"os"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// QuotaWindow is a past rolling window in which commandem observed the
// included allowance get exhausted (isUsingOverage flipped true).
type QuotaWindow struct {
	ResetsAt time.Time
	Start    time.Time
	FlipTS   time.Time // first observation with overage==true in window
}

// RateLimitFlips returns, newest-first, the windows where an overage
// flip was observed in ratelimit.jsonl (dedup'd by resets_at; only
// known window types). Path-injectable.
func RateLimitFlips() []QuotaWindow {
	return rateLimitFlipsFrom(rateLimitLogPath())
}

func rateLimitFlipsFrom(path string) []QuotaWindow {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return flipsFromBytes(data)
}

// flipsFromBytes is the pure core of rateLimitFlipsFrom: it folds the
// ratelimit.jsonl records into one QuotaWindow per reset window (earliest
// overage timestamp), sorted newest-first. Total -- malformed lines, bad
// timestamps, and unknown rate types are skipped, never fatal -- so a corrupt
// telemetry file degrades to fewer windows rather than a panic. Split out so it
// is fuzzable without a temp file.
func flipsFromBytes(data []byte) []QuotaWindow {
	// Per window (keyed by resets_at): earliest overage==true ts.
	type agg struct {
		resets, flip time.Time
		rateType     string
	}
	byWindow := map[string]*agg{}
	for _, line := range store.SplitLines(data) {
		var r rateLimitRecord
		if json.Unmarshal(line, &r) != nil || r.ResetsAt == "" || !r.Overage {
			continue
		}
		ts, err := time.Parse(time.RFC3339, r.TS)
		if err != nil {
			continue
		}
		reset, err := time.Parse(time.RFC3339, r.ResetsAt)
		if err != nil {
			continue
		}
		a := byWindow[r.ResetsAt]
		if a == nil {
			byWindow[r.ResetsAt] = &agg{resets: reset, flip: ts, rateType: r.RateType}
			continue
		}
		if ts.Before(a.flip) {
			a.flip = ts
		}
	}
	var out []QuotaWindow
	for _, a := range byWindow {
		dur, known := windowDurations[a.rateType]
		if !known {
			continue
		}
		out = append(out, QuotaWindow{
			ResetsAt: a.resets, Start: a.resets.Add(-dur), FlipTS: a.flip,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ResetsAt.After(out[j].ResetsAt)
	})
	return out
}

// QuotaEstimate summarizes ceiling samples — commandem-observed output
// tokens at the moment the included allowance was hit, one per
// window. Output tokens are the proxy (least cache-inflated; the work
// produced). Min/Median/Max are reported raw so the UI can show the
// spread rather than a false-precision single number.
type QuotaEstimate struct {
	Samples   int   `json:"samples"`
	MinOut    int64 `json:"min_out"`
	MedianOut int64 `json:"median_out"`
	MaxOut    int64 `json:"max_out"`
}

// EstimateFromSamples is pure: order-independent, returns zero value
// for no samples (caller must treat Samples==0 as "no estimate").
func EstimateFromSamples(outTokens []int64) QuotaEstimate {
	if len(outTokens) == 0 {
		return QuotaEstimate{}
	}
	s := append([]int64(nil), outTokens...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	n := len(s)
	var median int64
	if n%2 == 1 {
		median = s[n/2]
	} else {
		median = (s[n/2-1] + s[n/2]) / 2
	}
	return QuotaEstimate{Samples: n, MinOut: s[0], MedianOut: median, MaxOut: s[n-1]}
}
