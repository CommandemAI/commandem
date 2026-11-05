package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// workSession is a cluster of git commits close enough in time to
// represent a contiguous work period. Pure data; the clustering logic
// is a testable pure function (clusterSessions).
type workSession struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Commits int       `json:"commits"`
}

// Duration returns the session length. Single-commit sessions get a
// 15-minute floor so they don't vanish from the totals.
func (s workSession) Duration() time.Duration {
	d := s.End.Sub(s.Start)
	if d < 15*time.Minute {
		return 15 * time.Minute
	}
	return d
}

// sessionGap is the maximum gap between consecutive commits that still
// counts as the same work session. 30 minutes is generous enough to
// cover compile/test/think cycles without merging unrelated sessions.
const sessionGap = 30 * time.Minute

// clusterSessions groups sorted (oldest-first) timestamps into work
// sessions. Commits within sessionGap of the previous one extend the
// current session; a larger gap starts a new one.
func clusterSessions(stamps []time.Time) []workSession {
	if len(stamps) == 0 {
		return nil
	}
	var sessions []workSession
	cur := workSession{Start: stamps[0], End: stamps[0], Commits: 1}
	for i := 1; i < len(stamps); i++ {
		if stamps[i].Sub(cur.End) <= sessionGap {
			cur.End = stamps[i]
			cur.Commits++
		} else {
			sessions = append(sessions, cur)
			cur = workSession{Start: stamps[i], End: stamps[i], Commits: 1}
		}
	}
	sessions = append(sessions, cur)
	return sessions
}

// totalDuration sums session durations (each with the 15-min floor).
func totalDuration(sessions []workSession) time.Duration {
	var d time.Duration
	for _, s := range sessions {
		d += s.Duration()
	}
	return d
}

// parsePeriod interprets a human-friendly period string into a
// time.Time that is "now minus the period." Supports Go duration
// syntax (72h, 168h) plus the shorthand Nd for days.
func parsePeriod(s string) (time.Time, error) {
	// "today" is the calendar day so far (since local midnight), not the last
	// 24 hours: the Usage pane's Today picker must not show yesterday's evening.
	if s == "today" {
		now := time.Now()
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()), nil
	}
	// Try Nd shorthand first.
	if strings.HasSuffix(s, "d") {
		n := strings.TrimSuffix(s, "d")
		var days int
		if _, err := fmt.Sscanf(n, "%d", &days); err == nil && days > 0 {
			return time.Now().AddDate(0, 0, -days), nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid period %q (examples: 7d, 30d, 168h)", s)
	}
	return time.Now().Add(-d), nil
}

// gitCommitTimestamps runs git log in dir and returns author
// timestamps in oldest-first order, limited to commits since the given
// time.
func gitCommitTimestamps(dir string, since time.Time) []time.Time {
	sinceStr := since.Format(time.RFC3339)
	cmd := exec.Command("git", "-C", dir, "log",
		"--format=%aI", "--since="+sinceStr)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var stamps []time.Time
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, ln)
		if err != nil {
			continue
		}
		stamps = append(stamps, t)
	}
	// git log emits newest-first; reverse to oldest-first for clustering.
	sort.Slice(stamps, func(i, j int) bool { return stamps[i].Before(stamps[j]) })
	return stamps
}

// projectTime is the JSON shape for one project's time data.
type projectTime struct {
	Project    string        `json:"project"`
	Hours      float64       `json:"hours"`
	Commits    int           `json:"commits"`
	Sessions   []workSession `json:"sessions"`
	LastCommit time.Time     `json:"last_commit,omitempty"`
}

// MarshalJSON omits LastCommit when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (p projectTime) MarshalJSON() ([]byte, error) {
	type wire projectTime
	return json.Marshal(struct {
		wire
		LastCommit *time.Time `json:"last_commit,omitempty"`
	}{
		wire:       wire(p),
		LastCommit: wiretime.Ptr(p.LastCommit),
	})
}

type timeReport struct {
	Period   string        `json:"period"`
	Since    time.Time     `json:"since"`
	Projects []projectTime `json:"projects"`
}

func cmdTime(cmd *cobra.Command, args []string) int {
	period, _ := cmd.Flags().GetString("period")
	jsonOut, _ := cmd.Flags().GetBool("json")
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")

	since, err := parsePeriod(period)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}

	// Single project mode.
	if len(args) == 1 {
		return cmdTimeSingle(args[0], since, period, jsonOut)
	}
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem time` accepts zero or one project pattern.")
		return 2
	}

	// All projects mode.
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	configs = filterConfigsByGroup(filterConfigsByTag(configs, tag), group)

	rep := timeReport{Period: period, Since: since}
	// Parse each project's transcripts + git concurrently (bounded).
	rows := make([]projectTime, len(configs))
	var g errgroup.Group
	g.SetLimit(sources.FanoutLimit)
	for i, c := range configs {
		i, c := i, c
		g.Go(func() error { rows[i] = buildProjectTime(c.Name, c.WorkingDir, since); return nil })
	}
	_ = g.Wait()
	rep.Projects = append(rep.Projects, rows...)
	sort.Slice(rep.Projects, func(i, j int) bool {
		return rep.Projects[i].Hours > rep.Projects[j].Hours
	})

	if jsonOut {
		return emitJSON(rep)
	}

	sinceStr := since.Format("Jan 2")
	nowStr := time.Now().Format("Jan 2")
	fmt.Printf("Time estimate: %s - %s\n\n", sinceStr, nowStr)

	active := 0
	for _, p := range rep.Projects {
		if p.Commits == 0 {
			continue
		}
		active++
		fmt.Printf("  %-30s %5.1fh  (%d commits", p.Project, p.Hours, p.Commits)
		if !p.LastCommit.IsZero() {
			fmt.Printf(", last %s", p.LastCommit.Local().Format("Jan 2 15:04"))
		}
		fmt.Println(")")
	}
	idle := len(rep.Projects) - active
	if idle > 0 {
		fmt.Printf("\n  %d project(s) idle (no commits in period)\n", idle)
	}
	return 0
}

func cmdTimeSingle(pattern string, since time.Time, period string, jsonOut bool) int {
	cfg, code := resolveConfig(pattern)
	if cfg == nil {
		return code
	}

	pt := buildProjectTime(cfg.Name, cfg.WorkingDir, since)
	if jsonOut {
		return emitJSON(pt)
	}

	fmt.Printf("Time detail for %s (last %s)\n\n", cfg.Name, period)
	if pt.Commits == 0 {
		fmt.Println("  No commits in this period.")
		return 0
	}
	fmt.Printf("  Estimated: %.1fh across %d commit(s)\n\n", pt.Hours, pt.Commits)
	for _, s := range pt.Sessions {
		dur := s.Duration()
		fmt.Printf("    %s  %s  (%d commits, %s)\n",
			s.Start.Local().Format("Jan 2 15:04"),
			s.End.Local().Format("15:04"),
			s.Commits,
			formatDuration(dur))
	}
	return 0
}

func buildProjectTime(name, workingDir string, since time.Time) projectTime {
	stamps := gitCommitTimestamps(workingDir, since)
	sessions := clusterSessions(stamps)
	total := totalDuration(sessions)
	pt := projectTime{
		Project:  name,
		Hours:    total.Hours(),
		Commits:  len(stamps),
		Sessions: sessions,
	}
	if len(stamps) > 0 {
		pt.LastCommit = stamps[len(stamps)-1]
	}
	return pt
}

// formatDuration renders a duration as "Xh Ym" for human display.
func formatDuration(d time.Duration) string {
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}
