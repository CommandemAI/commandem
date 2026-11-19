package main

// PR-centric peer-review: AI-review a specific pull request (or commit range)
// and post the findings back as a GitHub review (`commandem review --pr N
// --post ...`), plus the raw PR dispatch actions the review pane needs
// (`commandem pr <pat> --number N --approve|--merge|--comment|--diff`). All
// GitHub interaction is `gh`-backed dispatch (same model as `open`); the
// outward-facing actions confirm unless --yes.

import (
	"bufio"
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/injectscan"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/secrets"
)

// confirmYes reads a line from stdin and reports whether it's an affirmative
// (y/yes). The shared y/N reader for the outward-facing PR actions.
func confirmYes() bool {
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// reviewTarget AI-reviews a specific PR (prNum>0) or commit range and, with
// --post, submits the findings as a GitHub PR review. Single-project: it needs
// a <pattern> to locate the repo.
// reviewInjectionBlocksPost decides whether a review may be POSTED back to
// GitHub given the injection findings in its source diff. Only a HIGH-severity
// signal blocks, and only when actually posting: a local review of a hostile
// diff is useful, publishing one under your account is not.
func reviewInjectionBlocksPost(findings []injectscan.Finding, posting bool) bool {
	return posting && injectscan.HasHigh(findings)
}

func reviewTarget(cmd *cobra.Command, args []string, provider llm.Provider,
	execute, asJSON bool, prNum int, diffRange string) int {
	post, _ := cmd.Flags().GetString("post")
	body, _ := cmd.Flags().GetString("body")
	yes, _ := cmd.Flags().GetBool("yes")

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: reviewing a PR/range needs a <pattern> to locate the repo.")
		return 2
	}
	p, code := resolveProject(strings.Join(args, " "))
	if p == nil {
		return code
	}
	if !isGitRepo(p.WorkingDir) {
		fmt.Fprintf(os.Stderr, "commandem: %s is not a git repository.\n", p.Name)
		return 1
	}
	if post != "" && post != "approve" && post != "comment" && post != "request-changes" {
		fmt.Fprintf(os.Stderr, "commandem: --post must be approve|comment|request-changes (got %q).\n", post)
		return 2
	}
	if post != "" && prNum <= 0 {
		fmt.Fprintln(os.Stderr, "commandem: --post requires --pr <number> (you post a review to a PR, not a range).")
		return 2
	}

	// Gather the target diff.
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var diff string
	var target string
	if prNum > 0 {
		if _, err := exec.LookPath("gh"); err != nil {
			fmt.Fprintln(os.Stderr, "commandem: `gh` (GitHub CLI) is required for --pr. Install it: https://cli.github.com/")
			return 1
		}
		out, err := ghPRDiff(ctx, p.WorkingDir, prNum)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: gh pr diff %d: %v\n", prNum, err)
			return 1
		}
		diff = out
		target = fmt.Sprintf("PR #%d", prNum)
	} else {
		out, err := exec.CommandContext(ctx, "git", "-C", p.WorkingDir, "diff", diffRange).Output()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: git diff %s: %v\n", diffRange, err)
			return 1
		}
		diff = strings.TrimSpace(string(out))
		target = diffRange
	}
	if strings.TrimSpace(diff) == "" {
		fmt.Printf("Nothing to review in %s (%s is empty).\n", p.Name, target)
		return 0
	}

	// Prompt-injection gate, mirroring the `issue` verb. A PR diff is
	// attacker-influenceable (anyone can open a PR), and --post writes the
	// model's output back to GitHub UNDER YOUR ACCOUNT -- so injected text
	// could author a comment, or an approval, in your name. That is the
	// channel the 2026-04 PR-title hijacks of Claude Code / Gemini CLI /
	// Copilot used. The diff is fenced as untrusted either way
	// (injectscan.Wrap in buildReviewPrompt); this gates the OUTWARD action.
	//
	// Calibrated deliberately: a local review still runs and prints on a
	// hostile diff (reading it is exactly what you want then) -- only the
	// posting is refused, and both escape paths are named rather than walled.
	findings := injectscan.Scan(diff)
	if blocked := reviewInjectionBlocksPost(findings, post != ""); len(findings) > 0 {
		fmt.Fprintf(os.Stderr, "commandem: NOTE: possible prompt-injection in %s:\n", target)
		for _, f := range findings {
			fmt.Fprintf(os.Stderr, "  [%s/%s] %s\n", f.Severity, f.Rule, f.Excerpt)
		}
		if blocked {
			fmt.Fprintln(os.Stderr, "commandem: refusing to --post a review built from injected content "+
				"(it would publish attacker-influenced text under your account). Re-run without --post to "+
				"read the review locally, then post it yourself with `commandem pr --comment` if it is sound.")
			return 1
		}
	}

	if model, _ := cmd.Flags().GetString("model"); model == "" {
		cfg := projectByName(p.Name)
		if cfg == nil {
			fmt.Fprintln(os.Stderr, "commandem: project configuration unavailable")
			return 1
		}
		binding := reviewRole(*cfg, diff, explicitCommandRole(cmd))
		discloseRole(binding)
		var err error
		provider, err = configuredRoleProvider(binding)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
	}
	// Dry-run gate (same as the working-tree path): show size + est cost.
	if !execute {
		tokens := estimateTokens(reviewPromptTemplate) + estimateTokens(diff)
		cost := float64(tokens) * provider.CostPerMillionTokens() / 1_000_000
		fmt.Printf("%s %s: %d diff lines. Model %s, est ~$%.4f (%d input tokens).\n",
			p.Name, target, countLines(diff), provider.Name(), cost, tokens)
		fmt.Println("Add --execute to run the review" +
			func() string {
				if post != "" {
					return " and --post " + post + " it to the PR."
				}
				return "."
			}())
		return 0
	}
	if !provider.Available() {
		fmt.Fprintf(os.Stderr, "commandem: %s is not configured (missing credentials).\n", provider.Name())
		return 1
	}

	finding := runReviewWithProvider(provider, p.Name, diff)
	if asJSON {
		return reviewPrintJSON([]reviewFinding{finding})
	}
	reviewPrintHuman([]reviewFinding{finding})

	// Post the findings back to the PR as a review.
	if post != "" {
		reviewBody := strings.Join(finding.Findings, "\n")
		if strings.TrimSpace(body) != "" {
			reviewBody = body + "\n\n" + reviewBody
		}
		reviewBody = "AI review (polaris):\n\n" + reviewBody
		if !yes {
			fmt.Printf("\nPost this as a %q review on %s #%d? [y/N] ", post, p.Name, prNum)
			if !confirmYes() {
				fmt.Println("Not posted.")
				return 0
			}
		}
		if err := ghPRReview(ctx, p.WorkingDir, prNum, post, reviewBody); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: gh pr review: %v\n", err)
			return 1
		}
		fmt.Printf("Posted %s review to %s #%d.\n", post, p.Name, prNum)
	}
	return 0
}

