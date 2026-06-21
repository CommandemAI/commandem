package main

// `polaris pull` runs `git pull` across all (or one matched) registered
// projects in parallel. Non-git projects and projects with no remote
// tracking branch are skipped. --dry-run fetches and shows incoming
// commits without merging.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sources"
)

type pullResult struct {
	Project    string `json:"project"`
	WorkingDir string `json:"working_dir"`
	Output     string `json:"output"`
	Error      string `json:"error,omitempty"`
	Skipped    string `json:"skipped,omitempty"`
}

func cmdPull(args []string) int {
	flagSet := flag.NewFlagSet("pull", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris pull [flags] [<pattern>]")
		fmt.Fprintln(flagSet.Output(),
			"  Runs `git pull` across all registered projects (or one matched project).")
		flagSet.PrintDefaults()
	}
	rebase := flagSet.Bool("rebase", false, "Use git pull --rebase.")
	dryRun := flagSet.Bool("dry-run", false, "Fetch and show incoming commits without merging.")
	asJSON := flagSet.Bool("json", false, "Emit machine-readable JSON.")
	tag := flagSet.String("tag", "", "Filter to projects with this tag.")
	group := flagSet.String("group", "", "Filter to projects in this group.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	positional := flagSet.Args()

	// Single-project mode.
	if len(positional) > 0 {
		pattern := strings.Join(positional, " ")
		p, code := resolveProject(pattern)
		if p == nil {
			return code
		}
		if !isGitRepo(p.WorkingDir) {
			fmt.Fprintf(os.Stderr, "polaris: %s is not a git repository.\n", p.Name)
			return 1
		}
		r := executePull(context.Background(), p.Name, p.WorkingDir, *rebase, *dryRun)
		if *asJSON {
			return pullPrintJSON([]pullResult{r})
		}
		pullPrintHuman([]pullResult{r})
		if r.Error != "" {
			return 1
		}
		return 0
	}

	// All-projects mode.
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}
	projects = filterConfigsByGroup(filterConfigsByTag(projects, *tag), *group)
	if len(projects) == 0 {
		fmt.Println("No projects in the polaris registry.")
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var (
		mu      sync.Mutex
		results []pullResult
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, pc := range projects {
		pc := pc
		g.Go(func() error {
			if !isGitRepo(pc.WorkingDir) {
				mu.Lock()
				results = append(results, pullResult{
					Project:    pc.Name,
					WorkingDir: pc.WorkingDir,
					Skipped:    "not a git repository",
				})
				mu.Unlock()
				return nil
			}
			if !hasRemoteTrackingBranch(gctx, pc.WorkingDir) {
				mu.Lock()
				results = append(results, pullResult{
					Project:    pc.Name,
					WorkingDir: pc.WorkingDir,
					Skipped:    "no remote tracking branch",
				})
				mu.Unlock()
				return nil
			}
			r := executePull(gctx, pc.Name, pc.WorkingDir, *rebase, *dryRun)
			mu.Lock()
			results = append(results, r)
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()

	sort.Slice(results, func(i, j int) bool { return results[i].Project < results[j].Project })

	if *asJSON {
		return pullPrintJSON(results)
	}
	pullPrintHuman(results)

	// Exit 1 if any project had an error.
	for _, r := range results {
		if r.Error != "" {
			return 1
		}
	}
	return 0
}

// executePull runs git pull (or fetch + log for dry-run) in workingDir.
func executePull(ctx context.Context, name, workingDir string, rebase, dryRun bool) pullResult {
	r := pullResult{Project: name, WorkingDir: workingDir}

	if dryRun {
		// Fetch first.
		fetchCmd := exec.CommandContext(ctx, "git", "-C", workingDir, "fetch")
		if out, err := fetchCmd.CombinedOutput(); err != nil {
			r.Error = strings.TrimRight(string(out), "\n")
			if r.Error == "" {
				r.Error = err.Error()
			}
			return r
		}
		// Show incoming commits.
		logCmd := exec.CommandContext(ctx, "git", "-C", workingDir,
			"log", "HEAD..@{u}", "--oneline")
		out, err := logCmd.CombinedOutput()
		if err != nil {
			// HEAD..@{u} can fail if upstream is not set; treat as
			// "nothing to show" rather than an error.
			r.Output = "(no upstream or nothing to pull)"
			return r
		}
		text := strings.TrimRight(string(out), "\n")
		if text == "" {
			r.Output = "already up to date"
		} else {
			r.Output = text
		}
		return r
	}

	pullArgs := []string{"-C", workingDir, "pull"}
	if rebase {
		pullArgs = append(pullArgs, "--rebase")
	}
	cmd := exec.CommandContext(ctx, "git", pullArgs...)
	out, err := cmd.CombinedOutput()
	text := strings.TrimRight(string(out), "\n")
	if err != nil {
		r.Error = text
		if r.Error == "" {
			r.Error = err.Error()
		}
		return r
	}
	r.Output = text
	return r
}

// hasRemoteTrackingBranch checks whether the current branch tracks a
// remote. Returns false if there is no remote or the command fails.
func hasRemoteTrackingBranch(ctx context.Context, workingDir string) bool {
	cmd := exec.CommandContext(ctx, "git", "-C", workingDir,
		"rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	return cmd.Run() == nil
}

func pullPrintJSON(results []pullResult) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"projects": results}); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: encode json: %v\n", err)
		return 1
	}
	return 0
}

func pullPrintHuman(results []pullResult) {
	succeeded, failed, skippedCount := 0, 0, 0
	for _, r := range results {
		if r.Skipped != "" {
			skippedCount++
			continue
		}
		fmt.Printf("=== %s ===\n", r.Project)
		if r.Error != "" {
			fmt.Printf("  ERROR: %s\n", r.Error)
			failed++
		} else {
			fmt.Printf("  %s\n", r.Output)
			succeeded++
		}
		fmt.Println()
	}
	parts := []string{fmt.Sprintf("%d succeeded", succeeded)}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	if skippedCount > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", skippedCount))
	}
	fmt.Printf("Pull: %s.\n", strings.Join(parts, ", "))
}
