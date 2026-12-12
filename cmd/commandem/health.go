package main

// `commandem health` audits engineering hygiene across registered
// projects. Where `commandem doctor` checks registry health (stale
// working_dirs, toml drift), `commandem health` checks each project for
// best practices: pre-commit hooks, test coverage, linter config,
// trunk-based development, git hygiene, CLAUDE.md brief currency,
// and gitignore coverage.
//
// Default is dry-run (read-only). `--apply` auto-fixes what's fixable
// (currently: running `pre-commit install` when the tool is on PATH
// and the config exists). `--json` emits machine-readable output.
// An optional positional pattern narrows to one project.
//
// This file is the verb layer only: flag parsing, the per-project
// parallel fan-out, state persistence under a cross-process lock, and
// output formatting. The check + auto-fix + state logic lives in
// internal/health.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/attnfeedback"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/lowpri"
	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/store"
)

func cmdHealth(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")
	onlyChecks, _ := cmd.Flags().GetStringSlice("check")
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")
	ackBranch, _ := cmd.Flags().GetString("ack-branch")

	// --check scopes --apply to specific check names (surgical fixes from the
	// app's per-check button). Empty = fix everything fixable.
	onlySet := make(map[string]bool, len(onlyChecks))
	for _, n := range onlyChecks {
		onlySet[strings.TrimSpace(n)] = true
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	configs = filterConfigsByGroup(filterConfigsByTag(configs, tag), group)
	if len(configs) == 0 {
		fmt.Println("commandem: no registered projects (`commandem add <path>`).")
		return 0
	}

	// Optional pattern filter.
	positional := args
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem health` takes at most one pattern argument.")
		return 2
	}
	if len(positional) == 1 {
		pattern := strings.ToLower(positional[0])
		var filtered []registry.ProjectConfig
		for _, c := range configs {
			lower := strings.ToLower(c.Name)
			if lower == pattern || strings.Contains(lower, pattern) {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) == 0 {
			fmt.Fprintln(os.Stderr, match.NoProjectLine(positional[0]))
			return 1
		}
		configs = filtered
	}

	// A multi-project health sweep is BATCH work: self-demote so 43 repos of
	// checks/fixes can never starve the owner's GUI (the 2026-08-14 05:19Z
	// field wedge: a default-priority --apply sweep pegged all 16 cores and
	// the app's watchdog auto-restarted a starved-not-stuck window).
	if len(configs) > 1 {
		lowpri.Demote("multi-project health sweep")
	}

	// --ack-branch: record a deliberately-kept branch so the trunk-based
	// check stops flagging it (a sub-action, not an audit: it writes the
	// ack and exits). The branch must actually exist -- a typo'd ack would
	// silently suppress nothing forever.
	if ackBranch != "" {
		if len(configs) != 1 {
			fmt.Fprintln(os.Stderr,
				"commandem: --ack-branch needs a pattern matching exactly one project.")
			return 2
		}
		c := configs[0]
		if !health.BranchExists(c.WorkingDir, ackBranch) {
			fmt.Fprintf(os.Stderr, "commandem: no branch %q in %s.\n", ackBranch, c.Name)
			return 2
		}
		if err := store.WithLock(health.StatePath(), func() error {
			hs := health.LoadState()
			if hs.SchemaVersion > health.CurrentSchemaVersion {
				return fmt.Errorf("health.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
					hs.SchemaVersion, health.CurrentSchemaVersion)
			}
			if !hs.AckBranch(c.Name, ackBranch) {
				return nil // already acked; idempotent, nothing to write
			}
			return health.SaveState(hs)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: ack branch: %v\n", err)
			return 1
		}
		fmt.Printf("commandem: acked branch %q for %s; the trunk-based check now excludes it (reported as acked).\n",
			ackBranch, c.Name)
		return 0
	}

	// Run checks in parallel per project.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	type indexedResult struct {
		idx int
		hp  health.Project
	}
	var (
		mu      sync.Mutex
		results []indexedResult
	)
	// `--check directive_drift` alone (the app's poll) reads just that check,
	// not the whole audit, and persists only that check's finding.
	driftOnly := !apply && len(onlySet) == 1 && onlySet["directive_drift"]
	g, _ := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for i, c := range configs {
		i, c := i, c
		g.Go(func() error {
			var hp health.Project
			if driftOnly {
				hp = health.RunDriftCheck(c)
			} else {
				hp = health.RunProjectChecksWithHooks(c, onlySet)
			}
			mu.Lock()
			results = append(results, indexedResult{idx: i, hp: hp})
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()

	// Sort by original registry order.
	sort.Slice(results, func(a, b int) bool {
		return results[a].idx < results[b].idx
	})
	projectResults := make([]health.Project, len(results))
	for i, r := range results {
		projectResults[i] = r.hp
	}

	// Apply fixes if requested.
	fixCount := 0
	if apply {
		for i := range projectResults {
			for j := range projectResults[i].Checks {
				c := &projectResults[i].Checks[j]
				if len(onlySet) > 0 && !onlySet[c.Name] {
					continue // --check scoped this out
				}
				// StatusFail -> install/repair; StatusSkip + Fixable ->
				// phase-122 removal of our marked copy of a disabled hook.
				if c.Fixable && (c.Status == health.StatusFail || c.Status == health.StatusSkip) {
					if health.ApplyFix(projectResults[i].ProjectName, projectResults[i].WorkingDir, c) {
						fixCount++
					}
				}
			}
		}
	}

	// Update persisted state under a cross-process lock. The menubar
	// shells `commandem health --json` (which writes here) concurrently
	// with any CLI run, so an unlocked load-merge-save would lose
	// first_seen/resolved_at stamps (last-writer-wins). Load inside the
	// lock so the merge sees fresh state.
	now := time.Now()
	if err := store.WithLock(health.StatePath(), func() error {
		hs := health.LoadState()
		if hs.SchemaVersion > health.CurrentSchemaVersion {
			return fmt.Errorf("health.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
				hs.SchemaVersion, health.CurrentSchemaVersion)
		}
		for _, hp := range projectResults {
			prev := hs.Projects[hp.ProjectName]
			if driftOnly {
				if len(hp.Checks) == 0 {
					continue
				}
				// A one-check read must not resolve the other checks' findings.
				for _, c := range hp.Checks {
					prev = health.MergeFinding(prev, c, now)
				}
				hs.Projects[hp.ProjectName] = prev
				continue
			}
			hs.Projects[hp.ProjectName] = health.UpdateFindings(prev, hp.Checks, now)
		}
		// Drop history for projects that are no longer registered. The live
		// set is the FULL registry plus archived entries, never the
		// tag/group/pattern-filtered view above.
		if n := health.PruneState(&hs, registeredProjectNames()); n > 0 {
			fmt.Fprintf(os.Stderr, "commandem: pruned health history for %d unregistered project(s)\n", n)
		}
		return health.SaveState(hs)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save health state: %v\n", err)
		// Non-fatal; continue to print results.
	}

	// --check also scopes DISPLAY, independent of --apply: this is the
	// fleet-wide rollup shape (`commandem health --check claudemd_quality
	// --json` across every registered project). Persistence above already
	// ran against the full, unfiltered check list (a scoped VIEW must never
	// make an unrelated check look resolved); only what's counted/printed
	// below is scoped. An empty onlySet is a no-op, so the default (no
	// --check) path is byte-for-byte unchanged.
	displayResults := filterProjectsByCheck(projectResults, onlySet)

	// Owner-wide checks run once, not per project. --check scopes them too.
	var fleet []health.Result
	for _, c := range health.FleetChecks() {
		if len(onlySet) == 0 || onlySet[c.Name] {
			fleet = append(fleet, c)
		}
	}

	// Count totals.
	totalChecks := 0
	anyFail := false
	for _, c := range fleet {
		totalChecks++
		if c.Status == health.StatusFail {
			anyFail = true
		}
	}
	for _, hp := range displayResults {
		totalChecks += hp.Total
		for _, c := range hp.Checks {
			anyFail = anyFail || c.Status == health.StatusFail
		}
	}

	// Owner's-eye signal (Mission 801): a cheap, in-process notification-
	// budget check (board + inbox only; see health_ownereye.go), surfaced
	// additively like doctor's idle_workbenches -- informational, never
	// gating health's own exit code, so a new signal can't silently turn
	// into a new hard failure for every project's health run.
	ownerEye := ownerEyeHealthSignal()

	// Weekly owner verdicts are informational and read once for a fleet view.
	// They must not change project pass/fail totals or resolve findings.
	var feedback *attnfeedback.WeeklyHealth
	if len(onlySet) == 0 || onlySet["needs_you_feedback"] {
		weekly := attnfeedback.SummarizeWeeklyHealth(attnfeedback.Path(), now)
		feedback = &weekly
	}

	// Output.
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		report := map[string]any{
			"projects":  displayResults,
			"fleet":     fleet,
			"owner_eye": ownerEye,
			// Additive: per-state counts and the projects behind on the
			// standing directives, over the full audited set.
			"directive_drift": health.SummarizeDrift(projectResults),
		}
		if feedback != nil {
			report["needs_you_feedback"] = feedback
		}
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
			return 1
		}
		if anyFail {
			return 1
		}
		return 0
	}

	scopeNote := ""
	if len(onlyChecks) > 0 {
		scopeNote = fmt.Sprintf(" (check: %s)", strings.Join(onlyChecks, ", "))
	}
	fmt.Printf("commandem: health audit%s -- %d project(s), %d checks\n\n",
		scopeNote, len(displayResults), totalChecks)
	if len(fleet) > 0 {
		fmt.Printf("  %-28s\n", "all projects")
		for _, c := range fleet {
			glyph := colorizeGlyph(glyphFor(string(c.Status)), string(c.Status))
			fmt.Printf("    %s %s\n", glyph, checkLabel(c))
		}
		fmt.Println()
	}
	for _, hp := range displayResults {
		fmt.Printf("  %-28s %d/%d pass\n", hp.ProjectName, hp.Passed, hp.Total)
		for _, c := range hp.Checks {
			glyph := colorizeGlyph(glyphFor(string(c.Status)), string(c.Status))
			fmt.Printf("    %s %s\n", glyph, checkLabel(c))
		}
		fmt.Println()
	}

	if fixCount > 0 {
		fmt.Printf("commandem: applied %d fix(es). Re-run `commandem health` to confirm.\n", fixCount)
	} else if apply {
		fmt.Println("commandem: --apply: nothing fixable to apply.")
	}

	printOwnerEyeHealth(os.Stdout, ownerEye)
	if feedback != nil {
		printNeedsYouFeedbackHealth(os.Stdout, *feedback)
	}

	if anyFail {
		return 1
	}
	return 0
}

