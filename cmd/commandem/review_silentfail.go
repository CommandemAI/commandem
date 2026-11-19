package main

// `commandem review --lens silent-failure` (roadmap Mission 842) and the
// SAME lens folded into `commandem audit`'s default panel (when a free
// judge is seated) share this file: a named review focus looking
// specifically for silent failures -- empty catches, overly broad
// exception handling, swallowed errors, and mock/fallback values
// reachable from production code. The deterministic AST pre-pass
// (internal/silentfail) always runs first and feeds its candidates into
// the model prompt, so the lens is not prompt-only -- it verifies
// mechanically-found evidence instead of asking the model to eyeball a
// whole diff for a pattern regex/AST already finds for free.
//
// Free-routed by default like review --structured: no explicit --model
// means cost-first local/on-device routing, never a silent cloud spend.

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/silentfail"
	"github.com/spf13/cobra"
)

// lensSilentFailure is the only --lens value supported today; named as a
// const so cmdReview/cmdAudit validate against one place.
const lensSilentFailure = "silent-failure"

// SilentFailureFinding is one model-verified (or model-found) silent
// failure, additive JSON like StructuredReview's shape.
type SilentFailureFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Severity string `json:"severity"`
	Issue    string `json:"issue"`
	Evidence string `json:"evidence,omitempty"`
}

// SilentFailureReview is the --lens silent-failure wire shape, and what
// `commandem audit`'s "silent_failure" field carries when the lens folds
// in. Candidates (the deterministic pre-pass) are ALWAYS included when
// present, even when the model pass failed -- a dropped model call must
// never also lose free, already-computed evidence.
type SilentFailureReview struct {
	Project    string                 `json:"project,omitempty"`
	Available  bool                   `json:"available"`
	Reason     string                 `json:"reason,omitempty"`
	Provider   string                 `json:"provider,omitempty"`
	Candidates []silentfail.Candidate `json:"candidates,omitempty"`
	Findings   []SilentFailureFinding `json:"findings,omitempty"`
	Raw        string                 `json:"raw,omitempty"` // unparseable model output, kept for honesty
}

// parseSilentFailureFindings extracts the model's JSON, tolerating fences
// and surrounding prose (first '{' to last '}'), the same tolerant parse
// review_structured.go's parseStructuredReview uses. A failure returns
// ok=false -- the caller keeps the raw text rather than fabricating.
func parseSilentFailureFindings(out string) ([]SilentFailureFinding, bool) {
	s := strings.TrimSpace(out)
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start < 0 || end <= start {
		return nil, false
	}
	var wrapper struct {
		Findings []SilentFailureFinding `json:"findings"`
	}
	if err := json.Unmarshal([]byte(s[start:end+1]), &wrapper); err != nil {
		return nil, false
	}
	return wrapper.Findings, true
}

// runSilentFailureLens is the shared engine: scan, prompt, query, parse.
// It never errors -- a querier failure or nil querier yields a result with
// Available=false and Reason set, but the (free, deterministic)
// Candidates are populated regardless, so a missing/failed model call
// never also hides mechanically-certain evidence.
func runSilentFailureLens(dir, diff string, querier llm.Provider, providerName string) SilentFailureReview {
	candidates := silentfail.ScanDiff(dir, diff)
	if querier == nil {
		return SilentFailureReview{Available: false, Candidates: candidates,
			Reason: "no provider available for the silent-failure lens"}
	}
	prompt := silentfail.LensPrompt(diff, candidates)
	out, err := querier.Query(prompt, 1200)
	if err != nil {
		return SilentFailureReview{Available: false, Candidates: candidates, Provider: providerName,
			Reason: fmt.Sprintf("lens query failed: %v", err)}
	}
	findings, ok := parseSilentFailureFindings(out)
	if !ok {
		return SilentFailureReview{Available: true, Candidates: candidates, Provider: providerName,
			Raw: strings.TrimSpace(out)}
	}
	return SilentFailureReview{Available: true, Candidates: candidates, Provider: providerName, Findings: findings}
}

// cmdReviewSilentFailure handles `review <pattern> --lens silent-failure`.
func cmdReviewSilentFailure(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	execute, _ := cmd.Flags().GetBool("execute")
	model := ""
	if cmd.Flags().Changed("model") {
		model, _ = cmd.Flags().GetString("model")
	}

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: --lens silent-failure needs a project pattern (the lens is per-project).")
		return 2
	}
	pattern := strings.Join(args, " ")
	p, code := resolveProject(pattern)
	if p == nil {
		return code
	}
	if !isGitRepo(p.WorkingDir) {
		fmt.Fprintf(os.Stderr, "commandem: %s is not a git repository.\n", p.Name)
		return 1
	}

	emit := func(sr SilentFailureReview) int {
		sr.Project = p.Name
		if asJSON {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"silent_failure_review": sr})
			return 0
		}
		printSilentFailureReview(sr)
		return 0
	}

	diff := getProjectDiffForReview(p.WorkingDir)
	if strings.TrimSpace(diff) == "" {
		return emit(SilentFailureReview{Available: false, Reason: "no uncommitted changes to analyze"})
	}

	provider, providerName, err := resolveStructuredProvider(model, execute)
	if err != nil {
		return emit(SilentFailureReview{Available: false, Reason: err.Error(),
			Candidates: silentfail.ScanDiff(p.WorkingDir, diff)})
	}
	provider = llm.WithPrivacyContext(provider, llm.QueryOptions{Project: p.Name, WorkingDir: p.WorkingDir})

	budget := llm.InputCharBudget(provider, 1600)
	if budget > 16000 {
		budget = 16000
	}
	if len(diff) > budget {
		diff = diff[:budget] + "\n[diff truncated to provider window]"
	}

	return emit(runSilentFailureLens(p.WorkingDir, diff, provider, providerName))
}

func printSilentFailureReview(sr SilentFailureReview) {
	if !sr.Available {
		fmt.Printf("silent-failure lens unavailable: %s\n", sr.Reason)
		if len(sr.Candidates) > 0 {
			fmt.Printf("  (%d deterministic candidate(s) found but not yet model-verified)\n", len(sr.Candidates))
			for _, c := range sr.Candidates {
				fmt.Printf("    - %s:%d [%s] %s\n", c.File, c.Line, c.Pattern, c.Snippet)
			}
		}
		return
	}
	src := sr.Provider
	if src == "" {
		src = "unknown provider"
	}
	if sr.Project != "" {
		fmt.Printf("Silent-failure review for %s  [%s]\n", sr.Project, src)
	} else {
		fmt.Printf("Silent-failure review  [%s]\n", src)
	}
	if len(sr.Findings) == 0 && sr.Raw == "" {
		fmt.Println("  no silent-failure findings.")
	}
	for _, f := range sr.Findings {
		fmt.Printf("\n  [%s] %s", f.Severity, f.File)
		if f.Line > 0 {
			fmt.Printf(":%d", f.Line)
		}
		fmt.Printf("\n    %s\n", f.Issue)
		if f.Evidence != "" {
			fmt.Printf("    evidence: %s\n", f.Evidence)
		}
	}
	if sr.Raw != "" {
		fmt.Printf("\n  raw output:\n%s\n", sr.Raw)
	}
}
