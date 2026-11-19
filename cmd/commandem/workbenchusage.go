package main

// Fleet-wide idle-workbench USAGE: the health signal that makes workbench
// accumulation visible before it becomes 453 GB and an 18s cold `status`
// again. Two consumers:
//
//   - `commandem doctor` always recomputes it (one bounded stat/du pass
//     across every registered project, same budget `workbench prune` uses)
//     and writes the result to a small cache file.
//   - `commandem status` only ever READS that cache -- never recomputes --
//     so the banner costs status nothing; it simply doesn't show until a
//     doctor run (by hand, or its own launchd/cron if installed) has
//     populated the cache at least once, and goes stale again after
//     workbenchUsageCacheMaxAge until the next doctor run refreshes it.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// workbenchIdleMinAge mirrors `workbench prune`'s own default --older-than,
// so doctor's count/size matches what a bare `workbench prune` would report.
const workbenchIdleMinAge = 48 * time.Hour

// workbenchUsageCacheMaxAge is how long `commandem status` trusts a cached
// measurement before it stops showing the banner rather than recomputing
// (recomputing inline is exactly the "added cost to every status call" this
// cache exists to avoid).
const workbenchUsageCacheMaxAge = 2 * time.Hour

// workbenchIdleBannerThresholdGB is the bar before `status` surfaces the
// banner at all -- an informational nudge, not an alarm, so it waits until
// idle workbenches are actually worth clearing.
const workbenchIdleBannerThresholdGB = 50.0

type workbenchUsageSummary struct {
	ComputedAt time.Time `json:"computed_at"`
	Checked    int       `json:"checked"`
	IdleCount  int       `json:"idle_count"`
	IdleBytes  int64     `json:"idle_bytes"`
}

func workbenchUsageCachePath() string { return support.Path("workbench_usage_cache.json") }

// computeFleetWorkbenchUsage scans EVERY registered project's workbenches
// (pruneBases("") -- the same "no pattern = every project" resolution
// `workbench prune` uses) and sums how many are prune-ELIGIBLE and how many
// bytes they occupy, bounded by sizeScanBudget the same way prune's own size
// pass is. Read-only: it never removes anything, it only measures.
func computeFleetWorkbenchUsage() (workbenchUsageSummary, error) {
	bases, code := pruneBases("")
	if bases == nil {
		if code == 0 {
			return workbenchUsageSummary{ComputedAt: time.Now()}, nil
		}
		return workbenchUsageSummary{}, fmt.Errorf("could not load the registry (exit %d)", code)
	}

	cwds := workbench.RunningCwds(context.Background())
	now := time.Now()

	var all []workbench.PruneCandidate
	for _, b := range bases {
		if !hasGitRepo(b.WorkingDir) {
			continue
		}
		cands, err := workbench.Candidates(b.Name, b.WorkingDir, cwds, workbenchIdleMinAge, now)
		if err != nil {
			continue // best-effort fleet scan; one broken repo must not blank the rest
		}
		all = append(all, cands...)
	}

	sizeCtx, cancel := context.WithTimeout(context.Background(), sizeScanBudget)
	defer cancel()
	summary := workbenchUsageSummary{ComputedAt: now, Checked: len(all)}
	for _, c := range all {
		if !c.Eligible {
			continue
		}
		summary.IdleCount++
		if sizeCtx.Err() != nil {
			continue // budget spent; undercounts bytes rather than stalling
		}
		if kb, ok := workbench.DirSizeKB(sizeCtx, c.Dir); ok {
			summary.IdleBytes += kb * 1024
		}
	}
	return summary, nil
}

// writeWorkbenchUsageCache persists summary for `status` to read later.
// Best-effort: a write failure (e.g. a read-only support dir) is non-fatal
// to the caller (doctor), since the cache is purely a derived convenience.
func writeWorkbenchUsageCache(summary workbenchUsageSummary) error {
	data, err := json.Marshal(summary)
	if err != nil {
		return err
	}
	return store.WriteAtomic(workbenchUsageCachePath(), data, 0o644)
}

// readWorkbenchUsageCache returns the cached summary if present and no
// older than workbenchUsageCacheMaxAge. ok=false covers "never computed",
// "stale", and "corrupt" alike -- status treats all three identically: no
// banner, and it never recomputes to find out which one it was.
func readWorkbenchUsageCache() (workbenchUsageSummary, bool) {
	data, err := os.ReadFile(workbenchUsageCachePath())
	if err != nil {
		return workbenchUsageSummary{}, false
	}
	var s workbenchUsageSummary
	if err := json.Unmarshal(data, &s); err != nil {
		return workbenchUsageSummary{}, false
	}
	if time.Since(s.ComputedAt) > workbenchUsageCacheMaxAge {
		return workbenchUsageSummary{}, false
	}
	return s, true
}

// workbenchIdleBannerLine is the pure decision behind the one-line
// `commandem status` banner: empty below the GB threshold, so a comfortable
// fleet costs nothing visible (the same philosophy as pressureBanner).
func workbenchIdleBannerLine(s workbenchUsageSummary) string {
	gb := float64(s.IdleBytes) / (1024 * 1024 * 1024)
	if s.IdleCount == 0 || gb < workbenchIdleBannerThresholdGB {
		return ""
	}
	return fmt.Sprintf("%d idle agent workbench(es) using %s -- `commandem workbench prune` to review.",
		s.IdleCount, humanBytes(s.IdleBytes))
}
