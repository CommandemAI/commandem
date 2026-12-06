package main

// `commandem workbench prune` removes DURABLE agent workbenches once their
// work is safely on trunk and nobody is using them. `workbench land`
// deliberately keeps the worktree around (it is the per-agent DURABLE
// surface), and that was right for a long-lived per-agent lane -- but once
// every lane started cutting one workbench PER TASK instead, nothing ever
// removed a finished one. 203 registered Commandem workbenches / 453 GB
// accumulated this way, with the cost compounding in three places at once:
// Spotlight/storage-scanner load, `commandem status`'s snapshot merge
// walking every registered workbench, and plain disk.
//
// Dry-run is the default (the project's audit-shaped-verb convention): a
// workbench is only ever REMOVED with --apply, and --apply runs through the
// exact same safety path `workbench rm` uses (never --force) -- see
// removeWorkbenchState. Eligibility itself is workbench.DecidePrune: clean,
// fully landed, not the cwd of a running process, and idle at least
// --older-than (default 48h).

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// sizeScanBudget bounds the TOTAL wall time `workbench prune` spends sizing
// eligible workbenches with `du` -- a single huge `.build` directory (a
// Swift build cache regularly holds hundreds of thousands of small object
// files) must not stall the whole command. Candidates past the budget are
// reported with an unknown size rather than blocking.
const sizeScanBudget = 10 * time.Second

type prunedItem struct {
	Project    string  `json:"project"`
	Base       string  `json:"base"`
	Agent      string  `json:"agent"`
	Branch     string  `json:"branch"`
	Dir        string  `json:"dir"`
	Eligible   bool    `json:"eligible"`
	Reason     string  `json:"reason,omitempty"`
	IdleDays   float64 `json:"idle_days"`
	Bytes      int64   `json:"bytes,omitempty"`
	SizeKnown  bool    `json:"size_known"`
	Removed    bool    `json:"removed,omitempty"`
	RemoveErr  string  `json:"remove_error,omitempty"`
	KeepWork   bool    `json:"keep_work,omitempty"`
	KeptBranch string  `json:"kept_branch,omitempty"`
	KeptHead   string  `json:"kept_head,omitempty"`
}

func workbenchPrune(pattern, olderThanStr string, apply, keepWork, jsonOut bool) int {
	minIdle, err := time.ParseDuration(olderThanStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --older-than %q: %v\n", olderThanStr, err)
		return 2
	}

	bases, code := pruneBases(pattern)
	if bases == nil {
		return code
	}

	cwds, inventoryErr := workbench.RunningCwdsChecked(context.Background())
	if inventoryErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: process inventory unavailable; automatic removal refused: %v\n", inventoryErr)
	}
	now := time.Now()
	leases := workbenchLeaseViews(now)

	var all []workbench.PruneCandidate
	baseByName := map[string]*registry.ProjectConfig{}
	for i := range bases {
		b := bases[i]
		baseByName[b.Name] = &bases[i]
		if !hasGitRepo(b.WorkingDir) {
			continue
		}
		cands, err := workbench.CleanupCandidates(b.Name, b.WorkingDir, cwds, minIdle, now, keepWork)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s: %v\n", b.Name, err)
			continue
		}
		if inventoryErr != nil {
			for i := range cands {
				if cands[i].Eligible {
					cands[i].Eligible = false
					cands[i].Reason = "process inventory unavailable: " + inventoryErr.Error()
				}
			}
		}
		for i := range cands {
			c := &cands[i]
			if !c.Eligible {
				continue
			}
			if _, err := workbenchCleanupLease(leases, b.Name, &c.Snapshot); err != nil {
				c.Eligible, c.Reason = false, err.Error()
			}
		}
		all = append(all, cands...)
	}

	// Bound the size-measurement pass across every eligible candidate with a
	// SHARED deadline, not a per-call one -- a shared budget means the total
	// cost of `workbench prune` is capped regardless of how many eligible
	// workbenches there are.
	sizeCtx, cancel := context.WithTimeout(context.Background(), sizeScanBudget)
	defer cancel()
	sizes := map[string]int64{}
	sizeKnown := map[string]bool{}
	for _, c := range all {
		if !c.Eligible {
			continue
		}
		if sizeCtx.Err() != nil {
			continue // budget spent; leave the rest unmeasured, not zero
		}
		if kb, ok := workbench.DirSizeKB(sizeCtx, c.Dir); ok {
			sizes[c.Dir] = kb * 1024
			sizeKnown[c.Dir] = true
		}
	}

	items := make([]prunedItem, 0, len(all))
	var eligibleCount int
	var totalBytes int64
	var removed, removeFailed int
	for _, c := range all {
		it := prunedItem{
			Project: c.Project, Base: c.Base, Agent: c.Agent, Branch: c.Branch, Dir: c.Dir,
			Eligible: c.Eligible, Reason: c.Reason,
			IdleDays: c.IdleFor.Hours() / 24,
			Bytes:    sizes[c.Dir], SizeKnown: sizeKnown[c.Dir], KeepWork: c.KeepWork,
		}
		if c.Eligible {
			eligibleCount++
			totalBytes += sizes[c.Dir]
			if apply {
				base := baseByName[c.Base]
				fresh, code := workbenchState(base.WorkingDir, c.Agent)
				if fresh == nil {
					it.RemoveErr = fmt.Sprintf("re-check failed (exit %d)", code)
					removeFailed++
				} else {
					kept, err := applyPruneCandidate(base, fresh, keepWork, minIdle)
					it.KeptBranch, it.KeptHead = kept.Branch, kept.Head
					if err != nil {
						it.RemoveErr = err.Error()
						removeFailed++
					} else {
						it.Removed = true
						removed++
					}
				}
			}
		}
		items = append(items, it)
	}
	// Dead entries: registered workbench projects whose folder is gone, and
	// prunable git worktree records. Reported always; removed only on apply.
	var dead deadWorkbenchReport
	deadFailed := 0
	if allConfigs, lerr := registry.Load(); lerr == nil {
		scope := ""
		if pattern != "" && len(bases) == 1 {
			scope = bases[0].Name
		}
		dead = scanDeadWorkbenches(allConfigs, scope)
		if apply && (!keepWork || (removeFailed == 0 && inventoryErr == nil)) {
			deadFailed = applyDeadWorkbenches(&dead)
			removeFailed += deadFailed
		}
	} else {
		dead = deadWorkbenchReport{Entries: []deadWorkbenchEntry{}}
	}
	if removed > 0 || dead.Removed > 0 {
		cache.Invalidate()
	}

	if jsonOut {
		result := map[string]any{
			"workbenches":      items,
			"checked":          len(all),
			"eligible":         eligibleCount,
			"eligible_bytes":   totalBytes,
			"applied":          apply,
			"removed":          removed,
			"remove_failed":    removeFailed,
			"dead_workbenches": dead,
		}
		if inventoryErr != nil {
			result["source_error"] = inventoryErr.Error()
		}
		if code := emitJSON(result); code != 0 {
			return code
		}
		if inventoryErr != nil || (keepWork && removeFailed > 0) {
			return 1
		}
		return 0
	}

	printPruneReport(items, eligibleCount, totalBytes, apply, removed, removeFailed)
	printDeadWorkbenches(dead, apply)
	if removeFailed > 0 || inventoryErr != nil {
		return 1
	}
	return 0
}

