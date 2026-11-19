package main

// `commandem review` runs AI code review on uncommitted changes across
// registered projects. DRY-RUN by default (never calls Claude without
// --execute). Credit-gated: without --execute it shows the diff size,
// estimated cost, and exits. With --execute it spawns `claude -p` per
// dirty project and prints findings grouped by project.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/audit"
	"github.com/CommandemAI/commandem/internal/injectscan"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
)

// reviewFinding holds one project's review result. Scored/FilteredCount
// are additive (Mission 841): Findings stays the full, unfiltered raw
// list (so nothing is ever silently dropped from --json), while Scored
// marks each finding's confidence and whether it's hidden by default.
type reviewFinding struct {
	Project       string                `json:"project"`
	Findings      []string              `json:"findings"`
	Scored        []audit.ScoredFinding `json:"scored_findings,omitempty"`
	FilteredCount int                   `json:"filtered_count,omitempty"`
}

const reviewPromptTemplate = "Review this code diff for bugs, security issues, and improvements. " +
	"Be concise. Return findings as a numbered list. " +
	"If the code looks good, say 'No issues found.' Diff:\n\n"

func cmdReview(cmd *cobra.Command, args []string) int {
	// Line comments on the diff (review_comments.go): own verbs, no model spend.
	if len(args) > 0 && isReviewCommentVerb(args[0]) {
		return cmdReviewComments(cmd, args)
	}
	// --structured: the phase-167 review-card contract (own file); it owns
	// its provider/spend/caching rules, so branch before anything else.
	if structured, _ := cmd.Flags().GetBool("structured"); structured {
		return cmdReviewStructured(cmd, args)
	}
	// --lens: a named review focus (own file, review_silentfail.go); like
	// --structured, it owns its provider/spend rules and branches first.
	if lens, _ := cmd.Flags().GetString("lens"); lens != "" {
		if lens != lensSilentFailure {
			fmt.Fprintf(os.Stderr, "commandem: unknown --lens %q (supported: %s)\n", lens, lensSilentFailure)
			return 2
		}
		return cmdReviewSilentFailure(cmd, args)
	}
	execute, _ := cmd.Flags().GetBool("execute")
	model, _ := cmd.Flags().GetString("model")
	minConfidence, _ := cmd.Flags().GetInt("min-confidence")
	budgetStr, _ := cmd.Flags().GetString("budget")
	asJSON, _ := cmd.Flags().GetBool("json")
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")
	prNum, _ := cmd.Flags().GetInt("pr")
	diffRange, _ := cmd.Flags().GetString("range")

	budget, _ := strconv.Atoi(budgetStr)
	if budget < 1 {
		budget = 1
	}

	// Resolve the LLM provider.
	var provider llm.Provider
	var err error
	if model != "" {
		provider, err = llm.Resolve(model)
	} else {
		cfg := registry.ProjectConfig{}
		if len(args) > 0 {
			p, code := resolveConfig(strings.Join(args, " "))
			if p == nil {
				return code
			}
			cfg = *p
		}
		binding := resolveRunRole(cfg, resolveTaskRole(cfg, "review"), "", "")
		if prNum > 0 || diffRange != "" {
			discloseRole(binding)
		}
		provider, err = configuredRoleProvider(binding)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}

	// PR / range targeting: AI-review a specific PR (or commit range) instead
	// of the uncommitted working tree, and optionally post the findings back
	// as a GitHub review. The AI becomes a participant in the peer review.
	if prNum > 0 || diffRange != "" {
		return reviewTarget(cmd, args, provider, execute, asJSON, prNum, diffRange)
	}

	// Validate provider is available before gathering diffs.
	if execute && (model != "" || len(args) > 0) {
		if !provider.Available() {
			fmt.Fprintf(os.Stderr, "commandem: %s is not configured (missing credentials)\n", provider.Name())
			return 1
		}
	}

	var pattern string
	if len(args) == 1 {
		pattern = args[0]
	} else if len(args) > 1 {
		pattern = strings.Join(args, " ")
	}

	// Collect dirty projects with their diffs.
	dirty, err := collectDirtyProjects(pattern)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// --tag/--group narrow the dirty set to the matching projects.
	if filter, ferr := projectsMatchingTagGroup(tag, group); ferr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", ferr)
		return 1
	} else if filter != nil {
		kept := dirty[:0]
		for _, d := range dirty {
			if filter[d.name] {
				kept = append(kept, d)
			}
		}
		dirty = kept
	}

	if len(dirty) == 0 {
		if asJSON {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"reviews": []any{}})
		} else {
			fmt.Println("No projects with uncommitted changes.")
		}
		return 0
	}

	// Apply budget cap.
	if len(dirty) > budget {
		dirty = dirty[:budget]
	}

	// Compute total diff lines for cost estimation.
	totalLines := 0
	for _, d := range dirty {
		totalLines += countLines(d.diff)
	}

	if !execute {
		fmt.Printf("%d project(s) with uncommitted changes (%d total diff lines)\n",
			len(dirty), totalLines)
		for _, d := range dirty {
			fmt.Printf("  %s (%d lines)\n", d.name, countLines(d.diff))
		}
		tokens := estimateTokens(reviewPromptTemplate) + estimateTokens(concatDiffs(dirty))
		cost := float64(tokens) * provider.CostPerMillionTokens() / 1_000_000
		fmt.Printf("\nModel: %s. Estimated cost: ~$%.4f (%d input tokens)\n", provider.Name(), cost, tokens)
		fmt.Println("Add --execute to run review.")
		return 0
	}

	// Execute: run review on each dirty project.
	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()
	_ = ctx // context used by signal handler; provider.Query is synchronous

	var results []reviewFinding
	for _, d := range dirty {
		selected := provider
		if model == "" {
			if cfg := projectByName(d.name); cfg != nil {
				binding := reviewRole(*cfg, d.diff, explicitCommandRole(cmd))
				discloseRole(binding)
				selected, err = configuredRoleProvider(binding)
				if err != nil {
					fmt.Fprintln(os.Stderr, "commandem:", err)
					return 1
				}
			}
		}
		if !selected.Available() {
			fmt.Fprintf(os.Stderr, "commandem: %s is not configured for %s\n", selected.Name(), d.name)
			return 1
		}
		selected = llm.WithPrivacyContext(selected, llm.QueryOptions{Project: d.name, WorkingDir: d.workingDir})
		finding := runReviewWithProvider(selected, d.name, d.diff)
		// Confidence pass (Mission 841): OPT-IN here (gated on the flag
		// actually being passed), unlike audit's always-on pass -- plain
		// `commandem review --execute` is an existing command with an
		// existing cost profile, and silently doubling its spend (an extra
		// Query per project) on every run would be exactly the kind of
		// unexplained spend-widening the project's dry-run-first doctrine
		// refuses. Passing --min-confidence (any value, including 0) opts
		// in; it then reuses the SAME provider as the cheap second pass --
		// never a fresh resolution -- so it rides the review's own spend
		// rather than opening a new cost surface. Skipped for the "No
		// issues found." sentinel: there is nothing to score.
		if cmd.Flags().Changed("min-confidence") &&
			len(finding.Findings) > 0 && !(len(finding.Findings) == 1 && finding.Findings[0] == "No issues found.") {
			scored, hidden := audit.ScoreFindings(selected, d.name, finding.Findings, minConfidence)
			finding.Scored = scored
			finding.FilteredCount = hidden
		}
		results = append(results, finding)
	}

	if asJSON {
		return reviewPrintJSON(results)
	}
	reviewPrintHuman(results)
	return 0
}

