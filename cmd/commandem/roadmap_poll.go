package main

// Scheduled roadmap<->GitHub-Issue polling + the field-level-merge conflict
// surface, all hung off the `roadmap` verb (per the predictable-verb
// convention; no new top-level verb):
//
//   roadmap --poll                     run one fleet-wide sync pass + record health
//   roadmap --poll-install [--poll-interval D] [--poll-force]
//   roadmap --poll-uninstall
//   roadmap [<project>] --conflicts    list pending true conflicts (+ --json)
//   roadmap --resolve-conflict <key> --side app|github [--remember]
//
// The IMPURE sync engine (runRoadmapSyncSummary) and the durable stores
// (roadmapsyncstate) do the work; this file is flags + enumeration + the
// install-time rate-limit guard.

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/roadmapsyncstate"
	"github.com/CommandemAI/commandem/internal/support"
)

// roadmapPollDispatch handles the poll + conflict flags at the TOP of cmdRoadmap
// (before single-project resolution, since several are fleet-wide). Returns
// handled=false when none of its flags were set, leaving cmdRoadmap's ordinary
// path to run.
func roadmapPollDispatch(cmd *cobra.Command, args []string) (code int, handled bool) {
	if b, _ := cmd.Flags().GetBool("poll-install"); b {
		return roadmapPollInstall(cmd), true
	}
	if b, _ := cmd.Flags().GetBool("poll-uninstall"); b {
		return roadmapPollUninstall(), true
	}
	if b, _ := cmd.Flags().GetBool("poll"); b {
		return runRoadmapPoll(), true
	}
	if key, _ := cmd.Flags().GetString("resolve-conflict"); key != "" {
		return resolveRoadmapConflict(cmd, key), true
	}
	if b, _ := cmd.Flags().GetBool("conflicts"); b {
		jsonOut, _ := cmd.Flags().GetBool("json")
		return listRoadmapConflicts(args, jsonOut), true
	}
	return 0, false
}

// countLinkedBindings totals the Missions linked to a GitHub Issue across EVERY
// registered project -- the N_bindings the rate-limit guard reasons against,
// because one gh login's hourly budget is shared across all of commandem's
// GitHub usage, not just one project's.
func countLinkedBindings() int {
	projects, err := registry.Load()
	if err != nil {
		return 0
	}
	n := 0
	for _, p := range projects {
		cfg, err := registry.LoadManifest(p.WorkingDir)
		if err != nil {
			continue
		}
		for _, m := range cfg.Missions {
			if m.Issue > 0 {
				n++
			}
		}
	}
	return n
}

// resolveRoadmapPollInterval picks the scheduled cadence: an explicit
// --poll-interval wins, else the roadmap_sync_poll_interval pref, else the
// built-in default. 0 is returned only on a parse error (reported by caller).
func resolveRoadmapPollInterval(cmd *cobra.Command) (time.Duration, error) {
	if s, _ := cmd.Flags().GetString("poll-interval"); s != "" {
		return time.ParseDuration(s)
	}
	if prefs, err := support.LoadPreferences(); err == nil && prefs.RoadmapSyncPollInterval != "" {
		return time.ParseDuration(prefs.RoadmapSyncPollInterval)
	}
	return time.Duration(launchd.DefaultRoadmapPollInterval) * time.Second, nil
}

func roadmapPollInstall(cmd *cobra.Command) int {
	interval, err := resolveRoadmapPollInterval(cmd)
	if err != nil || interval <= 0 {
		fmt.Fprintf(os.Stderr, "commandem: invalid poll interval: %v\n", err)
		return 2
	}
	// Rate-limit guard: refuse a cadence that would push estimated hourly gh
	// GETs past a safe fraction of the shared 5,000/hr token budget -- this
	// protects the whole account (reviews, pr, opportunistic sync) from being
	// rate-limited by this one background job. --poll-force overrides.
	n := countLinkedBindings()
	v := roadmapsyncstate.Verdict(n, interval)
	force, _ := cmd.Flags().GetBool("poll-force")
	if !v.OK && !force {
		fmt.Fprintf(os.Stderr,
			"commandem: a %s roadmap poll of %d linked Mission(s) would cost ~%d gh GETs/hour -- past the %d/hour safe cap (%.0f%% of GitHub's %d/hour budget, shared with reviews/pr/sync).\n",
			interval, n, v.HourlyGETs, v.SafeCap, v.Fraction*100, v.Budget)
		fmt.Fprintln(os.Stderr, "commandem: choose a longer --poll-interval, or override with --poll-force (you accept the rate-limit risk).")
		return 1
	}
	bin, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: resolve binary: %v\n", err)
		return 1
	}
	if err := launchd.RoadmapPollInstall(bin, int(interval.Seconds()), nil); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: roadmap-poll install failed: %v\n", err)
		return 1
	}
	plist, _ := launchd.RoadmapPollPlistPath()
	fmt.Printf("commandem: roadmap sync poll installed (%s), every %s (~%d gh GETs/hour for %d binding(s)).\n", plist, interval, v.HourlyGETs, n)
	fmt.Println("commandem: undo with `commandem roadmap --poll-uninstall`.")
	return 0
}