// filterProjectsByCheck returns a copy of projects with each project's
// Checks trimmed to only the names in `only`, and Passed/Total recomputed
// from the filtered set. A nil/empty `only` is a no-op (returns projects
// unchanged) -- the default `commandem health` behavior stays exactly as
// before. Non-empty, this is the fleet-wide ROLLUP shape: `commandem
// health --check claudemd_quality --json` across every registered project
// shows just that one check per project, reusing the existing --check
// flag (which previously only scoped --apply) rather than adding a new
// flag/verb.
func filterProjectsByCheck(projects []health.Project, only map[string]bool) []health.Project {
	if len(only) == 0 {
		return projects
	}
	out := make([]health.Project, len(projects))
	for i, hp := range projects {
		var filtered []health.Result
		for _, c := range hp.Checks {
			if only[c.Name] {
				filtered = append(filtered, c)
			}
		}
		passed := 0
		for _, c := range filtered {
			if c.Status == health.StatusPass {
				passed++
			}
		}
		out[i] = health.Project{
			ProjectName: hp.ProjectName,
			WorkingDir:  hp.WorkingDir,
			Checks:      filtered,
			Passed:      passed,
			Total:       len(filtered),
		}
	}
	return out
}

func glyphFor(status string) string {
	switch status {
	case "pass":
		return "[ok]"
	case "fail":
		return "[!]"
	case "skip":
		return "[-]"
	default:
		return "[?]"
	}
}