func applyPruneCandidate(base *registry.ProjectConfig, st *workbench.State, keepWork bool, minIdle time.Duration) (workbench.KeptWork, error) {
	now := time.Now()
	if _, err := workbenchCleanupLease(workbenchLeaseViews(now), base.Name, st); err != nil {
		return workbench.KeptWork{}, err
	}
	if keepWork {
		since, err := workbench.IdleSince(st.Dir)
		if err != nil || now.Sub(since) < minIdle {
			return workbench.KeptWork{}, fmt.Errorf("workbench idle age could not be reconfirmed")
		}
	}
	return removeWorkbenchStateWithKeep(base, st.Agent, st, false, keepWork, false)
}

func printPruneReport(items []prunedItem, eligibleCount int, totalBytes int64, apply bool, removed, removeFailed int) {
	if len(items) == 0 {
		fmt.Println("commandem: no agent workbenches found.")
		return
	}
	if eligibleCount == 0 {
		fmt.Printf("commandem: %d workbench(es) checked, none idle enough to prune.\n", len(items))
	} else {
		verb := "eligible for removal"
		if apply {
			verb = "removed"
		}
		fmt.Printf("commandem: %d of %d workbench(es) %s (%s):\n", eligibleCount, len(items), verb, humanBytes(totalBytes))
	}
	// Every workbench is reported, not just the eligible ones -- a skip is
	// only trustworthy if it names WHY, and that must be visible in the
	// common case too (some eligible, some not), not only when nothing at
	// all qualifies.
	for _, it := range items {
		if !it.Eligible {
			fmt.Printf("  %-32s %-10s skip: %s\n", it.Project, it.Agent, it.Reason)
			continue
		}
		size := "unknown"
		if it.SizeKnown {
			size = humanBytes(it.Bytes)
		}
		status := ""
		switch {
		case apply && it.Removed:
			status = "  removed"
		case apply && it.RemoveErr != "":
			status = "  FAILED: " + it.RemoveErr
		}
		if it.KeptBranch != "" {
			status += "  kept on " + it.KeptBranch + " (" + it.KeptHead + ")"
		} else if !apply && it.KeepWork {
			status += "  will keep work before removal"
		}
		fmt.Printf("  %-32s %-10s idle %.1fd  %s%s\n", it.Project, it.Agent, it.IdleDays, size, status)
	}
	if eligibleCount == 0 {
		return
	}
	if !apply {
		fmt.Println("\nRe-run with --apply to remove them.")
	} else {
		fmt.Printf("\nremoved %d, %d failed.\n", removed, removeFailed)
	}
}

// pruneBases resolves prune's scope: an explicit pattern resolves to exactly
// one base project (same resolution every other workbench verb uses); an
// absent pattern covers EVERY registered project that is not itself a
// workbench (a workbench is never another workbench's base).
func pruneBases(pattern string) ([]registry.ProjectConfig, int) {
	if pattern != "" {
		cfg, code := resolveConfig(pattern)
		if cfg == nil {
			return nil, code
		}
		return []registry.ProjectConfig{*cfg}, 0
	}
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	var bases []registry.ProjectConfig
	for _, c := range configs {
		if workbench.IsTagged(c.Tags) || c.WorkingDir == "" {
			continue
		}
		bases = append(bases, c)
	}
	return bases, 0
}

// humanBytes renders a byte count the way the pressure/stats panes already
// do (fixed-point GB/MB), so prune's output reads consistently with the
// rest of the CLI.
func humanBytes(n int64) string {
	const (
		kb = 1024
		mb = kb * 1024
		gb = mb * 1024
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
