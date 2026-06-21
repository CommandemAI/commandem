package main

// `polaris eval-codebase` sends a structured summary of a project's
// codebase to an LLM for independent quality assessment. DRY-RUN by
// default. Useful for getting an outside perspective on architecture,
// code quality, and completeness from a model that didn't write the code.

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/example-org/private-repo/internal/llm"
)

func cmdEvalCodebase(args []string) int {
	fs := flag.NewFlagSet("eval-codebase", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(),
			"Usage: polaris eval-codebase [--execute] [--model gemini|openai|claude] [<pattern>]")
		fmt.Fprintln(fs.Output(),
			"  Send a codebase summary to an LLM for independent quality assessment.")
		fmt.Fprintln(fs.Output(),
			"  Default: dry-run (shows the summary that would be sent).")
		fmt.Fprintln(fs.Output())
		fmt.Fprintln(fs.Output(), "  Without <pattern>: evaluates the current directory.")
		fmt.Fprintln(fs.Output(), "  With <pattern>: evaluates that registered project.")
		fs.PrintDefaults()
	}
	execute := fs.Bool("execute", false, "Actually send to the model (costs tokens).")
	model := fs.String("model", "gemini", "LLM provider (gemini, openai, claude).")
	maxTokens := fs.Int("max-tokens", 2000, "Maximum output tokens.")
	focus := fs.String("focus", "quality",
		"Evaluation focus: quality, architecture, security, completeness, all.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	// Resolve working directory.
	var workDir string
	if rest := fs.Args(); len(rest) > 0 {
		cfg, code := resolveProject(rest[0])
		if code != 0 {
			return code
		}
		workDir = cfg.WorkingDir
	} else {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		workDir = wd
	}

	// Gather codebase context.
	summary, err := gatherCodebaseSummary(workDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	prompt := buildEvalPrompt(summary, *focus)
	tokens := len(prompt) / 4

	if !*execute {
		fmt.Println("polaris eval-codebase: DRY-RUN (add --execute to send)")
		fmt.Println()
		fmt.Printf("Target: %s\n", workDir)
		fmt.Printf("Model:  %s\n", *model)
		fmt.Printf("Focus:  %s\n", *focus)
		fmt.Printf("Estimated input tokens: ~%d\n", tokens)
		fmt.Printf("Estimated cost: ~$%.4f\n", estimateEvalCost(*model, tokens))
		fmt.Println()
		fmt.Println("--- PROMPT PREVIEW (first 2000 chars) ---")
		if len(prompt) > 2000 {
			fmt.Println(prompt[:2000])
			fmt.Printf("\n... (%d more chars)\n", len(prompt)-2000)
		} else {
			fmt.Println(prompt)
		}
		return 0
	}

	// Resolve provider.
	provider, err := llm.Resolve(*model)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if !provider.Available() {
		fmt.Fprintf(os.Stderr, "polaris: %s is not configured (missing API key or binary).\n", *model)
		return 1
	}

	fmt.Printf("polaris eval-codebase: sending to %s (~%d tokens)...\n", *model, tokens)
	response, err := provider.Query(prompt, *maxTokens)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %s query failed: %v\n", *model, err)
		return 1
	}

	fmt.Printf("\n=== %s evaluation ===\n\n", *model)
	fmt.Println(response)
	return 0
}

