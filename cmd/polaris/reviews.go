package main

// `polaris reviews` shows GitHub PRs awaiting your review across all
// registered projects (or one matched project). For each project with
// a working_dir that is a git repo with a GitHub remote, runs
// `gh pr list --search "review-requested:@me"` and
// `gh pr list --search "assignee:@me"` in parallel (errgroup, limit 8),
// deduplicates by repo+number, and displays grouped by project.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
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

type reviewPR struct {
	Project     string `json:"project"`
	WorkingDir  string `json:"working_dir"`
	Number      int    `json:"number"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Author      string `json:"author"`
	CreatedAt   string `json:"created_at"`
	Age         string `json:"age"`
	HeadRefName string `json:"head_ref_name"`
	BaseRefName string `json:"base_ref_name"`
}

// reviewPRKey is a deduplication key: repo working_dir + PR number.
type reviewPRKey struct {
	dir    string
	number int
}

func cmdReviews(args []string) int {
	flagSet := flag.NewFlagSet("reviews", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris reviews [flags] [<pattern>]")
		fmt.Fprintln(flagSet.Output(),
			"  Shows GitHub PRs awaiting your review across all registered projects.")
		fmt.Fprintln(flagSet.Output(),
			"  With <pattern>, shows only PRs for the matched project.")
		flagSet.PrintDefaults()
	}
	asJSON := flagSet.Bool("json", false, "Emit machine-readable JSON.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if _, err := exec.LookPath("gh"); err != nil {
		fmt.Fprintln(os.Stderr,
			"polaris: `gh` (GitHub CLI) is not on PATH. Install it: https://cli.github.com/")
		return 1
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
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		prs := fetchReviewPRs(ctx, p.Name, p.WorkingDir)
		if *asJSON {
			return reviewsPrintJSON(prs)
		}
		reviewsPrintHuman(prs)
		return 0
	}

	// All-projects mode.
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}
	if len(projects) == 0 {
		fmt.Println("No projects in the polaris registry.")
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		mu  sync.Mutex
		prs []reviewPR
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for _, pc := range projects {
		pc := pc
		g.Go(func() error {
			if !isGitRepo(pc.WorkingDir) {
				return nil
			}
			found := fetchReviewPRs(gctx, pc.Name, pc.WorkingDir)
			if len(found) > 0 {
				mu.Lock()
				prs = append(prs, found...)
				mu.Unlock()
			}
			return nil
		})
	}
	_ = g.Wait()

	if *asJSON {
		return reviewsPrintJSON(prs)
	}
	reviewsPrintHuman(prs)
	return 0
}

// ghPRRow is the JSON shape returned by `gh pr list --json ...`.
type ghPRRow struct {
	Number      int                    `json:"number"`
	Title       string                 `json:"title"`
	URL         string                 `json:"url"`
	Author      struct{ Login string } `json:"author"`
	CreatedAt   string                 `json:"createdAt"`
	HeadRefName string                 `json:"headRefName"`
	BaseRefName string                 `json:"baseRefName"`
}

// fetchReviewPRs runs two `gh pr list --search` queries (review-requested
// and assignee) against a single project, deduplicates by number, and
// returns the merged set.
func fetchReviewPRs(ctx context.Context, name, workingDir string) []reviewPR {
	searches := []string{
		"review-requested:@me",
		"assignee:@me",
	}
	fields := "number,title,url,author,createdAt,headRefName,baseRefName"

	seen := make(map[int]struct{})
	var prs []reviewPR

	for _, search := range searches {
		cmd := exec.CommandContext(ctx, "gh", "pr", "list",
			"--search", search,
			"--json", fields,
			"--limit", "50")
		cmd.Dir = workingDir
		out, err := cmd.Output()
		if err != nil {
			continue // not a GitHub repo, auth issue, etc.
		}
		var rows []ghPRRow
		if json.Unmarshal(out, &rows) != nil {
			continue
		}
		now := time.Now()
		for _, r := range rows {
			if _, dup := seen[r.Number]; dup {
				continue
			}
			seen[r.Number] = struct{}{}
			prs = append(prs, reviewPR{
				Project:     name,
				WorkingDir:  workingDir,
				Number:      r.Number,
				Title:       r.Title,
				URL:         r.URL,
				Author:      r.Author.Login,
				CreatedAt:   r.CreatedAt,
				Age:         humanAge(r.CreatedAt, now),
				HeadRefName: r.HeadRefName,
				BaseRefName: r.BaseRefName,
			})
		}
	}

	sort.Slice(prs, func(i, j int) bool { return prs[i].Number > prs[j].Number })
	return prs
}

// deduplicateReviewPRs removes duplicate PRs (same working_dir + number)
// from an unsorted slice, keeping the first occurrence.
func deduplicateReviewPRs(prs []reviewPR) []reviewPR {
	seen := make(map[reviewPRKey]struct{}, len(prs))
	out := make([]reviewPR, 0, len(prs))
	for _, pr := range prs {
		k := reviewPRKey{dir: pr.WorkingDir, number: pr.Number}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, pr)
	}
	return out
}

// humanAge returns a short relative time string like "2d ago" or "3h ago".
func humanAge(iso string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	d := now.Sub(t)
	if d < 0 {
		return "just now"
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(math.Round(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(math.Round(d.Hours())))
	default:
		days := int(math.Round(d.Hours() / 24))
		return fmt.Sprintf("%dd ago", days)
	}
}

func reviewsPrintJSON(prs []reviewPR) int {
	prs = deduplicateReviewPRs(prs)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{
		"reviews": prs,
		"total":   len(prs),
	}); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: encode json: %v\n", err)
		return 1
	}
	return 0
}

func reviewsPrintHuman(prs []reviewPR) {
	prs = deduplicateReviewPRs(prs)
	if len(prs) == 0 {
		fmt.Println("No PRs awaiting your review.")
		return
	}

	// Group by project, preserving per-group sort (newest first).
	sort.SliceStable(prs, func(i, j int) bool {
		return prs[i].Project < prs[j].Project
	})

	projectCount := 0
	lastProject := ""
	for _, pr := range prs {
		if pr.Project != lastProject {
			if lastProject != "" {
				fmt.Println()
			}
			fmt.Println(pr.Project)
			lastProject = pr.Project
			projectCount++
		}
		age := pr.Age
		if age != "" {
			age = ", " + age
		}
		fmt.Printf("  #%-5d %s  (%s%s)  %s <- %s\n",
			pr.Number, pr.Title, pr.Author, age,
			pr.BaseRefName, pr.HeadRefName)
	}

	fmt.Printf("\n%d PR(s) awaiting review across %d project(s).\n",
		len(prs), projectCount)
}
