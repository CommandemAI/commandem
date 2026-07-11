package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/llm"
)

// resolveLocalFirst picks an LLM provider preferring LOCAL -- the "local/Apple
// providers first" doctrine for the analysis verbs. An explicit --model wins;
// otherwise it routes cheapest-first (apple > local > gemini > openai > claude),
// so the free on-device Apple model is used when available and cloud is only the
// fallback.
func resolveLocalFirst(model string) (llm.Provider, error) {
	if model != "" && model != "auto" {
		return llm.Resolve(model)
	}
	p, _, err := llm.Route(llm.RoutePref{Quality: "low"})
	return p, err
}

// gitCapture runs a git command in dir and returns stdout ("" on error).
func gitCapture(dir string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// capDiff bounds a diff sent to the model; oversized diffs are truncated with a
// visible marker so the model (and the reader) know context was cut. Truncation
// lands on a UTF-8 rune boundary so a multibyte diff never emits a broken rune.
func capDiff(diff string, max int) string {
	if len(diff) <= max {
		return diff
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(diff[cut]) {
		cut--
	}
	return diff[:cut] + "\n\n[... diff truncated at " + fmt.Sprintf("%d", max) + " bytes ...]"
}

// cmdCommit drafts a Conventional Commits message from the STAGED diff using a
// local-first model. Prints the draft (--json for structured); --commit applies
// it with `git commit` (confirmed once unless --yes).
func cmdCommit(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: commit requires a single <project> pattern.")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	model, _ := cmd.Flags().GetString("model")
	jsonOut, _ := cmd.Flags().GetBool("json")
	doCommit, _ := cmd.Flags().GetBool("commit")
	yes, _ := cmd.Flags().GetBool("yes")

	staged := strings.TrimSpace(gitCapture(cfg.WorkingDir, "diff", "--cached"))
	if staged == "" {
		fmt.Fprintln(os.Stderr, "commandem: nothing staged -- `git add` the changes you want to commit first.")
		return 1
	}

	provider, err := resolveLocalFirst(model)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !provider.Available() {
		fmt.Fprintf(os.Stderr, "commandem: the %s provider isn't available (configure it, or pass --model).\n", provider.Name())
		return 1
	}

	prompt := "Write a Conventional Commits message for this STAGED git diff.\n\n" +
		"Rules:\n" +
		"- First line: `<type>(<scope>): <subject>`, imperative mood, <= 72 chars.\n" +
		"- type is one of: feat, fix, refactor, chore, docs, test, style.\n" +
		"- Then a blank line, then a body wrapped at ~72 columns explaining WHY (not what).\n" +
		"- Output ONLY the commit message. No preamble, no explanation, no code fences.\n\n" +
		"Diff:\n" + capDiff(staged, min(16000, llm.InputCharBudget(provider, 500)))

	out, err := provider.Query(prompt, 500)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: draft failed: %v\n", err)
		return 1
	}
	msg := cleanDraft(out)

	if jsonOut {
		return emitJSON(map[string]any{"project": cfg.Name, "provider": provider.Name(), "message": msg})
	}

	fmt.Println(msg)
	fmt.Fprintf(os.Stderr, "\n(drafted by %s)\n", provider.Name())

	if doCommit {
		if !yes {
			fmt.Fprint(os.Stderr, "Commit with this message? [y/N] ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
				fmt.Fprintln(os.Stderr, "Aborted (nothing committed).")
				return 0
			}
		}
		c := exec.Command("git", "-C", cfg.WorkingDir, "commit", "-F", "-")
		c.Stdin = strings.NewReader(msg)
		c.Stdout = os.Stderr
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: git commit failed: %v\n", err)
			return 1
		}
	}
	return 0
}

// cmdTestgap analyzes recent changes for MISSING TESTS using a local-first model:
// which changed functions/branches/edge cases lack a test, and the concrete tests
// to add. Reads the uncommitted diff, else the last commit's diff.
func cmdTestgap(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: testgap requires a single <project> pattern.")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	model, _ := cmd.Flags().GetString("model")
	jsonOut, _ := cmd.Flags().GetBool("json")

	diff := strings.TrimSpace(gitCapture(cfg.WorkingDir, "diff"))
	scope := "uncommitted changes"
	if diff == "" {
		diff = strings.TrimSpace(gitCapture(cfg.WorkingDir, "show", "--format=", "HEAD"))
		scope = "the last commit"
	}
	if diff == "" {
		fmt.Fprintln(os.Stderr, "commandem: no recent changes to analyze (nothing uncommitted and no commits).")
		return 1
	}

	provider, err := resolveLocalFirst(model)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !provider.Available() {
		fmt.Fprintf(os.Stderr, "commandem: the %s provider isn't available (configure it, or pass --model).\n", provider.Name())
		return 1
	}

	prompt := "Analyze this git diff for TEST COVERAGE GAPS.\n\n" +
		"For the changed code, identify functions, branches, and edge cases that are NOT " +
		"covered by a test in the diff. List concrete tests to ADD -- each as a short name " +
		"plus what it should assert -- prioritized by risk (bug-prone or user-facing first). " +
		"Be specific to THIS code; skip generic advice. If the diff already adds adequate " +
		"tests, say so briefly. Output markdown.\n\n" +
		"Diff:\n" + capDiff(diff, min(16000, llm.InputCharBudget(provider, 1200)))

	out, err := provider.Query(prompt, 1200)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: analysis failed: %v\n", err)
		return 1
	}
	out = strings.TrimSpace(out)

	if jsonOut {
		return emitJSON(map[string]any{"project": cfg.Name, "provider": provider.Name(), "scope": scope, "analysis": out})
	}
	fmt.Printf("Test-gap analysis for %s (%s, via %s):\n\n%s\n", cfg.Name, scope, provider.Name(), out)
	return 0
}

// cleanDraft strips the wrappers a model sometimes adds around a commit message
// (a leading "Here's ..." line, surrounding ``` fences) so the output is ready to
// paste or pipe to `git commit -F -`.
func cleanDraft(s string) string {
	s = strings.TrimSpace(s)
	// Drop a surrounding code fence.
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		if j := strings.LastIndex(s, "```"); j >= 0 {
			s = s[:j]
		}
	}
	return strings.TrimSpace(s)
}
