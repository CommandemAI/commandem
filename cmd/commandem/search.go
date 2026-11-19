package main

// `commandem search "<query>"` greps every registered project in
// parallel. Uses `git grep` per project, which is fast and respects
// .gitignore + .git/info/exclude (untracked files are intentionally
// not searched -- the same posture VS Code's "Find in workspace"
// defaults to). Non-git projects are skipped, with a count surfaced
// so the user knows their non-git directory wasn't searched.
//
// Output: a per-project listing with file:line:text matches, or
// --json for a flat machine-readable structure. Bounded
// per-project so a stray match-everything query (e.g. searching
// for `the`) can't flood the terminal.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/textreplace"
)

type searchMatch struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type searchResult struct {
	Project    string        `json:"project"`
	WorkingDir string        `json:"working_dir"`
	Matches    []searchMatch `json:"matches"`
	Truncated  bool          `json:"truncated,omitempty"`
}

func cmdSearch(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	ext, _ := cmd.Flags().GetString("ext")
	maxStr, _ := cmd.Flags().GetString("max")
	maxPerProject, _ := strconv.Atoi(maxStr)
	ignoreCase, _ := cmd.Flags().GetBool("i")
	replaceMode := cmd.Flags().Changed("replace")
	apply, _ := cmd.Flags().GetBool("apply")
	expect, _ := cmd.Flags().GetString("expect")
	projectPattern, _ := cmd.Flags().GetString("in")

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr,
			"commandem: usage: commandem search [flags] <query>")
		return 2
	}
	query := strings.Join(args, " ")
	if replaceMode {
		replacement, _ := cmd.Flags().GetString("replace")
		return cmdSearchReplace(cmd, projectPattern, query, replacement, ext, ignoreCase, apply, expect, asJSON)
	}
	if apply || expect != "" || projectPattern != "" {
		fmt.Fprintln(os.Stderr, "commandem: --in, --apply, and --expect are replacement flags; add --replace=<text>.")
		return 2
	}

	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	// Search defaults to the ACTIVE workspace (only its projects); --all-workspaces
	// breaks out to the whole registry.
	projects = workspaceScopeConfigs(projects)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		mu      sync.Mutex
		results []searchResult
		skipped []string
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit) // parallelism cap (matches the rest of the source fan-out)
	for _, p := range projects {
		p := p
		g.Go(func() error {
			if !isGitRepo(p.WorkingDir) {
				mu.Lock()
				skipped = append(skipped, p.Name)
				mu.Unlock()
				return nil
			}
			matches, trunc := gitGrep(gctx, p.WorkingDir, query, ext,
				maxPerProject, ignoreCase)
			// Mask likely secrets in the matched line so a grep across every
			// repo can't spill a key onto the terminal. COMMANDEM_NO_REDACT=1 opts out.
			for i := range matches {
				matches[i].Text = secrets.Apply(matches[i].Text)
			}
			if len(matches) > 0 {
				mu.Lock()
				results = append(results, searchResult{
					Project: p.Name, WorkingDir: p.WorkingDir,
					Matches: matches, Truncated: trunc,
				})
				mu.Unlock()
			}
			return nil
		})
	}
	_ = g.Wait() // individual goroutines never return non-nil

	sort.Slice(results, func(i, j int) bool { return results[i].Project < results[j].Project })
	sort.Strings(skipped)

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{
			"query":           query,
			"results":         results,
			"skipped_non_git": skipped,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
			return 1
		}
		return 0
	}

	if len(results) == 0 {
		fmt.Printf("No matches for %q across %d project(s).\n",
			query, len(projects))
		if len(skipped) > 0 {
			fmt.Printf("(skipped %d non-git: %s)\n",
				len(skipped), strings.Join(skipped, ", "))
		}
		return 0
	}

	totalMatches := 0
	for _, r := range results {
		totalMatches += len(r.Matches)
		fmt.Printf("=== %s (%s) ===\n", r.Project, r.WorkingDir)
		for _, m := range r.Matches {
			fmt.Printf("  %s:%d: %s\n", m.File, m.Line, m.Text)
		}
		if r.Truncated {
			fmt.Printf("  ... (truncated at --max=%d; pass --max=0 for all)\n",
				maxPerProject)
		}
		fmt.Println()
	}
	fmt.Printf("%d match(es) across %d project(s).\n",
		totalMatches, len(results))
	if len(skipped) > 0 {
		fmt.Printf("Skipped non-git: %s.\n", strings.Join(skipped, ", "))
	}
	return 0
}

