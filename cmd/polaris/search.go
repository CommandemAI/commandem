package main

// `polaris search "<query>"` greps every registered project in
// parallel. Uses `git grep` per project, which is fast and respects
// .gitignore + .git/info/exclude (untracked files are intentionally
// not searched -- the same posture VS Code's "Find in workspace"
// defaults to). Non-git projects are skipped, with a count surfaced
// so the user knows their non-git directory wasn't searched.
//
// Output: a per-project listing with file:line:text matches, or
// --json for a flat machine-readable structure. Bounded
// per-project so a stray match-everything query (e.g. searching
// for `the`) can't flood the terminal.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sources"
)

type searchMatch struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type searchResult struct {
	Project    string        `json:"project"`
	WorkingDir string        `json:"working_dir"`
	Matches    []searchMatch `json:"matches"`
	Truncated  bool          `json:"truncated,omitempty"`
}

func cmdSearch(args []string) int {
	flagSet := flag.NewFlagSet("search", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris search [flags] <query>")
		fmt.Fprintln(flagSet.Output(),
			"  Runs `git grep` in parallel across every registered project's working_dir.")
		fmt.Fprintln(flagSet.Output(),
			"  Untracked files are NOT searched (git grep respects .gitignore).")
		flagSet.PrintDefaults()
	}
	asJSON := flagSet.Bool("json", false, "Emit machine-readable JSON.")
	ext := flagSet.String("ext", "",
		"Restrict to files with this extension (e.g. .go, .swift, .md).")
	maxPerProject := flagSet.Int("max", 50,
		"Maximum matches per project (0 = unlimited).")
	ignoreCase := flagSet.Bool("i", false, "Case-insensitive match.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := flagSet.Args()
	if len(positional) == 0 {
		fmt.Fprintln(os.Stderr,
			"polaris: usage: polaris search [flags] <query>")
		return 2
	}
	query := strings.Join(positional, " ")

	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		mu      sync.Mutex
		results []searchResult
		skipped []string
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit) // parallelism cap (matches the rest of the source fan-out)
	for _, p := range projects {
		p := p
		g.Go(func() error {
			if !isGitRepo(p.WorkingDir) {
				mu.Lock()
				skipped = append(skipped, p.Name)
				mu.Unlock()
				return nil
			}
			matches, trunc := gitGrep(gctx, p.WorkingDir, query, *ext,
				*maxPerProject, *ignoreCase)
			if len(matches) > 0 {
				mu.Lock()
				results = append(results, searchResult{
					Project: p.Name, WorkingDir: p.WorkingDir,
					Matches: matches, Truncated: trunc,
				})
				mu.Unlock()
			}
			return nil
		})
	}
	_ = g.Wait() // individual goroutines never return non-nil

	sort.Slice(results, func(i, j int) bool { return results[i].Project < results[j].Project })
	sort.Strings(skipped)

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{
			"query":           query,
			"results":         results,
			"skipped_non_git": skipped,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: encode json: %v\n", err)
			return 1
		}
		return 0
	}

	if len(results) == 0 {
		fmt.Printf("No matches for %q across %d project(s).\n",
			query, len(projects))
		if len(skipped) > 0 {
			fmt.Printf("(skipped %d non-git: %s)\n",
				len(skipped), strings.Join(skipped, ", "))
		}
		return 0
	}

	totalMatches := 0
	for _, r := range results {
		totalMatches += len(r.Matches)
		fmt.Printf("=== %s (%s) ===\n", r.Project, r.WorkingDir)
		for _, m := range r.Matches {
			fmt.Printf("  %s:%d: %s\n", m.File, m.Line, m.Text)
		}
		if r.Truncated {
			fmt.Printf("  ... (truncated at --max=%d; pass --max=0 for all)\n",
				*maxPerProject)
		}
		fmt.Println()
	}
	fmt.Printf("%d match(es) across %d project(s).\n",
		totalMatches, len(results))
	if len(skipped) > 0 {
		fmt.Printf("Skipped non-git: %s.\n", strings.Join(skipped, ", "))
	}
	return 0
}

// gitGrep runs git grep in workingDir and parses its
// `path:line:text` output. ext (e.g. ".go") narrows via git grep's
// pathspec syntax. maxPer caps results (0 = unlimited). Returns the
// parsed matches and whether truncation kicked in.
func gitGrep(ctx context.Context, workingDir, query, ext string,
	maxPer int, ignoreCase bool) ([]searchMatch, bool) {
	args := []string{"-C", workingDir, "grep", "--line-number"}
	if ignoreCase {
		args = append(args, "--ignore-case")
	}
	args = append(args, "-e", query, "--")
	if ext != "" {
		args = append(args, "*"+ext)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	out, err := cmd.Output()
	if err != nil {
		// git grep exits 1 when there are zero matches -- that's
		// not an error, just no results. Anything else (exec
		// failure, bad query, etc.) silently skips: the search
		// shouldn't fail loudly because one repo is broken.
		return nil, false
	}
	var matches []searchMatch
	truncated := false
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		// Parse "path:line:text". Path can contain colons (rare on
		// macOS), so SplitN(3) keeps the rest as text.
		parts := strings.SplitN(line, ":", 3)
		if len(parts) < 3 {
			continue
		}
		var lineNo int
		_, _ = fmt.Sscanf(parts[1], "%d", &lineNo) // lineNo stays 0 on parse failure
		matches = append(matches, searchMatch{
			File: parts[0], Line: lineNo, Text: parts[2],
		})
		if maxPer > 0 && len(matches) >= maxPer {
			truncated = true
			break
		}
	}
	return matches, truncated
}

func isGitRepo(dir string) bool {
	if dir == "" {
		return false
	}
	gp := filepath.Join(dir, ".git")
	st, err := os.Stat(gp)
	if err != nil {
		return false
	}
	return st.Mode().IsRegular() || st.IsDir()
}