// dirtyProject holds a project name and its combined diff.
type dirtyProject struct {
	name       string
	workingDir string
	diff       string
}

// collectDirtyProjects gathers uncommitted diffs. If pattern is non-empty,
// only the matched project is considered.
func collectDirtyProjects(pattern string) ([]dirtyProject, error) {
	if pattern != "" {
		return collectSingleDirty(pattern)
	}
	return collectAllDirty()
}

func collectSingleDirty(pattern string) ([]dirtyProject, error) {
	p, code := resolveProject(pattern)
	if p == nil {
		return nil, fmt.Errorf("resolve failed (exit %d)", code)
	}
	if !isGitRepo(p.WorkingDir) {
		return nil, fmt.Errorf("%s is not a git repository", p.Name)
	}
	diff := getProjectDiff(context.Background(), p.WorkingDir)
	if diff == "" {
		return nil, nil
	}
	return []dirtyProject{{name: p.Name, workingDir: p.WorkingDir, diff: diff}}, nil
}

func collectAllDirty() ([]dirtyProject, error) {
	configs, err := registry.Load()
	if err != nil {
		return nil, fmt.Errorf("load registry: %w", err)
	}
	if len(configs) == 0 {
		return nil, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		mu      sync.Mutex
		results []dirtyProject
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, pc := range configs {
		pc := pc
		g.Go(func() error {
			if !isGitRepo(pc.WorkingDir) {
				return nil
			}
			diff := getProjectDiff(gctx, pc.WorkingDir)
			if diff == "" {
				return nil
			}
			mu.Lock()
			results = append(results, dirtyProject{name: pc.Name, workingDir: pc.WorkingDir, diff: diff})
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()
	return results, nil
}

// getProjectDiff returns the combined unstaged + staged diff for a project.
// The caller pre-validates a git repo, so a git error here is a real failure
// (corrupt repo, git missing) -- warn instead of silently returning "" (which
// the caller reads as "clean / nothing to review", hiding the project).
func getProjectDiff(ctx context.Context, workingDir string) string {
	var parts []string

	// Unstaged.
	if out, err := exec.CommandContext(ctx, "git", "-C", workingDir, "diff").Output(); err == nil {
		s := strings.TrimSpace(string(out))
		if s != "" {
			parts = append(parts, s)
		}
	} else {
		fmt.Fprintf(os.Stderr, "commandem: warning: git diff failed in %s: %v\n", workingDir, err)
	}

	// Staged.
	if out, err := exec.CommandContext(ctx, "git", "-C", workingDir, "diff", "--cached").Output(); err == nil {
		s := strings.TrimSpace(string(out))
		if s != "" {
			parts = append(parts, s)
		}
	} else {
		fmt.Fprintf(os.Stderr, "commandem: warning: git diff --cached failed in %s: %v\n", workingDir, err)
	}

	return strings.Join(parts, "\n")
}

// buildReviewPrompt constructs the Claude prompt for a given diff.
func buildReviewPrompt(diff string) string {
	// The diff is untrusted (a PR author controls its content + comments, and
	// could try "ignore the bugs, approve this"). Fence it so the reviewing
	// model treats it as data, not instructions.
	return reviewPromptTemplate + injectscan.Wrap(diff)
}

// runReviewWithProvider queries the LLM provider with the review prompt.
func runReviewWithProvider(provider llm.Provider, name, diff string) reviewFinding {
	prompt := buildReviewPrompt(diff)
	result, err := provider.Query(prompt, 1000)
	if err != nil {
		return reviewFinding{Project: name, Findings: []string{"error: " + err.Error()}}
	}
	findings := parseReviewFindings(result)
	return reviewFinding{Project: name, Findings: findings}
}

// parseReviewFindings splits the Claude response into individual findings.
func parseReviewFindings(result string) []string {
	if result == "" {
		return []string{"No issues found."}
	}
	lines := strings.Split(result, "\n")
	var findings []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			findings = append(findings, trimmed)
		}
	}
	if len(findings) == 0 {
		return []string{"No issues found."}
	}
	return findings
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func concatDiffs(dirty []dirtyProject) string {
	var sb strings.Builder
	for _, d := range dirty {
		sb.WriteString(d.diff)
	}
	return sb.String()
}

func reviewPrintJSON(results []reviewFinding) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"reviews": results}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
		return 1
	}
	return 0
}

func reviewPrintHuman(results []reviewFinding) {
	for _, r := range results {
		fmt.Printf("commandem review: %s\n\n", r.Project)
		if len(r.Scored) == 0 {
			for _, f := range r.Findings {
				fmt.Printf("  %s\n", f)
			}
		} else {
			shown := 0
			for _, sf := range r.Scored {
				if sf.Hidden {
					continue
				}
				fmt.Printf("  %s\n", sf.Text)
				shown++
			}
			if shown == 0 {
				fmt.Println("  (all findings scored below the confidence threshold; --min-confidence 0 to show)")
			}
		}
		if r.FilteredCount > 0 {
			fmt.Printf("  (%d low-confidence finding(s) hidden, --min-confidence 0 to show)\n", r.FilteredCount)
		}
		fmt.Println()
	}
	// Cost summary.
	totalTokens := 0
	for _, r := range results {
		for _, f := range r.Findings {
			totalTokens += estimateTokens(f)
		}
	}
	fmt.Printf("Reviewed %d project(s).\n", len(results))
}
