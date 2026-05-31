package main

// `polaris bisect` automates git bisect run with polaris project
// integration. Resolves the target project via the registry, runs
// `git bisect start <bad> <good>` then `git bisect run <test-command>`
// in its working_dir, and prints the first bad commit.

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

func cmdBisect(args []string) int {
	fs := flag.NewFlagSet("bisect", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(),
			"Usage: polaris bisect <project> --good <sha> --bad <sha> --test <cmd>")
		fmt.Fprintln(fs.Output(),
			"       polaris bisect --status <project>")
		fmt.Fprintln(fs.Output(),
			"       polaris bisect --reset <project>")
		fmt.Fprintln(fs.Output(),
			"  Automated git bisect run for a registered project.")
		fs.PrintDefaults()
	}
	good := fs.String("good", "", "Known-good commit (SHA or tag).")
	bad := fs.String("bad", "", "Known-bad commit (SHA or tag, often HEAD).")
	test := fs.String("test", "", "Test command to run at each bisect step (via sh -c).")
	status := fs.Bool("status", false, "Show bisect state (git bisect log) if in progress.")
	reset := fs.Bool("reset", false, "Abort a bisect in progress (git bisect reset).")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	positional := fs.Args()
	if len(positional) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: bisect requires a project pattern.")
		fs.Usage()
		return 2
	}
	pattern := strings.Join(positional, " ")

	p, code := resolveProject(pattern)
	if p == nil {
		return code
	}

	if !isGitRepo(p.WorkingDir) {
		fmt.Fprintf(os.Stderr, "polaris: %s is not a git repository.\n", p.Name)
		return 1
	}

	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// --status: show bisect log.
	if *status {
		return bisectStatus(ctx, p.WorkingDir, p.Name)
	}

	// --reset: abort bisect.
	if *reset {
		return bisectReset(ctx, p.WorkingDir, p.Name)
	}

	// Normal bisect: validate required flags.
	if *good == "" || *bad == "" {
		fmt.Fprintln(os.Stderr,
			"polaris: --good and --bad are required for bisect.")
		return 2
	}
	if *test == "" {
		fmt.Fprintln(os.Stderr,
			"polaris: --test is required (the command to validate each commit).")
		return 2
	}

	// Check if a bisect is already in progress.
	if bisectInProgress(p.WorkingDir) {
		fmt.Fprintf(os.Stderr,
			"polaris: a bisect is already in progress in %s. "+
				"Use --reset to abort it first.\n", p.Name)
		return 1
	}

	return bisectRun(ctx, p.WorkingDir, p.Name, *good, *bad, *test)
}

// bisectInProgress returns true if .git/BISECT_START exists.
func bisectInProgress(workingDir string) bool {
	// git bisect creates .git/BISECT_START when a session is active.
	cmd := exec.Command("git", "-C", workingDir, "bisect", "log")
	if err := cmd.Run(); err != nil {
		return false
	}
	return true
}

// bisectStatus runs `git bisect log` and prints the output.
func bisectStatus(ctx context.Context, workingDir, name string) int {
	cmd := exec.CommandContext(ctx, "git", "-C", workingDir, "bisect", "log")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = "no bisect in progress"
		}
		fmt.Fprintf(os.Stderr, "polaris: %s: %s\n", name, msg)
		return 1
	}
	fmt.Printf("polaris: bisect status for %s\n\n", name)
	fmt.Print(stdout.String())
	return 0
}

// bisectReset runs `git bisect reset`.
func bisectReset(ctx context.Context, workingDir, name string) int {
	cmd := exec.CommandContext(ctx, "git", "-C", workingDir, "bisect", "reset")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		fmt.Fprintf(os.Stderr, "polaris: %s: reset failed: %s\n", name, msg)
		return 1
	}
	fmt.Printf("polaris: bisect reset for %s (returned to original HEAD).\n", name)
	return 0
}

// bisectRun executes the full bisect start + run cycle.
func bisectRun(ctx context.Context, workingDir, name, good, bad, test string) int {
	// Count commits in the range for display.
	countCmd := exec.CommandContext(ctx, "git", "-C", workingDir,
		"rev-list", "--count", good+".."+bad)
	countOut, _ := countCmd.Output()
	commitCount := strings.TrimSpace(string(countOut))
	if commitCount == "" {
		commitCount = "?"
	}

	fmt.Printf("polaris: bisecting %s (%s)\n", name, test)
	fmt.Printf("polaris: good=%s, bad=%s (%s commits to test)\n", good, bad, commitCount)

	// Start bisect.
	startCmd := exec.CommandContext(ctx, "git", "-C", workingDir,
		"bisect", "start", bad, good)
	var startErr bytes.Buffer
	startCmd.Stderr = &startErr
	if err := startCmd.Run(); err != nil {
		msg := strings.TrimSpace(startErr.String())
		if msg == "" {
			msg = err.Error()
		}
		fmt.Fprintf(os.Stderr, "polaris: bisect start failed: %s\n", msg)
		return 1
	}

	// Run bisect with the test command.
	runCmd := exec.CommandContext(ctx, "git", "-C", workingDir,
		"bisect", "run", "sh", "-c", test)
	var runOut, runErr bytes.Buffer
	runCmd.Stdout = &runOut
	runCmd.Stderr = &runErr
	runExitErr := runCmd.Run()

	output := runOut.String()

	// Parse the result to find the first bad commit.
	result := parseBisectResult(output)
	if result != "" {
		fmt.Printf("polaris: %s\n", result)
	} else if runExitErr != nil {
		msg := strings.TrimSpace(runErr.String())
		if msg != "" {
			fmt.Fprintf(os.Stderr, "polaris: bisect run error: %s\n", msg)
		} else {
			fmt.Fprintf(os.Stderr, "polaris: bisect run failed: %v\n", runExitErr)
		}
		// Reset to clean state after failure.
		exec.CommandContext(ctx, "git", "-C", workingDir, "bisect", "reset").Run()
		return 1
	} else {
		fmt.Print(output)
	}

	// Reset after successful bisect.
	exec.CommandContext(ctx, "git", "-C", workingDir, "bisect", "reset").Run()
	return 0
}

// parseBisectResult extracts the "first bad commit" line from git bisect output.
func parseBisectResult(output string) string {
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "is the first bad commit") {
			return "first bad commit: " + strings.TrimSpace(line)
		}
	}
	return ""
}