// checkLabel formats a check result for human display.
func checkLabel(c health.Result) string {
	// Map internal check names to human-readable labels.
	labels := map[string]string{
		"polaris_manifest":     "commandem.toml",
		"roadmap":              "roadmap",
		"roadmap_current":      "roadmap current",
		"full_suite":           "full suite (nightly)",
		"pre_commit_hooks":     "pre-commit hooks",
		"roadmap_push_binding": "roadmap push binding",
		"memory_capture_hook":  "memory capture hook",
		"ticket_stamp_hook":    "ticket stamp hook",
		"test_files":           "test files",
		"linter_configured":    "linter configured",
		"trunk_based":          "trunk-based",
		"git_clean":            "git",
		"claudemd_brief":       "CLAUDE.md brief",
		"claudemd_quality":     "CLAUDE.md quality",
		"gitignore":            "gitignore",
		"large_files":          "large files",
		"backup_status":        "backup",
		"working_dir":          "working directory",
	}
	label := labels[c.Name]
	if label == "" {
		label = c.Name
	}
	return fmt.Sprintf("%s: %s", label, c.Message)
}

// registeredProjectNames is every registered project name plus archived ones
// (an archived project is hidden, not gone, and keeps its acks). It returns nil
// when the registry cannot be read or is empty, which makes pruning a no-op.
func registeredProjectNames() map[string]bool {
	all, err := registry.Load()
	if err != nil || len(all) == 0 {
		return nil
	}
	names := make(map[string]bool, len(all))
	for _, c := range all {
		names[c.Name] = true
	}
	if dir := registry.ArchiveDir(); dir != "" {
		if archived, aerr := registry.LoadFrom(dir); aerr == nil {
			for _, c := range archived {
				names[c.Name] = true
			}
		}
	}
	return names
}