// gatherCodebaseSummary collects key signals about a codebase.
func gatherCodebaseSummary(dir string) (string, error) {
	var b strings.Builder

	// Project name.
	b.WriteString("Project: " + filepath.Base(dir) + "\n")
	b.WriteString("Path: " + dir + "\n\n")

	// README (first 3000 chars).
	if data, err := os.ReadFile(filepath.Join(dir, "README.md")); err == nil {
		content := string(data)
		if len(content) > 3000 {
			content = content[:3000] + "\n...(truncated)"
		}
		b.WriteString("=== README.md ===\n")
		b.WriteString(content + "\n\n")
	}

	// Agent context + conventions. CLAUDE.md (and AGENTS.md / a project
	// MEMORY.md) carry the standing directives + project-specific guidance
	// claude loads NATIVELY -- feeding them here means a non-claude model
	// (gemini/openai via --model) gets the SAME context instead of a
	// generic summary, so model-switching isn't lossy. First 4000 chars
	// each; missing files are simply skipped.
	for _, name := range []string{"CLAUDE.md", "AGENTS.md", "MEMORY.md"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		content := string(data)
		if len(content) > 4000 {
			content = content[:4000] + "\n...(truncated)"
		}
		b.WriteString("=== " + name + " (project context/conventions) ===\n")
		b.WriteString(content + "\n\n")
	}

	// File tree (top 2 levels).
	tree := runCmd(dir, "find", ".", "-maxdepth", "2", "-type", "f",
		"-not", "-path", "./.git/*", "-not", "-path", "./.build/*",
		"-not", "-path", "./node_modules/*", "-not", "-path", "./.venv*/*")
	if tree != "" {
		lines := strings.Split(tree, "\n")
		if len(lines) > 100 {
			lines = append(lines[:100], fmt.Sprintf("...(%d more files)", len(lines)-100))
		}
		b.WriteString("=== File tree (depth 2) ===\n")
		b.WriteString(strings.Join(lines, "\n") + "\n\n")
	}

	// Language stats.
	stats := runCmd(dir, "find", ".", "-name", "*.go", "-not", "-path", "./.git/*")
	goFiles := len(strings.Split(strings.TrimSpace(stats), "\n"))
	stats = runCmd(dir, "find", ".", "-name", "*.swift", "-not", "-path", "./.git/*")
	swiftFiles := len(strings.Split(strings.TrimSpace(stats), "\n"))
	stats = runCmd(dir, "find", ".", "-name", "*.py", "-not", "-path", "./.git/*")
	pyFiles := len(strings.Split(strings.TrimSpace(stats), "\n"))
	stats = runCmd(dir, "find", ".", "-name", "*.ts", "-o", "-name", "*.tsx", "-not", "-path", "./.git/*")
	tsFiles := len(strings.Split(strings.TrimSpace(stats), "\n"))
	b.WriteString("=== Language breakdown ===\n")
	if goFiles > 1 {
		b.WriteString(fmt.Sprintf("Go: %d files\n", goFiles))
	}
	if swiftFiles > 1 {
		b.WriteString(fmt.Sprintf("Swift: %d files\n", swiftFiles))
	}
	if pyFiles > 1 {
		b.WriteString(fmt.Sprintf("Python: %d files\n", pyFiles))
	}
	if tsFiles > 1 {
		b.WriteString(fmt.Sprintf("TypeScript: %d files\n", tsFiles))
	}
	b.WriteString("\n")

	// Git stats.
	commits := runCmd(dir, "git", "log", "--oneline", "--since=30 days ago")
	commitCount := 0
	if commits != "" {
		commitCount = len(strings.Split(strings.TrimSpace(commits), "\n"))
	}
	b.WriteString(fmt.Sprintf("=== Git (last 30 days): %d commits ===\n", commitCount))
	recent := runCmd(dir, "git", "log", "--oneline", "-10")
	if recent != "" {
		b.WriteString(recent + "\n\n")
	}

	// Test presence.
	testFiles := runCmd(dir, "find", ".", "-name", "*_test.go", "-o", "-name", "*Tests.swift", "-o", "-name", "test_*.py", "-o", "-name", "*.test.ts")
	testCount := 0
	if testFiles != "" {
		testCount = len(strings.Split(strings.TrimSpace(testFiles), "\n"))
	}
	b.WriteString(fmt.Sprintf("=== Tests: %d test files found ===\n\n", testCount))

	// Key config files.
	for _, name := range []string{"go.mod", "package.json", "pyproject.toml", "Makefile", "polaris.toml"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			content := string(data)
			if len(content) > 1000 {
				content = content[:1000] + "\n...(truncated)"
			}
			b.WriteString(fmt.Sprintf("=== %s ===\n%s\n\n", name, content))
		}
	}

	return b.String(), nil
}

func buildEvalPrompt(summary, focus string) string {
	var instruction string
	switch focus {
	case "architecture":
		instruction = "Evaluate the architecture and design of this codebase. Comment on separation of concerns, dependency management, scalability, and modularity. Rate 1-10 and explain."
	case "security":
		instruction = "Evaluate the security posture of this codebase. Look for potential vulnerabilities, credential handling, input validation, and attack surface. Rate 1-10 and explain."
	case "completeness":
		instruction = "Evaluate how complete and production-ready this codebase is. Look for missing features, incomplete implementations, missing tests, and gaps. Rate 1-10 and explain."
	case "all":
		instruction = "Evaluate this codebase across four dimensions: (1) Code quality and style, (2) Architecture and design, (3) Security posture, (4) Completeness and production-readiness. Rate each 1-10 with brief explanation. End with an overall assessment and top 3 recommendations."
	default: // "quality"
		instruction = "Evaluate the code quality of this codebase. Comment on naming, structure, error handling, testing, documentation, and maintainability. Rate 1-10 and explain."
	}

	return fmt.Sprintf(`You are an independent code reviewer evaluating a codebase you have never seen before. Be honest, specific, and constructive. Do not inflate scores.

%s

Here is a summary of the codebase:

%s

Provide your evaluation in a structured format with specific examples from the code where possible.`, instruction, summary)
}

func estimateEvalCost(model string, inputTokens int) float64 {
	switch model {
	case "gemini":
		return float64(inputTokens) * 0.000000075 // $0.075/M input for flash
	case "openai":
		return float64(inputTokens) * 0.0000025 // $2.50/M input for gpt-4o
	default: // claude
		return float64(inputTokens) * 0.000003 // $3/M input for sonnet
	}
}

func runCmd(dir string, name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
