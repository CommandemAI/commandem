// Package activity aggregates a cross-project, reverse-chronological feed of
// coding activity -- git commits, finished agent runs, check transitions, and
// deploys -- from the append-only stores commandem already keeps. It backs the
// `commandem activity` verb and the menubar home feed. Each event carries a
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

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/ghurl"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wiretime"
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
	// URL is a web link to view the event (a GitHub commit page today), when
	// derivable from the repo's remote. Empty for non-GitHub repos or events
	// with no web view -- consumers show a link only when it's present.
	URL string `json:"url,omitempty"`
	// Comments are the local notes attached to this event (oldest-first).
	Comments []Comment `json:"comments,omitempty"`
	// Significance is the shared feature/maintenance/attention classification
	// (see ClassifySignificance). Additive, omitempty; left "" when the
	// classifier can't place the event with confidence.
	Significance string `json:"significance,omitempty"`
	// AlsoIn names the OTHER visible projects the identical commit (same
	// short hash + author/committer timestamp) also appeared under, when
	// dedupeDuplicateCommits folded duplicate rows into one. This is a
	// cross-project artifact of shared git history -- a workbench lane and
	// its base share one .git, so before lane exclusion the SAME trunk
	// commit could repeat under every lane name; dedup keeps the
	// information (which other projects hold this commit) rather than
	// silently dropping the duplicate rows. Empty/omitted for an event with
	// no folded duplicates.
	AlsoIn []string `json:"also_in,omitempty"`
	// GroupCount is the number of underlying events GroupEvents folded into
	// this one row (committee audit, Mission: m-6719091c: 10 of the last 20
	// real news rows were stale duplicate "autopilot verified/blocked" run
	// rows with no dedup at all). Omitted/0/1 means this row is ungrouped --
	// a lone event never "collapses" into a one-member group. When >1 this
	// row IS the newest folded member (its own ID/Title/Kind/OK/Significance
	// are the newest member's; TS is therefore already the group's newest
	// timestamp) and GroupOldestTS names the oldest member's.
	GroupCount int `json:"group_count,omitempty"`
	// GroupOldestTS is the oldest folded member's timestamp. Set only when
	// GroupCount > 1; the newest timestamp is this row's own TS.
	GroupOldestTS time.Time `json:"group_oldest_ts,omitempty"`
}

// MarshalJSON omits GroupOldestTS when zero (an ungrouped row), via the
// package's standard omitempty-for-time.Time idiom (internal/wiretime; see
// the NOTE on TS above for why TS itself is never given this treatment).
func (e Event) MarshalJSON() ([]byte, error) {
	type wire Event
	return json.Marshal(struct {
		wire
		GroupOldestTS *time.Time `json:"group_oldest_ts,omitempty"`
	}{
		wire:          wire(e),
		GroupOldestTS: wiretime.Ptr(e.GroupOldestTS),
	})
}

// NOTE: deliberately NOT given a MarshalJSON that omits TS when zero, unlike
// its siblings in this sweep. Every construction site (git commit time,
// check-transition time, deploy time, or a joined receipt's FinishedAt,
// which AppendReceipt always defaults) already guarantees a real timestamp,
// so TS is never actually zero on the wire today -- and
// menubar/Sources/CommandemMenuBar/CommandemActivity.swift's `Event.ts`
// decodes it as a REQUIRED (non-optional) String. Omitting the key the one
// time this ever legitimately went zero would fail that decode instead of
// just mis-displaying a date. See the Mission 800 task 1 sweep notes.

// Gather builds the merged, reverse-chron feed across the given projects,
// capped at limit. git log is the only live subprocess (bounded per project);
// runs/checks/deploys are file reads from the support dir.
func Gather(configs []registry.ProjectConfig, limit int) []Event {
	if limit <= 0 {
		limit = 50
	}
	events := []Event{} // never nil: a JSON consumer gets [] not null
	events = append(events, dedupeDuplicateCommits(commitEvents(configs, 10))...)
	events = append(events, runEvents(200)...)
	events = append(events, checkEvents(200)...)
	events = append(events, deployEvents(configs)...)
	events = append(events, directiveSyncEvents()...)
	sort.SliceStable(events, func(i, j int) bool { return events[i].TS.After(events[j].TS) })
	if len(events) > limit {
		events = events[:limit]
	}
	classifySignificance(events)
	attachComments(events)
	return events
}