// ghPRDiff returns the unified diff of a PR via `gh pr diff`.
func ghPRDiff(ctx context.Context, workingDir string, number int) (string, error) {
	c := exec.CommandContext(ctx, "gh", "pr", "diff", fmt.Sprintf("%d", number))
	c.Dir = workingDir
	out, err := c.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ghPRReview submits a review via `gh pr review`. mode is approve|comment|
// request-changes.
func ghPRReview(ctx context.Context, workingDir string, number int, mode, body string) error {
	flag := map[string]string{
		"approve":         "--approve",
		"comment":         "--comment",
		"request-changes": "--request-changes",
	}[mode]
	args := []string{"pr", "review", fmt.Sprintf("%d", number), flag}
	if strings.TrimSpace(body) != "" {
		args = append(args, "--body", body)
	}
	c := exec.CommandContext(ctx, "gh", args...)
	c.Dir = workingDir
	c.Stderr = os.Stderr
	return c.Run()
}

// cmdPR is the raw (non-AI) PR dispatch surface the review pane + CLI use:
// diff/view a PR, or act on it (approve / request-changes / comment / merge).
// Outward-facing actions confirm unless --yes.
func cmdPR(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem pr` requires a project <pattern> and --number.")
		return 2
	}
	p, code := resolveProject(strings.Join(args, " "))
	if p == nil {
		return code
	}
	number, _ := cmd.Flags().GetInt("number")
	if number <= 0 {
		fmt.Fprintln(os.Stderr, "commandem: --number <PR> is required.")
		return 2
	}
	if _, err := exec.LookPath("gh"); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: `gh` (GitHub CLI) is required. Install it: https://cli.github.com/")
		return 1
	}

	showDiff, _ := cmd.Flags().GetBool("diff")
	view, _ := cmd.Flags().GetBool("view")
	approve, _ := cmd.Flags().GetBool("approve")
	requestChanges, _ := cmd.Flags().GetBool("request-changes")
	comment, _ := cmd.Flags().GetString("comment")
	merge, _ := cmd.Flags().GetBool("merge")
	yes, _ := cmd.Flags().GetBool("yes")

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	switch {
	case showDiff:
		out, err := ghPRDiff(ctx, p.WorkingDir, number)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Print(secrets.Apply(out))
		return 0
	case view:
		return runGHPR(ctx, p.WorkingDir, "view", number, nil)
	case approve:
		return confirmGHReview(ctx, p, number, "approve", "", yes)
	case requestChanges:
		return confirmGHReview(ctx, p, number, "request-changes", comment, yes)
	case comment != "":
		return confirmGHReview(ctx, p, number, "comment", comment, yes)
	case merge:
		if !yes {
			fmt.Printf("Merge %s #%d? [y/N] ", p.Name, number)
			if !confirmYes() {
				fmt.Println("Not merged.")
				return 0
			}
		}
		return runGHPR(ctx, p.WorkingDir, "merge", number, []string{"--squash"})
	default:
		fmt.Fprintln(os.Stderr, "commandem: pick an action: --diff, --view, --approve, --request-changes, --comment <text>, or --merge.")
		return 2
	}
}

// confirmGHReview confirms (unless yes) then submits a gh pr review.
func confirmGHReview(ctx context.Context, p *project.Project, number int, mode, body string, yes bool) int {
	if !yes {
		fmt.Printf("%s %s #%d? [y/N] ", mode, p.Name, number)
		if !confirmYes() {
			fmt.Println("Cancelled.")
			return 0
		}
	}
	if err := ghPRReview(ctx, p.WorkingDir, number, mode, body); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("%s: %s #%d done.\n", mode, p.Name, number)
	return 0
}

// runGHPR runs a `gh pr <sub> <number> [extra...]` in the repo, streaming
// output.
func runGHPR(ctx context.Context, workingDir, sub string, number int, extra []string) int {
	args := append([]string{"pr", sub, fmt.Sprintf("%d", number)}, extra...)
	c := exec.CommandContext(ctx, "gh", args...)
	c.Dir = workingDir
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: gh pr %s: %v\n", sub, err)
		return 1
	}
	return 0
}
