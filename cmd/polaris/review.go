package main

// `polaris review` runs AI code review on uncommitted changes across
// registered projects. DRY-RUN by default (never calls Claude without
// --execute). Credit-gated: without --execute it shows the diff size,
// estimated cost, and exits. With --execute it spawns `claude -p` per
// dirty project and prints findings grouped by project.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/claudebin"
	"github.com/example-org/private-repo/internal/registry"
)

// reviewFinding holds one project's review result.
type reviewFinding struct {
	Project  string   `json:"project"`
	Findings []string `json:"findings"`
}

const reviewPromptTemplate = "Review this code diff for bugs, security issues, and improvements. " +
	"Be concise. Return findings as a numbered list. " +
	"If the code looks good, say 'No issues found.' Diff:\n\n"

func cmdReview(args []string) int {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(),
			"Usage: polaris review [--execute] [--budget N] [--json] [<pattern>]")
		fmt.Fprintln(fs.Output(),
			"  Run AI code review on uncommitted changes.")
		fmt.Fprintln(fs.Output(),
			"  Default: dry-run (shows diff size and cost estimate).")
		fs.PrintDefaults()
	}
	execute := fs.Bool("execute", false, "Actually call Claude for review (costs quota).")
	budget := fs.Int("budget", 5, "Maximum projects to review per run.")
	asJSON := fs.Bool("json", false, "Emit machine-readable JSON.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *budget < 1 {
		*budget = 1
	}

	// Validate claude is available before gathering diffs.
	if *execute {
		if claudebin.Path() == "" {
			fmt.Fprintln(os.Stderr, "polaris: "+claudebin.NotFoundMsg)
			return 1
		}
	}

	positional := fs.Args()
	var pattern string
	if len(positional) == 1 {
		pattern = positional[0]
	} else if len(positional) > 1 {
		pattern = strings.Join(positional, " ")
	}

	// Collect dirty projects with their diffs.
	dirty, err := collectDirtyProjects(pattern)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	if len(dirty) == 0 {
		if *asJSON {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"reviews": []any{}})
		} else {
			fmt.Println("No projects with uncommitted changes.")
		}
		return 0
	}

	// Apply budget cap.
	if len(dirty) > *budget {
		dirty = dirty[:*budget]
	}

	// Compute total diff lines for cost estimation.
	totalLines := 0
	for _, d := range dirty {
		totalLines += countLines(d.diff)
	}

	if !*execute {
		fmt.Printf("%d project(s) with uncommitted changes (%d total diff lines)\n",
			len(dirty), totalLines)
		for _, d := range dirty {
			fmt.Printf("  %s (%d lines)\n", d.name, countLines(d.diff))
		}
		tokens := estimateTokens(reviewPromptTemplate) + estimateTokens(concatDiffs(dirty))
		cost := estimateReviewCost(tokens)
		fmt.Printf("\nEstimated cost: ~$%.2f (%d input tokens)\n", cost, tokens)
		fmt.Println("Add --execute to run Claude review.")
		return 0
	}

	// Execute: run Claude review on each dirty project.
	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()

	var results []reviewFinding
	for _, d := range dirty {
		finding := runReviewClaude(ctx, d.name, d.diff)
		results = append(results, finding)
	}

	if *asJSON {
		return reviewPrintJSON(results)
	}
	reviewPrintHuman(results)
	return 0
}

// dirtyProject holds a project name and its combined diff.
type dirtyProject struct {
	name string
	diff string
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
	return []dirtyProject{{name: p.Name, diff: diff}}, nil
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
	g.SetLimit(8)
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
			results = append(results, dirtyProject{name: pc.Name, diff: diff})
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()
	return results, nil
}

// getProjectDiff returns the combined unstaged + staged diff for a project.
func getProjectDiff(ctx context.Context, workingDir string) string {
	var parts []string

	// Unstaged.
	if out, err := exec.CommandContext(ctx, "git", "-C", workingDir, "diff").Output(); err == nil {
		s := strings.TrimSpace(string(out))
		if s != "" {
			parts = append(parts, s)
		}
	}

	// Staged.
	if out, err := exec.CommandContext(ctx, "git", "-C", workingDir, "diff", "--cached").Output(); err == nil {
		s := strings.TrimSpace(string(out))
		if s != "" {
			parts = append(parts, s)
		}
	}

	return strings.Join(parts, "\n")
}

// buildReviewPrompt constructs the Claude prompt for a given diff.
func buildReviewPrompt(diff string) string {
	return reviewPromptTemplate + diff
}

// runReviewClaude spawns `claude -p` with the review prompt.
func runReviewClaude(ctx context.Context, name, diff string) reviewFinding {
	bin := claudebin.Path()
	if bin == "" {
		return reviewFinding{Project: name, Findings: []string{"error: " + claudebin.NotFoundMsg}}
	}

	prompt := buildReviewPrompt(diff)
	cmd := exec.CommandContext(ctx, bin,
		"-p",
		"--output-format", "text",
		"--max-tokens", "1000",
		prompt,
	)
	cmd.Env = claudeEnvForReview()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return reviewFinding{Project: name, Findings: []string{"error: " + msg}}
	}

	result := strings.TrimSpace(stdout.String())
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

// estimateReviewCost returns a rough USD estimate for review tokens.
// Uses Claude Sonnet pricing (~$3/1M input tokens) as a baseline.
func estimateReviewCost(tokens int) float64 {
	return float64(tokens) * 3.0 / 1_000_000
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
		fmt.Fprintf(os.Stderr, "polaris: encode json: %v\n", err)
		return 1
	}
	return 0
}

func reviewPrintHuman(results []reviewFinding) {
	for _, r := range results {
		fmt.Printf("polaris review: %s\n\n", r.Project)
		for _, f := range r.Findings {
			fmt.Printf("  %s\n", f)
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

// claudeEnvForReview strips nested-session markers (same as agents).
func claudeEnvForReview() []string {
	src := os.Environ()
	out := make([]string, 0, len(src))
	for _, kv := range src {
		drop := false
		for _, v := range []string{"CLAUDECODE", "CLAUDE_CODE_SSE_PORT"} {
			if strings.HasPrefix(kv, v+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return claudebin.EnsurePATH(out)
}