// classifySignificance stamps Event.Significance in place via
// ClassifySignificance, shared by every Gather path so `activity --json`,
// `--news-json`, and the MCP activity tool never disagree on the field.
func classifySignificance(events []Event) {
	for i := range events {
		events[i].Significance = ClassifySignificance(events[i].Kind, events[i].Title, events[i].OK)
	}
}

// dedupeDuplicateCommits folds commit events that share the same short hash
// AND timestamp (Gather's real duplicate signature: a workbench lane and its
// base worktree share one .git, so the identical trunk commit can surface
// once per registered project) into a single row under the
// alphabetically-first project name, recording every other project the same
// commit appeared under in AlsoIn -- collapsing the row without dropping
// which projects hold it. Non-commit events and commits with no duplicate
// are returned unchanged. Order is otherwise preserved (first-seen wins the
// surviving row's position) so callers that sort afterward see no change in
// behavior for the common, duplicate-free case.
func dedupeDuplicateCommits(events []Event) []Event {
	type group struct {
		idx      int // index into out of the surviving row
		projects map[string]bool
	}
	out := make([]Event, 0, len(events))
	groups := map[string]*group{}
	for _, e := range events {
		if e.Kind != KindCommit {
			out = append(out, e)
			continue
		}
		key := e.Detail + "\x00" + e.TS.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
		g, seen := groups[key]
		if !seen {
			out = append(out, e)
			groups[key] = &group{idx: len(out) - 1, projects: map[string]bool{e.Project: true}}
			continue
		}
		g.projects[e.Project] = true
		// The surviving row is the alphabetically-first project name among
		// duplicates, independent of scan order -- deterministic regardless
		// of how `configs` (and therefore commitEvents' fan-out) is ordered.
		if e.Project < out[g.idx].Project {
			out[g.idx].Project = e.Project
			out[g.idx].ID = e.ID
			out[g.idx].URL = e.URL
		}
	}
	for _, g := range groups {
		if len(g.projects) <= 1 {
			continue
		}
		others := make([]string, 0, len(g.projects)-1)
		for p := range g.projects {
			if p != out[g.idx].Project {
				others = append(others, p)
			}
		}
		sort.Strings(others)
		out[g.idx].AlsoIn = others
	}
	return out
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
		// registry entry would make `git -C .` run in commandem's OWN cwd and
		// pollute the feed with unrelated commits. A registry working_dir is
		// always meant to be absolute.
		if wd == "" || !filepath.IsAbs(wd) {
			continue
		}
		g.Go(func() error {
			// One `git remote get-url origin` per project (bounded by the same
			// fanout, off the per-commit path) turns each commit into a GitHub
			// URL. Empty/non-GitHub remote -> no link, feed unchanged.
			slug := ghurl.Slug(gitRemoteOrigin(wd))
			results[i] = commitsForProject(c.Name, wd, perProject, slug)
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

// gitRemoteOrigin returns `git remote get-url origin` for dir, or "" on error.
func gitRemoteOrigin(dir string) string {
	cmd := exec.Command("git", "-C", dir, "remote", "get-url", "origin")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// commitsForProject reads the last perProject commits from one repo. slug is
// the repo's (owner request) (empty for a non-GitHub remote), used to build each
// commit's web URL.
func commitsForProject(name, wd string, perProject int, slug string) []Event {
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
		full := parts[0]
		short := full
		if len(short) > 8 {
			short = short[:8]
		}
		url := ""
		if slug != "" {
			url = "https://github.com/" + slug + "/commit/" + full
		}
		out = append(out, Event{
			ID:      "commit:" + name + ":" + short,
			Kind:    KindCommit,
			Project: name,
			TS:      ts,
			Title:   parts[2],
			Detail:  short,
			URL:     url,
		})
	}
	return out
}

// runEvents turns finished agent-run receipts into feed events.
func runEvents(n int) []Event {
	receipts, _ := agents.RecentReceipts(n)
	out := make([]Event, 0, len(receipts))
	for _, r := range receipts {
		ok := agents.ReceiptCompleted(r.Reason)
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

// deployEvents reads deploys.jsonl (written by `commandem deploy`) directly -- the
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