func roadmapPollUninstall() int {
	if err := launchd.RoadmapPollUninstall(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: roadmap-poll uninstall failed: %v\n", err)
		return 1
	}
	fmt.Println("commandem: roadmap sync poll agent removed.")
	return 0
}

// runRoadmapPoll is ONE scheduled fleet-wide sync pass: it runs the SAME
// runRoadmapSync engine for every registered project with a linked Mission and
// records each project's outcome into the no-write health ledger. It is both
// the launchd job body and a hand-runnable command. It never backgrounds
// itself (launchd/systemd owns the cadence).
func runRoadmapPoll() int {
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	polled := 0
	for _, p := range projects {
		cfg, err := registry.LoadManifest(p.WorkingDir)
		if err != nil {
			continue
		}
		linked := false
		for _, m := range cfg.Missions {
			if m.Issue > 0 {
				linked = true
				break
			}
		}
		if !linked {
			continue
		}
		polled++
		fmt.Printf("== %s ==\n", p.Name)
		code, summary := runRoadmapSyncSummary(p.WorkingDir, p.Name, roadmapSyncFull)
		result := classifyPollHealth(code, summary)
		if err := roadmapsyncstate.RecordPollHealth(p.Name, result); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: record poll health for %s: %v\n", p.Name, err)
		}
	}
	if polled == 0 {
		fmt.Println("commandem: no registered project has a Mission linked to a GitHub issue; nothing to poll.")
	}
	return 0
}

// classifyPollHealth maps one project's sync summary to a health code. Coarse +
// honest: a finer rate_limited class would need gh-stderr capture (which the
// thin gh boundary deliberately does not do), so it stays reserved.
func classifyPollHealth(code int, s roadmapSyncSummary) string {
	switch {
	case s.GHMissing:
		return roadmapsyncstate.PollResultError
	case code != 0:
		// A non-zero exit (manifest-load / lock / re-read / WriteMissions error)
		// is a real failure even though the summary's GHMissing/Skipped counts
		// would otherwise classify ok -- runRoadmapPoll discarded this code before.
		return roadmapsyncstate.PollResultError
	case s.Failed > 0:
		// An issue edit/close failed mid-pass (not just an unreachable GET).
		return roadmapsyncstate.PollResultError
	case s.Linked > 0 && s.Skipped >= s.Linked:
		return roadmapsyncstate.PollResultUnreachable
	default:
		return roadmapsyncstate.PollResultOK
	}
}

// listRoadmapConflicts prints the pending true conflicts, fleet-wide or scoped
// to one project (a positional pattern). Read-only.
func listRoadmapConflicts(args []string, jsonOut bool) int {
	all := roadmapsyncstate.ListConflicts()
	scope := ""
	if len(args) > 0 {
		p, code := resolveProject(args[0])
		if p == nil {
			return code
		}
		scope = p.Name
	}
	var out []roadmapsyncstate.PendingConflict
	for _, c := range all {
		if scope == "" || c.Project == scope {
			out = append(out, c)
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{"conflicts": out, "total": len(out)})
	}
	if len(out) == 0 {
		fmt.Println("No pending roadmap sync conflicts.")
		return 0
	}
	fmt.Printf("%d pending roadmap sync conflict(s):\n\n", len(out))
	for _, c := range out {
		fmt.Printf("  [%s] %s -- Mission %q task %q\n", c.Key, c.Project, c.MissionTitle, c.TaskTitle)
		fmt.Printf("        local=%s  github=%s\n", c.Local, c.GitHub)
	}
	fmt.Println("\nResolve one: commandem roadmap --resolve-conflict <key> --side app|github [--remember]")
	return 0
}

// resolveRoadmapConflict records the owner's choice for one pending conflict.
// --remember persists a per-field-KIND rule (so that kind is never asked again
// -- "users do not want to manually resolve repeatedly"); otherwise a one-shot
// rule is written for this specific conflict. The pending entry is then cleared;
// the next sync applies the decision.
func resolveRoadmapConflict(cmd *cobra.Command, key string) int {
	side, _ := cmd.Flags().GetString("side")
	if side != roadmap.ConflictSideApp && side != roadmap.ConflictSideGitHub {
		fmt.Fprintln(os.Stderr, "commandem: --resolve-conflict requires --side app|github")
		return 2
	}
	c, ok := roadmapsyncstate.FindConflict(key)
	if !ok {
		fmt.Fprintf(os.Stderr, "commandem: no pending conflict with key %q (see `commandem roadmap --conflicts`)\n", key)
		return 1
	}
	remember, _ := cmd.Flags().GetBool("remember")
	if remember {
		if err := roadmapsyncstate.RememberKind(c.Project, c.Field, side); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	} else {
		if err := roadmapsyncstate.RememberConflict(c.Project, key, side); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}
	if err := roadmapsyncstate.RemoveConflict(key); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	scopeMsg := "for this conflict only"
	if remember {
		scopeMsg = fmt.Sprintf("and REMEMBERED for every future %q conflict in %s", c.Field, c.Project)
	}
	fmt.Printf("commandem: resolved %s to the %s side %s. The next sync of %s applies it.\n", key, side, scopeMsg, c.Project)
	return 0
}
