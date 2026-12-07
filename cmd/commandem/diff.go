package main

// `commandem diff` shows uncommitted changes across all registered
// projects (or one matched project) in a single view. Uses `git diff`
// and `git diff --cached` per project, run in parallel via errgroup.
// Non-git projects are skipped with a count surfaced.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sources"
)

type diffResult struct {
	Project    string `json:"project"`
	WorkingDir string `json:"working_dir"`
	Unstaged   string `json:"unstaged"`
	Staged     string `json:"staged"`
	Dirty      bool   `json:"dirty"`
	// Err records a real git failure so it can't masquerade as a clean tree.
	Err string `json:"error,omitempty"`
}

func cmdDiff(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	statOnly, _ := cmd.Flags().GetBool("stat")
	showAll, _ := cmd.Flags().GetBool("all")
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")
	branch, _ := cmd.Flags().GetString("branch")

	if branch != "" {
		if len(args) == 0 {
			fmt.Fprintln(os.Stderr, "commandem: diff --branch needs a project: commandem diff <pattern> --branch <ref>")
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
		return cmdDiffBranch(p.Name, p.WorkingDir, branch, asJSON)
	}

	// Single-project mode: resolve pattern and show that project only.
	if len(args) > 0 {
		pattern := strings.Join(args, " ")
		p, code := resolveProject(pattern)
		if p == nil {
			return code
		}
		if !isGitRepo(p.WorkingDir) {
			fmt.Fprintf(os.Stderr, "commandem: %s is not a git repository.\n", p.Name)
			return 1
		}
		r := collectDiff(context.Background(), p.Name, p.WorkingDir, statOnly)
		if asJSON {
			return diffPrintJSON([]diffResult{r}, nil)
		}
		diffPrintHuman([]diffResult{r}, nil, showAll)
		return 0
	}

	// All-projects mode.
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	projects = filterConfigsByGroup(filterConfigsByTag(projects, tag), group)
	if len(projects) == 0 {
		fmt.Println("No projects in the commandem registry.")
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		mu      sync.Mutex
		results []diffResult
		skipped []string
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, pc := range projects {
		pc := pc
		g.Go(func() error {
			if !isGitRepo(pc.WorkingDir) {
				mu.Lock()
				skipped = append(skipped, pc.Name)
				mu.Unlock()
				return nil
			}
			r := collectDiff(gctx, pc.Name, pc.WorkingDir, statOnly)
			mu.Lock()
			results = append(results, r)
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()

	sort.Slice(results, func(i, j int) bool { return results[i].Project < results[j].Project })
	sort.Strings(skipped)

	if asJSON {
		return diffPrintJSON(results, skipped)
	}
	diffPrintHuman(results, skipped, showAll)
	return 0
}

// collectDiff runs git diff (unstaged) and git diff --cached (staged)
// in the given working dir. When statOnly is true, appends --stat to
// both commands for a compact summary.
func collectDiff(ctx context.Context, name, workingDir string, statOnly bool) diffResult {
	r := diffResult{Project: name, WorkingDir: workingDir}

	// Unstaged changes.
	uArgs := []string{"-C", workingDir, "diff"}
	if statOnly {
		uArgs = append(uArgs, "--stat")
	}
	if out, err := gitro.Apply(exec.CommandContext(ctx, "git", uArgs...)).Output(); err == nil {
		r.Unstaged = strings.TrimRight(string(out), "\n")
	} else {
		r.Err = err.Error()
	}

	// Staged changes.
	sArgs := []string{"-C", workingDir, "diff", "--cached"}
	if statOnly {
		sArgs = append(sArgs, "--stat")
	}
	if out, err := gitro.Apply(exec.CommandContext(ctx, "git", sArgs...)).Output(); err == nil {
		r.Staged = strings.TrimRight(string(out), "\n")
	} else if r.Err == "" {
		r.Err = err.Error()
	}

	r.Dirty = r.Unstaged != "" || r.Staged != ""
	// Mask likely secrets in the diff content (an added .env line, a pasted
	// key) before it's printed or JSON-emitted. Dirty is computed above from
	// the raw text so redaction never changes clean/dirty. COMMANDEM_NO_REDACT=1
	// opts out.
	r.Unstaged = secrets.Apply(r.Unstaged)
	r.Staged = secrets.Apply(r.Staged)
	// A git failure must not masquerade as a clean tree.
	if r.Err != "" {
		fmt.Fprintf(os.Stderr, "commandem: warning: git diff failed in %s: %s\n", workingDir, r.Err)
	}
	return r
}

func diffPrintJSON(results []diffResult, skipped []string) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	payload := map[string]any{"projects": results}
	if len(skipped) > 0 {
		payload["skipped_non_git"] = skipped
	}
	if err := enc.Encode(payload); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
		return 1
	}
	return 0
}

func diffPrintHuman(results []diffResult, skipped []string, showAll bool) {
	dirty := 0
	for _, r := range results {
		if !r.Dirty && !showAll {
			continue
		}
		if !r.Dirty {
			fmt.Printf("=== %s === (clean)\n\n", r.Project)
			continue
		}
		dirty++
		fmt.Printf("=== %s (%s) ===\n", r.Project, r.WorkingDir)
		if r.Unstaged != "" {
			fmt.Println("[unstaged]")
			fmt.Println(r.Unstaged)
		}
		if r.Staged != "" {
			fmt.Println("[staged]")
			fmt.Println(r.Staged)
		}
		fmt.Println()
	}
	if dirty == 0 {
		fmt.Printf("All %d project(s) are clean.\n", len(results))
	} else {
		fmt.Printf("%d of %d project(s) have uncommitted changes.\n", dirty, len(results))
	}
	if len(skipped) > 0 {
		fmt.Printf("Skipped non-git: %s.\n", strings.Join(skipped, ", "))
	}
}
