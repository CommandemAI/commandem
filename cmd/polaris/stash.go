package main

// `polaris stash` shows git stashes across all registered projects.
// Parallel fan-out (errgroup limit 8) runs `git stash list` per repo;
// projects with no stashes are omitted from output.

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

type stashEntry struct {
	Ref  string `json:"ref"`
	Desc string `json:"desc"`
	Age  string `json:"age"`
}

type stashResult struct {
	Project    string       `json:"project"`
	WorkingDir string       `json:"working_dir"`
	Stashes    []stashEntry `json:"stashes"`
}

func cmdStash(args []string) int {
	flagSet := flag.NewFlagSet("stash", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris stash [flags] [<pattern>]")
		fmt.Fprintln(flagSet.Output(),
			"  Lists git stashes across all registered projects (or one).")
		flagSet.PrintDefaults()
	}
	asJSON := flagSet.Bool("json", false, "Emit machine-readable JSON.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := flagSet.Args()

	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}

	// Single-project mode.
	if len(positional) > 0 {
		pattern := positional[0]
		p, code := resolveProject(pattern)
		if p == nil {
			return code
		}
		entries := gitStashList(p.WorkingDir)
		result := stashResult{
			Project:    p.Name,
			WorkingDir: p.WorkingDir,
			Stashes:    entries,
		}
		if *asJSON {
			return stashJSON([]stashResult{result})
		}
		if len(entries) == 0 {
			fmt.Printf("No stashes for %s.\n", p.Name)
			return 0
		}
		printStashResult(result)
		fmt.Printf("\n%d stash(es) in %s.\n", len(entries), p.Name)
		return 0
	}

	// All-projects mode: parallel fan-out.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		mu      sync.Mutex
		results []stashResult
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, pc := range projects {
		pc := pc
		g.Go(func() error {
			_ = gctx // context available if needed
			if !isGitRepo(pc.WorkingDir) {
				return nil
			}
			entries := gitStashList(pc.WorkingDir)
			if len(entries) > 0 {
				mu.Lock()
				results = append(results, stashResult{
					Project:    pc.Name,
					WorkingDir: pc.WorkingDir,
					Stashes:    entries,
				})
				mu.Unlock()
			}
			return nil
		})
	}
	_ = g.Wait()

	sort.Slice(results, func(i, j int) bool { return results[i].Project < results[j].Project })

	if *asJSON {
		return stashJSON(results)
	}

	if len(results) == 0 {
		fmt.Printf("No stashes across %d project(s).\n", len(projects))
		return 0
	}

	totalStashes := 0
	for _, r := range results {
		totalStashes += len(r.Stashes)
		printStashResult(r)
		fmt.Println()
	}
	fmt.Printf("%d stash(es) across %d project(s).\n", totalStashes, len(results))
	return 0
}

func printStashResult(r stashResult) {
	fmt.Println(r.Project)
	for _, s := range r.Stashes {
		fmt.Printf("  %-12s %s  (%s)\n", s.Ref, s.Desc, s.Age)
	}
}

func stashJSON(results []stashResult) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"stashes": results}); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: encode json: %v\n", err)
		return 1
	}
	return 0
}

// gitStashList runs `git stash list` with a custom format and parses
// the output into stashEntry values.
func gitStashList(workingDir string) []stashEntry {
	cmd := exec.Command("git", "-C", workingDir,
		"stash", "list", "--format=%gd||%gs||%cr")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseStashLines(string(out))
}

// parseStashLines splits "ref||desc||age" lines into stashEntry values.
// Exported-via-test so the parsing contract is unit-testable without a
// real git repo.
func parseStashLines(output string) []stashEntry {
	var entries []stashEntry
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "||", 3)
		if len(parts) < 3 {
			continue
		}
		entries = append(entries, stashEntry{
			Ref:  strings.TrimSpace(parts[0]),
			Desc: strings.TrimSpace(parts[1]),
			Age:  strings.TrimSpace(parts[2]),
		})
	}
	return entries
}
