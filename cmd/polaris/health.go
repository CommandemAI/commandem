package main

// `polaris health` audits engineering hygiene across registered
// projects. Where `polaris doctor` checks registry health (stale
// working_dirs, toml drift), `polaris health` checks each project for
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
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/health"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sources"
	"github.com/example-org/private-repo/internal/store"
)

func cmdHealth(args []string) int {
	flagSet := flag.NewFlagSet("health", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris health [pattern] [--json] [--apply]")
		fmt.Fprintln(flagSet.Output(),
			"  Audits engineering hygiene across registered projects.")
		fmt.Fprintln(flagSet.Output(),
			"  Default: dry-run. --apply auto-fixes what's fixable.")
		flagSet.PrintDefaults()
	}
	asJSON := flagSet.Bool("json", false,
		"Machine-readable JSON output.")
	apply := flagSet.Bool("apply", false,
		"Auto-fix what's fixable (e.g. install pre-commit hooks).")
	tag := flagSet.String("tag", "", "Filter to projects with this tag.")
	group := flagSet.String("group", "", "Filter to projects in this group.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}
	configs = filterConfigsByGroup(filterConfigsByTag(configs, *tag), *group)
	if len(configs) == 0 {
		fmt.Println("polaris: no registered projects (`polaris add <path>`).")
		return 0
	}

	// Optional pattern filter.
	positional := flagSet.Args()
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris health` takes at most one pattern argument.")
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
			fmt.Fprintf(os.Stderr,
				"polaris: no project matching %q.\n", positional[0])
			return 1
		}
		configs = filtered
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
	g, _ := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for i, c := range configs {
		i, c := i, c
		g.Go(func() error {
			hp := health.RunProjectChecks(c)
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
	if *apply {
		for i := range projectResults {
			for j := range projectResults[i].Checks {
				c := &projectResults[i].Checks[j]
				if c.Fixable && c.Status == health.StatusFail {
					if health.ApplyFix(projectResults[i].WorkingDir, c) {
						fixCount++
					}
				}
			}
		}
	}

	// Update persisted state under a cross-process lock. The menubar
	// shells `polaris health --json` (which writes here) concurrently
	// with any CLI run, so an unlocked load-merge-save would lose
	// first_seen/resolved_at stamps (last-writer-wins). Load inside the
	// lock so the merge sees fresh state.
	now := time.Now()
	if err := store.WithLock(health.StatePath(), func() error {
		hs := health.LoadState()
		if hs.SchemaVersion > health.CurrentSchemaVersion {
			return fmt.Errorf("health.json written by a newer polaris (v%d > v%d); refusing to rewrite (run `polaris update`)",
				hs.SchemaVersion, health.CurrentSchemaVersion)
		}
		for _, hp := range projectResults {
			prev := hs.Projects[hp.ProjectName]
			hs.Projects[hp.ProjectName] = health.UpdateFindings(prev, hp.Checks, now)
		}
		return health.SaveState(hs)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: save health state: %v\n", err)
		// Non-fatal; continue to print results.
	}

	// Count totals.
	totalChecks := 0
	anyFail := false
	for _, hp := range projectResults {
		totalChecks += hp.Total
		if hp.Passed < hp.Total {
			anyFail = true
		}
	}

	// Output.
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{
			"projects": projectResults,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: encode json: %v\n", err)
			return 1
		}
		if anyFail {
			return 1
		}
		return 0
	}

	fmt.Printf("polaris: health audit -- %d project(s), %d checks\n\n",
		len(projectResults), totalChecks)
	for _, hp := range projectResults {
		fmt.Printf("  %-28s %d/%d pass\n", hp.ProjectName, hp.Passed, hp.Total)
		for _, c := range hp.Checks {
			glyph := glyphFor(string(c.Status))
			fmt.Printf("    %s %s\n", glyph, checkLabel(c))
		}
		fmt.Println()
	}

	if fixCount > 0 {
		fmt.Printf("polaris: applied %d fix(es). Re-run `polaris health` to confirm.\n", fixCount)
	} else if *apply {
		fmt.Println("polaris: --apply: nothing fixable to apply.")
	}

	if anyFail {
		return 1
	}
	return 0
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
		"pre_commit_hooks":  "pre-commit hooks",
		"test_files":        "test files",
		"linter_configured": "linter configured",
		"trunk_based":       "trunk-based",
		"git_clean":         "git",
		"claudemd_brief":    "CLAUDE.md brief",
		"gitignore":         "gitignore",
		"large_files":       "large files",
		"backup_status":     "backup",
		"working_dir":       "working directory",
	}
	label := labels[c.Name]
	if label == "" {
		label = c.Name
	}
	return fmt.Sprintf("%s: %s", label, c.Message)
}
