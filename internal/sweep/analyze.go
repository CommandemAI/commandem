package sweep

import (
	"fmt"
	"sort"
)

// TierSpec is one model tier under test: a name and its per-1M-token cost
// (the routing cost signal; apple/local are 0).
type TierSpec struct {
	Name string
	Cost float64
}

// Trial is one (task, tier) attempt outcome. Multiple trials per pair estimate
// pass@1 instead of a single noisy draw.
type Trial struct {
	Task string
	Tier string
	Pass bool
}

// TierStat is a tier's aggregate over the task set.
type TierStat struct {
	Name     string  `json:"name"`
	Cost     float64 `json:"cost_per_mtok"`
	PassRate float64 `json:"pass_rate"` // fraction of tasks this tier PASSES (majority over trials)
}

// Report is the headroom analysis -- the pre-registered go/no-go for Exp B.
type Report struct {
	NumTasks int        `json:"num_tasks"`
	Tiers    []TierStat `json:"tiers"`

	// BestSingle is the tier you'd default to WITHOUT routing (highest pass
	// rate, cheapest on a tie) -- the baseline routing must beat.
	BestSingle         string  `json:"best_single"`
	BestSinglePassRate float64 `json:"best_single_pass_rate"`

	// Oracle routing: per task, the cheapest tier that passes.
	OracleSolveRate float64 `json:"oracle_solve_rate"` // fraction of tasks SOME tier passes
	AvgOracleCost   float64 `json:"avg_oracle_cost"`   // mean per-task cost under oracle routing
	AvgBestCost     float64 `json:"avg_best_cost"`     // mean per-task cost of always-BestSingle

	// The two headroom signals the kill criterion reads.
	CostSavingVsBest float64 `json:"cost_saving_vs_best"` // 1 - oracle/best cost
	BorderlineBand   float64 `json:"borderline_band"`     // fraction of tasks where tiers DISAGREE

	Kill       bool   `json:"kill"`
	KillReason string `json:"kill_reason"`
}

// thresholds (docs/routing-pilot-sweep.md, pre-registered).
const (
	minCostSaving     = 0.20 // < 20% saving at equal quality => no headroom
	minBorderlineBand = 0.15 // < 15% of tasks disagree => routing rarely matters
)

// Analyze folds trials into the headroom report. `tiers` gives the cost of each
// tier and is the tie-break order for "cheapest"; a tier with no trials is
// dropped. Pure -- unit-pinned in analyze_test.go.
func Analyze(trials []Trial, tiers []TierSpec) Report {
	// passes[task][tier] = did this tier pass this task (majority over trials).
	pass := map[string]map[string]int{}
	total := map[string]map[string]int{}
	taskSet := map[string]bool{}
	for _, tr := range trials {
		taskSet[tr.Task] = true
		if pass[tr.Task] == nil {
			pass[tr.Task] = map[string]int{}
			total[tr.Task] = map[string]int{}
		}
		total[tr.Task][tr.Tier]++
		if tr.Pass {
			pass[tr.Task][tr.Tier]++
		}
	}
	tasks := keysSorted(taskSet)

	// Keep only tiers that actually ran, in ascending cost.
	ran := map[string]bool{}
	for _, tr := range trials {
		ran[tr.Tier] = true
	}
	var order []TierSpec
	for _, t := range tiers {
		if ran[t.Name] {
			order = append(order, t)
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].Cost < order[j].Cost })

	passes := func(task, tier string) bool {
		n := total[task][tier]
		return n > 0 && float64(pass[task][tier])/float64(n) >= 0.5
	}

	// Per-tier pass rate over tasks.
	var tierStats []TierStat
	for _, t := range order {
		hits := 0
		for _, task := range tasks {
			if passes(task, t.Name) {
				hits++
			}
		}
		rate := 0.0
		if len(tasks) > 0 {
			rate = float64(hits) / float64(len(tasks))
		}
		tierStats = append(tierStats, TierStat{Name: t.Name, Cost: t.Cost, PassRate: rate})
	}

	// BestSingle: highest pass rate, cheapest on a tie.
	best := TierStat{}
	for _, ts := range tierStats {
		if ts.PassRate > best.PassRate ||
			(ts.PassRate == best.PassRate && best.Name != "" && ts.Cost < best.Cost) ||
			best.Name == "" {
			best = ts
		}
	}

	// Oracle: per task, cheapest tier that passes; if none, fall back to
	// BestSingle (you'd still spend your best model attempting it).
	var oracleCostSum, bestCostSum float64
	solved, borderline := 0, 0
	for _, task := range tasks {
		nPass := 0
		for _, t := range order {
			if passes(task, t.Name) {
				nPass++
			}
		}
		if nPass > 0 && nPass < len(order) {
			borderline++
		}
		bestCostSum += best.Cost
		if nPass == 0 {
			oracleCostSum += best.Cost // unsolved: pay for the best-model attempt
			continue
		}
		solved++
		for _, t := range order { // order is ascending cost
			if passes(task, t.Name) {
				oracleCostSum += t.Cost
				break
			}
		}
	}

	n := float64(len(tasks))
	rep := Report{
		NumTasks:           len(tasks),
		Tiers:              tierStats,
		BestSingle:         best.Name,
		BestSinglePassRate: best.PassRate,
	}
	if n > 0 {
		rep.OracleSolveRate = float64(solved) / n
		rep.AvgOracleCost = oracleCostSum / n
		rep.AvgBestCost = bestCostSum / n
		rep.BorderlineBand = float64(borderline) / n
	}
	if rep.AvgBestCost > 0 {
		rep.CostSavingVsBest = 1 - rep.AvgOracleCost/rep.AvgBestCost
	}

	// Pre-registered kill criterion.
	switch {
	case rep.CostSavingVsBest < minCostSaving && rep.BorderlineBand < minBorderlineBand:
		rep.Kill = true
		rep.KillReason = fmt.Sprintf(
			"no headroom: oracle saves %.0f%% (<%.0f%%) AND only %.0f%% of tasks are borderline (<%.0f%%)",
			rep.CostSavingVsBest*100, minCostSaving*100, rep.BorderlineBand*100, minBorderlineBand*100)
	case rep.CostSavingVsBest < minCostSaving:
		rep.Kill = true
		rep.KillReason = fmt.Sprintf("oracle saves only %.0f%% of cost (<%.0f%%): static routing barely beats always-best",
			rep.CostSavingVsBest*100, minCostSaving*100)
	case rep.BorderlineBand < minBorderlineBand:
		rep.Kill = true
		rep.KillReason = fmt.Sprintf("only %.0f%% of tasks are borderline (<%.0f%%): tiers agree too often for routing to matter",
			rep.BorderlineBand*100, minBorderlineBand*100)
	default:
		rep.KillReason = fmt.Sprintf("headroom EXISTS: oracle saves %.0f%% cost, %.0f%% of tasks borderline",
			rep.CostSavingVsBest*100, rep.BorderlineBand*100)
	}
	return rep
}

func keysSorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
