// Package activity aggregates a cross-project, reverse-chronological feed of
// coding activity -- git commits, finished agent runs, check transitions, and
// deploys -- from the append-only stores polaris already keeps. It backs the
// `polaris activity` verb and the menubar home feed. Each event carries a
// STABLE id (kind:project:discriminator) so a comment can be attached to it
// (internal/comment).
package activity

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/agents"
	"github.com/example-org/private-repo/internal/checks"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sources"
	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// Event kinds (the wire vocabulary the app filters/glyphs on).
const (
	KindCommit = "commit"
	KindRun    = "run"
	KindCheck  = "check"
	KindDeploy = "deploy"
)

// Event is one item in the activity feed.
type Event struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Project string    `json:"project"`
	TS      time.Time `json:"ts"`
	Title   string    `json:"title"`
	Detail  string    `json:"detail,omitempty"`
	OK      *bool     `json:"ok,omitempty"` // success where it applies (run/check/deploy)
	// Comments are the local notes attached to this event (oldest-first).
	Comments []Comment `json:"comments,omitempty"`
}

// Gather builds the merged, reverse-chron feed across the given projects,
// capped at limit. git log is the only live subprocess (bounded per project);
// runs/checks/deploys are file reads from the support dir.
func Gather(configs []registry.ProjectConfig, limit int) []Event {
	if limit <= 0 {
		limit = 50
	}
	events := []Event{} // never nil: a JSON consumer gets [] not null
	events = append(events, commitEvents(configs, 10)...)
	events = append(events, runEvents(200)...)
	events = append(events, checkEvents(200)...)
	events = append(events, deployEvents(configs)...)
	sort.SliceStable(events, func(i, j int) bool { return events[i].TS.After(events[j].TS) })
	if len(events) > limit {
		events = events[:limit]
	}
	attachComments(events)
	return events
}

// commitEvents pulls the last perProject commits from each project's repo,
// fanning the per-project `git log` spawns out concurrently (bounded by
// FanoutLimit) -- the same discipline git/gh/repos/search use. Serial spawns
// were ~N process launches on a hot path (the menubar home feed).
func commitEvents(configs []registry.ProjectConfig, perProject int) []Event {
	results := make([][]Event, len(configs))
	var g errgroup.Group
	g.SetLimit(sources.FanoutLimit)
	for i, c := range configs {
		i, c := i, c
		wd := strings.TrimSpace(c.WorkingDir)
		// Skip an empty or non-ABSOLUTE working_dir: a "." (or any relative)
		// registry entry would make `git -C .` run in polaris's OWN cwd and
		// pollute the feed with unrelated commits. A registry working_dir is
		// always meant to be absolute.
		if wd == "" || !filepath.IsAbs(wd) {
			continue
		}
		g.Go(func() error {
			results[i] = commitsForProject(c.Name, wd, perProject)
			return nil // one bad repo must not fail the whole feed
		})
	}
	_ = g.Wait()
	var out []Event
	for _, r := range results {
		out = append(out, r...)
	}
	return out
}

// commitsForProject reads the last perProject commits from one repo.
func commitsForProject(name, wd string, perProject int) []Event {
	// Unit-separator (0x1f) delimited so a subject can contain anything.
	cmd := exec.Command("git", "-C", wd, "log",
		fmt.Sprintf("--max-count=%d", perProject),
		"--no-merges", "--pretty=format:%H%x1f%cI%x1f%s")
	raw, err := cmd.Output()
	if err != nil {
		return nil // not a repo / no commits
	}
	var out []Event
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		parts := strings.SplitN(line, "\x1f", 3)
		if len(parts) != 3 {
			continue
		}
		ts, err := time.Parse(time.RFC3339, parts[1])
		if err != nil {
			continue
		}
		short := parts[0]
		if len(short) > 8 {
			short = short[:8]
		}
		out = append(out, Event{
			ID:      "commit:" + name + ":" + short,
			Kind:    KindCommit,
			Project: name,
			TS:      ts,
			Title:   parts[2],
			Detail:  short,
		})
	}
	return out
}

// runEvents turns finished agent-run receipts into feed events.
func runEvents(n int) []Event {
	receipts, _ := agents.RecentReceipts(n)
	out := make([]Event, 0, len(receipts))
	for _, r := range receipts {
		ok := r.Reason == "done" // the AUTOPILOT_DONE sentinel; other reasons = incomplete
		out = append(out, Event{
			ID:      "run:" + r.Project + ":" + r.FinishedAt.UTC().Format(time.RFC3339Nano),
			Kind:    KindRun,
			Project: r.Project,
			TS:      r.FinishedAt,
			Title:   strings.TrimSpace(r.Kind + " " + r.Reason),
			Detail:  truncate(r.Task, 100),
			OK:      &ok,
		})
	}
	return out
}

// checkEvents turns check transitions (history.jsonl) into feed events.
func checkEvents(n int) []Event {
	h, err := checks.OpenHistory()
	if err != nil {
		return nil
	}
	entries, err := h.Tail(n)
	if err != nil {
		return nil
	}
	out := make([]Event, 0, len(entries))
	for _, e := range entries {
		var ok *bool
		if v, has := e.Detail["ok"].(bool); has {
			ok = &v
		} else {
			switch e.Event {
			case "check_recovered", "completed", "started":
				t := true
				ok = &t
			case "check_failed", "error", "stopped":
				f := false
				ok = &f
			}
		}
		out = append(out, Event{
			ID:      "check:" + e.Project + ":" + e.TS.UTC().Format(time.RFC3339Nano),
			Kind:    KindCheck,
			Project: e.Project,
			TS:      e.TS,
			Title:   strings.ReplaceAll(e.Event, "_", " "),
			OK:      ok,
		})
	}
	return out
}

type deployLine struct {
	TS      string `json:"ts"`
	Project string `json:"project"`
	Version string `json:"version"`
	OK      bool   `json:"ok"`
	Forced  bool   `json:"forced"`
}

// deployEvents reads deploys.jsonl (written by `polaris deploy`) directly -- the
// receipt type lives in cmd, but the file is a plain JSONL under the support dir.
func deployEvents(configs []registry.ProjectConfig) []Event {
	data, err := os.ReadFile(support.Path("deploys.jsonl"))
	if err != nil {
		return nil
	}
	var out []Event
	for _, line := range store.SplitLines(data) {
		var d deployLine
		if json.Unmarshal(line, &d) != nil {
			continue
		}
		ts, ok := parseTS(d.TS)
		if !ok {
			continue
		}
		success := d.OK
		title := "deployed " + d.Version
		if !d.OK {
			title = "deploy failed " + d.Version
		}
		if d.Forced {
			title += " (forced)"
		}
		out = append(out, Event{
			ID:      "deploy:" + d.Project + ":" + d.TS,
			Kind:    KindDeploy,
			Project: d.Project,
			TS:      ts,
			Title:   title,
			OK:      &success,
		})
	}
	return out
}

func parseTS(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(s[:n]) + "..."
}