type searchReplaceResponse struct {
	Project       string   `json:"project"`
	Find          string   `json:"find"`
	Replacement   string   `json:"replacement"`
	Files         int      `json:"files"`
	Replacements  int      `json:"replacements"`
	PlanHash      string   `json:"plan_hash"`
	Diff          string   `json:"diff"`
	DiffTruncated bool     `json:"diff_truncated,omitempty"`
	SkippedBinary []string `json:"skipped_binary,omitempty"`
	SkippedLarge  []string `json:"skipped_large,omitempty"`
	Applied       bool     `json:"applied"`
}

func cmdSearchReplace(cmd *cobra.Command, projectPattern, find, replacement, ext string,
	ignoreCase, apply bool, expect string, asJSON bool) int {
	if strings.TrimSpace(projectPattern) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --replace requires --in naming exactly one project.")
		return 2
	}
	if apply && strings.TrimSpace(expect) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --apply requires --expect <plan-hash> from a replacement preview.")
		return 2
	}
	cfg, code := resolveConfig(projectPattern)
	if cfg == nil {
		return code
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
	defer cancel()
	opts := textreplace.Options{
		Find: find, Replacement: replacement, Extension: ext, CaseInsensitive: ignoreCase,
	}
	plan, err := textreplace.Build(ctx, cfg.WorkingDir, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: replacement preview: %v\n", err)
		return 1
	}
	if apply && expect != plan.Hash {
		fmt.Fprintf(os.Stderr, "commandem: replacement plan is stale (expected %s, current %s); preview again.\n", expect, plan.Hash)
		return 1
	}
	if apply {
		if err := textreplace.Apply(cfg.WorkingDir, plan); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: apply replacement: %v\n", err)
			return 1
		}
	}
	resp := searchReplaceResponse{
		Project: cfg.Name, Find: find, Replacement: replacement,
		Files: plan.Files, Replacements: plan.Replacements, PlanHash: plan.Hash,
		Diff: plan.Diff, DiffTruncated: plan.DiffTruncated,
		SkippedBinary: plan.SkippedBinary, SkippedLarge: plan.SkippedLarge,
		Applied: apply,
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(resp); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: encode replacement plan: %v\n", err)
			return 1
		}
		return 0
	}
	verb := "Would replace"
	if apply {
		verb = "Replaced"
	}
	fmt.Printf("%s %d occurrence(s) across %d tracked file(s) in %s.\n",
		verb, plan.Replacements, plan.Files, cfg.Name)
	if len(plan.SkippedBinary) > 0 || len(plan.SkippedLarge) > 0 {
		fmt.Printf("Skipped %d binary/non-regular and %d files over 8 MiB.\n",
			len(plan.SkippedBinary), len(plan.SkippedLarge))
	}
	if !apply {
		if plan.Diff != "" {
			fmt.Printf("\n%s", plan.Diff)
			if plan.DiffTruncated {
				fmt.Println("\n... preview truncated at 2 MiB")
			}
		}
		fmt.Printf("\nPlan: %s\nApply: commandem search --in %q --replace %q --apply --expect %s %q\n",
			plan.Hash, cfg.Name, replacement, plan.Hash, find)
	}
	return 0
}

// gitGrep runs git grep in workingDir and parses its
// `path:line:text` output. ext (e.g. ".go") narrows via git grep's
// pathspec syntax. maxPer caps results (0 = unlimited). Returns the
// parsed matches and whether truncation kicked in.
func gitGrep(ctx context.Context, workingDir, query, ext string,
	maxPer int, ignoreCase bool) ([]searchMatch, bool) {
	args := []string{"-C", workingDir, "grep", "--line-number"}
	if ignoreCase {
		args = append(args, "--ignore-case")
	}
	args = append(args, "-e", query, "--")
	if ext != "" {
		args = append(args, "*"+ext)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	out, err := cmd.Output()
	if err != nil {
		// git grep exits 1 when there are zero matches -- that's
		// not an error, just no results. Anything else (exec
		// failure, bad query, etc.) silently skips: the search
		// shouldn't fail loudly because one repo is broken.
		return nil, false
	}
	var matches []searchMatch
	truncated := false
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		// Parse "path:line:text". Path can contain colons (rare on
		// macOS), so SplitN(3) keeps the rest as text.
		parts := strings.SplitN(line, ":", 3)
		if len(parts) < 3 {
			continue
		}
		var lineNo int
		_, _ = fmt.Sscanf(parts[1], "%d", &lineNo) // lineNo stays 0 on parse failure
		matches = append(matches, searchMatch{
			File: parts[0], Line: lineNo, Text: parts[2],
		})
		if maxPer > 0 && len(matches) >= maxPer {
			truncated = true
			break
		}
	}
	return matches, truncated
}

func isGitRepo(dir string) bool {
	if dir == "" {
		return false
	}
	gp := filepath.Join(dir, ".git")
	st, err := os.Stat(gp)
	if err != nil {
		return false
	}
	return st.Mode().IsRegular() || st.IsDir()
}
