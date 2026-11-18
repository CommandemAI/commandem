package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/execsurface"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// cmdActivity prints the cross-project activity feed -- git commits, finished
// agent runs, check transitions, and deploys, newest first. It backs the
// menubar home feed (--json) and is useful standalone as a "what happened
// across my projects" glance. An optional <pattern> scopes it to one project.
func cmdActivity(cmd *cobra.Command, args []string) int {
	news, _ := cmd.Flags().GetBool("news-json")
	if news {
		return cmdActivityNews(cmd, args)
	}
	limit, _ := cmd.Flags().GetInt("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")
	includeWorkbenches, _ := cmd.Flags().GetBool("include-workbenches")
	significance, _ := cmd.Flags().GetStringSlice("significance")
	kindFilter, _ := cmd.Flags().GetStringSlice("kind")
	excludeTags := resolveActivityExcludeTags(cmd)

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Agent-workbench lanes are hidden from the cross-project feed by
	// default, the same workbench.IsLaneProject predicate status/stream/
	// projects already use (Mission 800): a lane and its base worktree
	// share one .git, so the lane's own commits otherwise repeat the SAME
	// trunk commit under every lane name, crowding out run/check/deploy
	// events (dedupeDuplicateCommits in internal/activity folds what's left
	// after this; exclusion is the real fix, and it also skips a lane's
	// per-project `git log` spawn entirely, the same fan-out skip
	// internal/snapshot's fanoutWorkingDirs already banks). An explicit
	// <pattern> naming a lane by exact/prefix/substring match still works
	// (laneNames is cleared below when a pattern resolves), and
	// --include-workbenches opts every lane back in, mirroring `status`.
	laneNames := map[string]bool{}
	if !includeWorkbenches {
		laneNames = laneConfigNames(configs)
	}
	// attention_exclude_tags' sibling for the feed: a project carrying an
	// excluded tag (research-fixture by default) drops out of the UNSCOPED
	// feed too -- the same lane-exclusion mechanism (a name set, dropped
	// before the configs/events fan-out), so project0's commits stop reading
	// as real project history the same way its workbench-lane commits
	// already don't. Cleared below (like laneNames) when an explicit
	// <pattern> resolves: naming a project always shows it.
	tagExcludeNames := tagExcludeConfigNames(configs, excludeTags)

	// Scope the cross-project feed to the ACTIVE workspace (this is what makes
	// the menubar Home feed follow the active workspace). members is nil unless
	// a workspace is active, so all of this is a no-op otherwise;
	// --all-workspaces bypasses via ActiveName.
	members := workspace.MemberNames()
	var exactProject *registry.ProjectConfig
	if len(args) > 0 {
		cfg, code := resolveConfig(args[0])
		if cfg == nil {
			return code
		}
		configs = []registry.ProjectConfig{*cfg}
		exactProject = cfg
		members = nil         // an explicit project overrides workspace scoping
		laneNames = nil       // an explicit project overrides lane exclusion too
		tagExcludeNames = nil // ...and tag exclusion: naming a project always shows it
	} else {
		if members != nil {
			configs = workspaceScopeConfigs(configs) // skip git work on non-members
		}
		configs = excludeLaneConfigs(configs, laneNames)
		configs = excludeLaneConfigs(configs, tagExcludeNames)
	}

	var events []activity.Event
	if exactProject != nil {
		events, err = activity.GatherProject(cmd.Context(), *exactProject, limit)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
	} else {
		events = activity.Gather(configs, limit)
	}
	// Filter EVERY event kind, not just commits: Gather pulls run/check/deploy
	// events from stores keyed by project, independent of `configs`, so scoping
	// configs alone would still leak a non-member's agent runs (the Samplemeter
	// leak the first pass had) -- and the same is true of a lane's own
	// run/check events.
	if members != nil {
		kept := events[:0]
		for _, e := range events {
			if members[e.Project] {
				kept = append(kept, e)
			}
		}
		events = kept
	}
	events = excludeLaneEvents(events, laneNames)
	events = excludeLaneEvents(events, tagExcludeNames)
	// --kind/--significance narrow what's left. Applied before the remote
	// fold-in's own re-truncation to `limit` below, so a filtered call can
	// return fewer than `limit` rows (same tradeoff the --group/--tag
	// workspace scoping above already accepts) rather than silently
	// re-padding with events the filter asked to drop.
	events = activity.FilterByKind(events, kindFilter)
	events = activity.FilterBySignificance(events, significance)

	// Fold in each fleet node's FINISHED-run receipts (the read-only completion
	// of "one queue, one attention view": the Mac already SEES a node's live
	// runs in `queue` -- now its finished work shows in the feed too). Only for
	// the cross-project view: a node's runs aren't tied to a LOCAL project, so a
	// `<pattern>`-scoped feed stays local. Offline-tolerant (a dead node is
	// noted on stderr, never blocks the disk-hot local feed); a no-op with no
	// nodes registered.
	if len(args) == 0 && members == nil {
		if lim := limit; lim > 0 {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			remote, unreachable := remoteReceiptEvents(ctx)
			remote = activity.FilterByKind(remote, kindFilter)
			remote = activity.FilterBySignificance(remote, significance)
			if len(remote) > 0 {
				events = append(events, remote...)
				sort.SliceStable(events, func(i, j int) bool { return events[i].TS.After(events[j].TS) })
				if len(events) > lim {
					events = events[:lim]
				}
			}
			noteUnreachableNodes(unreachable)
		}
	}

	if jsonOut {
		return emitJSON(map[string]any{"events": events, "count": len(events)})
	}

	if len(events) == 0 {
		fmt.Println("No recent activity.")
		return 0
	}
	for _, e := range events {
		ok := "  "
		if e.OK != nil {
			if *e.OK {
				ok = "ok "
			} else {
				ok = "x  "
			}
		}
		title := e.Title
		// When the event has a web view (a GitHub commit page), wrap the title
		// in an OSC-8 hyperlink so a modern terminal makes it clickable -- the
		// "link to view the commit" without widening the line. Terminals that
		// don't support OSC-8 just show the title (the escape is invisible).
		if e.URL != "" {
			title = osc8(e.URL, e.Title)
		}
		fmt.Printf("%-4s  %-14s  %-7s %s%s\n",
			relTime(e.TS), clip(e.Project, 14), e.Kind, ok, title)
	}
	return 0
}

