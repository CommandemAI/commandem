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

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/webshot"
)

// analyzeDefaultPrompt keeps `analyze` inside commandem's coding-coordination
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
// Pairs with `commandem screenshots --watch`, which can hand a fresh
// screenshot straight to this.
func cmdAnalyze(cmd *cobra.Command, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem analyze [flags] <image> [prompt...]")
		return 2
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// args[0] is the IMPLEMENTATION to look at: a local image, OR a URL of a
	// running dev server, which we screenshot first via headless Chrome (the
	// visual-verify capture, phase 28) so `analyze --against <design>` can judge
	// the LIVE render against the design it was built from.
	var img string
	if isHTTPURL(args[0]) {
		shot, serr := os.CreateTemp("", "polaris-shot-*.png")
		if serr != nil {
			fmt.Fprintf(os.Stderr, "commandem: temp file: %v\n", serr)
			return 1
		}
		shot.Close()
		img = shot.Name()
		defer os.Remove(img)
		width, _ := cmd.Flags().GetInt("width")
		fmt.Fprintf(os.Stderr, "commandem: capturing %s ...\n", args[0])
		if cerr := webshot.Capture(ctx, args[0], img, webshot.Options{Width: width}); cerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", cerr)
			return 1
		}
	} else {
		abs, aerr := filepath.Abs(args[0])
		if aerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", aerr)
			return 1
		}
		if info, serr := os.Stat(abs); serr != nil || info.IsDir() {
			fmt.Fprintf(os.Stderr, "commandem: no readable image at %q\n", args[0])
			return 1
		}
		img = abs
	}

	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	printOnly, _ := cmd.Flags().GetBool("print")
	against, _ := cmd.Flags().GetString("against")

	var prompt string
	if against != "" {
		// Design-verify mode: <image> is the IMPLEMENTATION (a screenshot or
		// a `make snapshots` render), --against is the DESIGN it was built
		// from -- the verify leg of the design->code pipeline (intake:
		// `commandem design`; implement: the agent runtime; verify: this).
		mock, aerr := filepath.Abs(against)
		if aerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", aerr)
			return 1
		}
		if info, serr := os.Stat(mock); serr != nil || info.IsDir() {
			fmt.Fprintf(os.Stderr, "commandem: no readable design/mockup at %q\n", against)
			return 1
		}
		prompt = designVerifyPrompt(mock, img, strings.TrimSpace(strings.Join(args[1:], " ")))
	} else {
		instruction := analyzeDefaultPrompt
		if extra := strings.TrimSpace(strings.Join(args[1:], " ")); extra != "" {
			instruction = extra
		}
		prompt = fmt.Sprintf("%s\n\nRead and analyze this image: %s\nDo not modify any files.",
			instruction, img)
	}

	if printOnly {
		fmt.Println(prompt)
		return 0
	}

	// The image path is absolute, so the session's working dir only sets
	// which repo context claude has; cwd (usually the project you're in) is
	// the right default and keeps scoping positional, not a --project flag.
	workDir, _ := os.Getwd()
	return analyzeImage(ctx, img, prompt, workDir, model, effort, 0)
}

// isHTTPURL reports whether s is an http(s) URL (the visual-verify capture
// path) vs a local image file.
func isHTTPURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// analyzeImage runs claude on a fully-built prompt referencing an image and
// prints the analysis. Shared by `analyze` and the screenshots watcher.
func analyzeImage(ctx context.Context, img, prompt, workDir, model, effort string, memLimit int) int {
	fmt.Fprintf(os.Stderr, "commandem: analyzing %s ...\n", filepath.Base(img))
	out, _, runErr := agents.Run(ctx, workDir, prompt, "default", model, effort, memLimit)
	if runErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: analyze failed: %v\n", runErr)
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
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	prompt := fmt.Sprintf("%s\n\nRead and analyze this image: %s\nDo not modify any files.",
		analyzeDefaultPrompt, abs)
	workDir, _ := os.Getwd()
	return analyzeImage(ctx, abs, prompt, workDir, model, "", 0)
}

// designVerifyPrompt builds the two-image design-verify instruction: the
// implementation screenshot judged against the design it was built from.
// Structured output so the wizard/CI can act on it, prose so a human can.
func designVerifyPrompt(mockup, impl, extra string) string {
	var b strings.Builder
	b.WriteString("You are verifying an IMPLEMENTATION against its DESIGN.\n\n")
	fmt.Fprintf(&b, "Read the design/mockup image: %s\n", mockup)
	fmt.Fprintf(&b, "Read the implementation screenshot: %s\n\n", impl)
	b.WriteString("Compare them and report:\n")
	b.WriteString("1. VERDICT (first line): one of MATCHES / CLOSE / DIVERGES.\n")
	b.WriteString("2. GAPS: every meaningful difference -- layout, spacing, typography, color, missing or extra elements -- each on one line as `- [high|medium|low] <what differs> -> <concrete fix>`. Judge intent, not pixels: renderer antialiasing and font hinting are not gaps.\n")
	b.WriteString("3. FAITHFUL: one short line on what matches well.\n")
	b.WriteString("Do not modify any files.")
	if extra != "" {
		fmt.Fprintf(&b, "\n\nAdditional constraints from the user: %s", extra)
	}
	return b.String()
}
