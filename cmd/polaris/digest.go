package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/checks"
	"github.com/example-org/private-repo/internal/registry"
)

// digestProject is the per-project summary for the digest report.
type digestProject struct {
	Name          string  `json:"name"`
	Commits       int     `json:"commits"`
	LatestMessage string  `json:"latest_message,omitempty"`
	FilesChanged  int     `json:"files_changed"`
	Insertions    int     `json:"insertions"`
	Deletions     int     `json:"deletions"`
	Branch        string  `json:"branch,omitempty"`
	EstimatedH    float64 `json:"estimated_hours"`
	AttentionHits int     `json:"attention_hits"`
}

type digestReport struct {
	Period    string          `json:"period"`
	Since     time.Time       `json:"since"`
	Until     time.Time       `json:"until"`
	Projects  []digestProject `json:"projects"`
	IdleCount int             `json:"idle_count"`
}

// gitDigest collects commit count, latest message, and diffstat for a
// project's working dir within the given period.
func gitDigest(dir string, since time.Time) (commits int, latestMsg string, filesChanged, ins, del int) {
	sinceStr := since.Format(time.RFC3339)

	// Commit count.
	countOut := gitOut(dir, "rev-list", "--count", "--since="+sinceStr, "HEAD")
	if countOut != "" {
		fmt.Sscanf(countOut, "%d", &commits)
	}

	// Latest commit message.
	if commits > 0 {
		latestMsg = gitOut(dir, "log", "-1", "--since="+sinceStr, "--format=%s")
	}

	// Diffstat: files changed, insertions, deletions.
	statOut := gitOut(dir, "log", "--since="+sinceStr, "--pretty=tformat:", "--shortstat")
	if statOut != "" {
		filesChanged, ins, del = parseDiffstat(statOut)
	}

	return
}

// parseDiffstat sums the --shortstat lines from git log output. Each
// non-empty line looks like:
//
//	3 files changed, 45 insertions(+), 12 deletions(-)
//
// Pure function for testability.
func parseDiffstat(raw string) (files, ins, del int) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f, i, d := parseDiffstatLine(line)
		files += f
		ins += i
		del += d
	}
	return
}

// parseDiffstatLine parses one --shortstat summary line.
func parseDiffstatLine(line string) (files, ins, del int) {
	// "3 files changed, 45 insertions(+), 12 deletions(-)"
	// Not all parts are always present (e.g. no deletions).
	parts := strings.Split(line, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		switch {
		case strings.Contains(p, "file"):
			fmt.Sscanf(p, "%d", &files)
		case strings.Contains(p, "insertion"):
			fmt.Sscanf(p, "%d", &ins)
		case strings.Contains(p, "deletion"):
			fmt.Sscanf(p, "%d", &del)
		}
	}
	return
}

// gitCurrentBranch returns the current branch name for a repo.
func gitCurrentBranch(dir string) string {
	return gitOut(dir, "rev-parse", "--abbrev-ref", "HEAD")
}

// countAttentionHits scans history.jsonl for events matching the given
// project name within the period. Returns the count, or 0 if history
// is unavailable. Best-effort (never errors).
func countAttentionHits(projectName string, since time.Time) int {
	history, err := checks.OpenHistory()
	if err != nil {
		return 0
	}
	entries, err := history.Tail(0) // 0 = all
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if e.Project == projectName && !e.TS.Before(since) {
			count++
		}
	}
	return count
}

func cmdDigest(args []string) int {
	fs := flag.NewFlagSet("digest", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris digest [--period <duration>] [--json]")
		fmt.Fprintln(fs.Output(),
			"  Weekly work summary across all registered projects.")
		fmt.Fprintln(fs.Output(),
			"  Default period: 7d. Accepts Nd shorthand or Go durations (168h).")
		fs.PrintDefaults()
	}
	period := fs.String("period", "7d", "Lookback period (e.g. 7d, 30d, 168h).")
	jsonOut := fs.Bool("json", false, "Emit machine-readable JSON.")
	tag := fs.String("tag", "", "Filter to projects with this tag.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(fs.Args()) > 0 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris digest` takes no positional arguments.")
		return 2
	}

	since, err := parsePeriod(*period)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	configs = filterConfigsByTag(configs, *tag)

	now := time.Now()
	rep := digestReport{
		Period: *period,
		Since:  since,
		Until:  now,
	}

	for _, c := range configs {
		commits, latestMsg, filesChanged, ins, del := gitDigest(c.WorkingDir, since)

		// Time estimate reuses the same clustering as `polaris time`.
		stamps := gitCommitTimestamps(c.WorkingDir, since)
		sessions := clusterSessions(stamps)
		hours := totalDuration(sessions).Hours()

		branch := gitCurrentBranch(c.WorkingDir)
		attnHits := countAttentionHits(c.Name, since)

		dp := digestProject{
			Name:          c.Name,
			Commits:       commits,
			LatestMessage: latestMsg,
			FilesChanged:  filesChanged,
			Insertions:    ins,
			Deletions:     del,
			Branch:        branch,
			EstimatedH:    hours,
			AttentionHits: attnHits,
		}
		rep.Projects = append(rep.Projects, dp)
	}

	// Active projects first (by commits descending), idle at the end.
	sort.Slice(rep.Projects, func(i, j int) bool {
		return rep.Projects[i].Commits > rep.Projects[j].Commits
	})

	idle := 0
	for _, p := range rep.Projects {
		if p.Commits == 0 {
			idle++
		}
	}
	rep.IdleCount = idle

	if *jsonOut {
		return emitJSON(rep)
	}

	sinceStr := since.Format("Jan 2")
	nowStr := now.Format("Jan 2, 2006")
	fmt.Printf("Polaris Digest: %s - %s\n\n", sinceStr, nowStr)

	for _, p := range rep.Projects {
		if p.Commits == 0 {
			continue
		}
		fmt.Printf("%s (%d commits, ~%.1fh estimated)\n", p.Name, p.Commits, p.EstimatedH)
		if p.LatestMessage != "" {
			fmt.Printf("  Latest: %s\n", p.LatestMessage)
		}
		if p.FilesChanged > 0 {
			fmt.Printf("  Files: %d changed (+%d, -%d)\n",
				p.FilesChanged, p.Insertions, p.Deletions)
		}
		if p.Branch != "" {
			fmt.Printf("  Branch: %s\n", p.Branch)
		}
		if p.AttentionHits > 0 {
			fmt.Printf("  Attention events: %d\n", p.AttentionHits)
		}
		fmt.Println()
	}
	if idle > 0 {
		fmt.Printf("%d project(s) idle (no commits in period)\n", idle)
	}
	return 0
}