// laneConfigNames returns the registered project names workbench.IsLaneProject
// recognizes as agent-workbench lanes, read off the FULL config list (before
// any pattern/workspace scoping) -- the same predicate internal/snapshot's
// filterSnapshotProjects/fanoutWorkingDirs already apply for status/stream,
// shared here so `activity` and the MCP activity tool (mcpToolActivity)
// can't drift on what counts as a lane.
func laneConfigNames(configs []registry.ProjectConfig) map[string]bool {
	names := map[string]bool{}
	for _, c := range configs {
		if workbench.IsLaneProject(c.Tags, c.WorkingDir) {
			names[c.Name] = true
		}
	}
	return names
}

// resolveActivityExcludeTags resolves --exclude-tag's own tri-state default:
// when the flag was never passed, it defaults to the attention_exclude_tags
// preference (the same ["research-fixture"] default Bucket now honors --
// see internal/support.AttentionExcludeTagsOrDefault), so the UNSCOPED feed
// drops fixture projects without the owner having to type anything. An
// explicitly passed --exclude-tag (even an empty string, e.g.
// `--exclude-tag ""`) is honored exactly as given instead, including an
// empty result meaning "exclude nothing" -- the same explicit-empty-disables
// contract the preference itself uses.
func resolveActivityExcludeTags(cmd *cobra.Command) []string {
	if !cmd.Flags().Changed("exclude-tag") {
		prefs, _ := support.LoadPreferences()
		return support.AttentionExcludeTagsOrDefault(prefs.AttentionExcludeTags)
	}
	raw, _ := cmd.Flags().GetStringSlice("exclude-tag")
	out := make([]string, 0, len(raw))
	for _, t := range raw {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// tagExcludeConfigNames returns the registered project names whose own Tags
// intersect excludeTags -- the activity-feed analog of laneConfigNames,
// sharing the exact same name-set/excludeLaneConfigs/excludeLaneEvents
// mechanism so a tag match drops a project's commits/runs/checks/deploys
// from the unscoped feed the same way a workbench lane already does. A nil
// or empty excludeTags is a no-op (returns an empty map), matching
// excludeLaneConfigs/excludeLaneEvents's own "empty names = pass through"
// contract.
func tagExcludeConfigNames(configs []registry.ProjectConfig, excludeTags []string) map[string]bool {
	if len(excludeTags) == 0 {
		return nil
	}
	want := make(map[string]bool, len(excludeTags))
	for _, t := range excludeTags {
		want[t] = true
	}
	names := map[string]bool{}
	for _, c := range configs {
		for _, t := range c.Tags {
			if want[t] {
				names[c.Name] = true
				break
			}
		}
	}
	return names
}

// excludeLaneConfigs drops any config whose name is in names (a lane), used
// before the expensive per-project git/gh fan-out so a hidden lane's commits
// are never even fetched.
func excludeLaneConfigs(configs []registry.ProjectConfig, names map[string]bool) []registry.ProjectConfig {
	if len(names) == 0 {
		return configs
	}
	kept := make([]registry.ProjectConfig, 0, len(configs))
	for _, c := range configs {
		if !names[c.Name] {
			kept = append(kept, c)
		}
	}
	return kept
}

// excludeLaneEvents drops any event whose Project is in names. Needed
// alongside excludeLaneConfigs because run/check/deploy events come from
// stores keyed by project name, independent of the configs list fed to
// Gather -- scoping configs alone would still leak a lane's own agent runs.
func excludeLaneEvents(events []activity.Event, names map[string]bool) []activity.Event {
	if len(names) == 0 {
		return events
	}
	kept := events[:0]
	for _, e := range events {
		if !names[e.Project] {
			kept = append(kept, e)
		}
	}
	return kept
}

// remoteReceiptEvents pulls each fleet node's finished-run receipts and turns
// them into activity events, namespaced <node>:<project> so a remote event is
// visually distinct and its stable id can't collide with a local one. Remote
// strings are attacker-influenceable (a compromised node still holds a valid
// token), so they are control-stripped before they reach a terminal render --
// the same defense `remoteRunsForQueue` applies. Returns the events plus the
// names of any unreachable nodes (for a non-fatal stderr note).
//
// Receipts flow through the ExecutionSurface seam (internal/execsurface): each
// node is a NodeSurface whose Receipts() this merges offline-tolerantly, so a
// future third surface's finished work folds into the feed with no new call
// site here. Event construction (namespacing + control-stripping) is unchanged,
// so the feed output stays byte-identical.
func remoteReceiptEvents(ctx context.Context) ([]activity.Event, []string) {
	nodes, err := fleet.List()
	if err != nil || len(nodes) == 0 {
		return nil, nil
	}
	receipts, unreachable := execsurface.MergeReceipts(ctx, allFleetSurfaces(nodes))
	out := make([]activity.Event, 0, len(receipts))
	for _, rc := range receipts {
		ok := agents.ReceiptCompleted(rc.Reason)
		nsProj := rc.Node + ":" + stripControl(rc.Project)
		title := strings.TrimSpace(stripControl(rc.Kind) + " " + stripControl(rc.Reason))
		out = append(out, activity.Event{
			ID:           "run:" + nsProj + ":" + rc.FinishedAt.UTC().Format(time.RFC3339Nano),
			Kind:         activity.KindRun,
			Project:      nsProj,
			TS:           rc.FinishedAt,
			Title:        title,
			Detail:       clipRunes(stripControl(rc.Task), 100),
			OK:           &ok,
			Significance: activity.ClassifySignificance(activity.KindRun, title, &ok),
		})
	}
	return out, unreachable
}

// clipRunes truncates s to at most n runes (rune-safe, so a multibyte task
// string never splits mid-rune), appending an ellipsis when it cut.
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// osc8 wraps text in an OSC-8 terminal hyperlink escape. Supported by iTerm2,
// modern Terminal.app, VS Code's terminal, WezTerm, etc.; ignored elsewhere.
func osc8(url, text string) string {
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

// relTime renders an age like "2m" / "3h" / "5d" for the feed.
func relTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "."
}
