package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/agents"
)

// analyzeDefaultPrompt keeps `analyze` inside polaris's coding-coordination
// lane: it asks claude for the coding-relevant content of an image rather
// than open-ended description (which would drift toward a general image
// assistant). Overridden when the user supplies their own prompt.
const analyzeDefaultPrompt = "Analyze this screenshot/image for its coding-relevant content: " +
	"transcribe any error message, stack trace, console or log output verbatim; " +
	"describe any UI/layout bug; or, if it's a design/mockup, summarize what to build. " +
	"Be concise and actionable."

// cmdAnalyze sends an image to claude for analysis (its Read tool ingests
// the image) and prints the result. Read-only in practice: the prompt
// instructs no file changes and the RiskyToolDenylist floor still applies.
// Pairs with `polaris screenshots --watch`, which can hand a fresh
// screenshot straight to this.
func cmdAnalyze(cmd *cobra.Command, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris analyze [flags] <image> [prompt...]")
		return 2
	}
	img, err := filepath.Abs(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if info, serr := os.Stat(img); serr != nil || info.IsDir() {
		fmt.Fprintf(os.Stderr, "polaris: no readable image at %q\n", args[0])
		return 1
	}

	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	printOnly, _ := cmd.Flags().GetBool("print")

	instruction := analyzeDefaultPrompt
	if extra := strings.TrimSpace(strings.Join(args[1:], " ")); extra != "" {
		instruction = extra
	}
	prompt := fmt.Sprintf("%s\n\nRead and analyze this image: %s\nDo not modify any files.",
		instruction, img)

	if printOnly {
		fmt.Println(prompt)
		return 0
	}

	// The image path is absolute, so the session's working dir only sets
	// which repo context claude has; cwd (usually the project you're in) is
	// the right default and keeps scoping positional, not a --project flag.
	workDir, _ := os.Getwd()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return analyzeImage(ctx, img, prompt, workDir, model, effort, 0)
}

// analyzeImage runs claude on a fully-built prompt referencing an image and
// prints the analysis. Shared by `analyze` and the screenshots watcher.
func analyzeImage(ctx context.Context, img, prompt, workDir, model, effort string, memLimit int) int {
	fmt.Fprintf(os.Stderr, "polaris: analyzing %s ...\n", filepath.Base(img))
	out, _, runErr := agents.Run(ctx, workDir, prompt, "default", model, effort, memLimit)
	if runErr != nil {
		fmt.Fprintf(os.Stderr, "polaris: analyze failed: %v\n", runErr)
		return 1
	}
	fmt.Println(strings.TrimSpace(out))
	return 0
}

// cmdAnalyzeRun is the screenshots-watcher entry point: analyze an image
// path with the coding-oriented default prompt in the cwd context.
func cmdAnalyzeRun(ctx context.Context, img, model string) int {
	abs, err := filepath.Abs(img)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	prompt := fmt.Sprintf("%s\n\nRead and analyze this image: %s\nDo not modify any files.",
		analyzeDefaultPrompt, abs)
	workDir, _ := os.Getwd()
	return analyzeImage(ctx, abs, prompt, workDir, model, "", 0)
}
