package sweep

import "sort"

// buildPasses returns passes(task,tier) = did that tier pass the task (majority
// of its trials). Shared by Analyze and EvalPolicy so they can't drift.
func buildPasses(trials []Trial) func(task, tier string) bool {
	pass := map[string]map[string]int{}
	total := map[string]map[string]int{}
	for _, tr := range trials {
		if pass[tr.Task] == nil {
			pass[tr.Task] = map[string]int{}
			total[tr.Task] = map[string]int{}
		}
		total[tr.Task][tr.Tier]++
		if tr.Pass {
			pass[tr.Task][tr.Tier]++
		}
	}
	return func(task, tier string) bool {
		n := total[task][tier]
		return n > 0 && float64(pass[task][tier])/float64(n) >= 0.5
	}
}

// tiersByCost returns the tiers that actually ran, ascending by cost.
func tiersByCost(trials []Trial, tiers []TierSpec) []TierSpec {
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
	return order
}

// PolicyResult is one routing policy's outcome over the task set: how often the
// tier it CHOSE actually passes, and the mean per-task cost of those choices.
type PolicyResult struct {
	Name     string  `json:"name"`
	PassRate float64 `json:"pass_rate"`
	AvgCost  float64 `json:"avg_cost"`
}

// EvalPolicy runs a routing policy: for each task, choose(taskID) names a tier;
// the outcome is whether that tier passes (from the matrix) at its cost. This
// is how the deterministic complexity-router and the naive baselines are scored
// against the oracle -- Exp B's core comparison.
func EvalPolicy(name string, trials []Trial, tasks []string, tiers []TierSpec, choose func(taskID string) string) PolicyResult {
	passes := buildPasses(trials)
	cost := map[string]float64{}
	for _, t := range tiers {
		cost[t.Name] = t.Cost
	}
	var passSum, costSum float64
	for _, task := range tasks {
		tier := choose(task)
		costSum += cost[tier]
		if passes(task, tier) {
			passSum++
		}
	}
	n := float64(len(tasks))
	r := PolicyResult{Name: name}
	if n > 0 {
		r.PassRate = passSum / n
		r.AvgCost = costSum / n
	}
	return r
}

// OracleChoose is the (unrealizable) upper bound: per task, the cheapest tier
// that passes; if none passes, the strongest tier (highest pass rate) as the
// best-effort attempt. A policy is graded by how close it gets to this.
func OracleChoose(trials []Trial, tiers []TierSpec) func(taskID string) string {
	passes := buildPasses(trials)
	order := tiersByCost(trials, tiers)
	// strongest = highest pass-rate tier (fallback for unsolved tasks).
	strongest := ""
	bestRate := -1.0
	// per-tier pass rate needs the task set; compute lazily below via closure.
	taskSet := map[string]bool{}
	for _, tr := range trials {
		taskSet[tr.Task] = true
	}
	tasks := keysSorted(taskSet)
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
		if rate > bestRate {
			bestRate = rate
			strongest = t.Name
		}
	}
	return func(task string) string {
		for _, t := range order { // ascending cost
			if passes(task, t.Name) {
				return t.Name
			}
		}
		return strongest
	}
}

// AlwaysChoose is the naive baseline that sends every task to one tier.
func AlwaysChoose(tier string) func(taskID string) string {
	return func(string) string { return tier }
}

// BandChoose maps a complexity BAND (0=cheapest .. n-1=strongest tier index)
// to a tier, from a per-task band function. The deterministic complexity
// router is built on this: it never calls a model, so it is a zero-cost router.
func BandChoose(trials []Trial, tiers []TierSpec, band func(taskID string) int) func(taskID string) string {
	order := tiersByCost(trials, tiers)
	return func(task string) string {
		if len(order) == 0 {
			return ""
		}
		b := band(task)
		if b < 0 {
			b = 0
		}
		if b >= len(order) {
			b = len(order) - 1
		}
		return order[b].Name
	}
}
