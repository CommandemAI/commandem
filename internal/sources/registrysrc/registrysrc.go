// Package commandem is the native status source — reads commandem's own
// registry + check_state.json. The sole project source since the
// beacon source adapter was retired (2026-05).
package registrysrc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/identity"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/longrun"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// Fetch reads commandem's registry and check state, returning a project
// list with periodic state from the scheduler's last results and
// long-running state from filesystem/process inspection (phase 11d).
// Fetch enumerates projects from the registry. Use FetchWithConfigs when
// the caller also needs the parsed registry configs (avoids re-parsing
// the registry a second time for the same snapshot).
func Fetch(ctx context.Context) ([]project.Project, error) {
	ps, _, err := FetchWithConfigs(ctx)
	return ps, err
}

// FetchWithConfigs is Fetch but also returns the loaded registry configs.
func FetchWithConfigs(ctx context.Context) ([]project.Project, []registry.ProjectConfig, error) {
	dir := registry.Dir()
	if dir == "" {
		return nil, nil, errors.New("could not resolve home directory")
	}
	configs, invalid, err := registry.LoadFromCollect(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range invalid {
		log.Warnf("registry: skipping %s: %s", entry.Path, entry.Err)
	}
	if len(configs) == 0 {
		if len(invalid) > 0 {
			return nil, nil, fmt.Errorf("no readable project registrations (%d invalid): %s: %s",
				len(invalid), invalid[0].Path, invalid[0].Err)
		}
		return []project.Project{}, configs, nil
	}
	store, err := checks.LoadStore()
	if err != nil {
		// Non-fatal: registry alone is enough to enumerate projects;
		// missing check state just means no checks have run yet.
		store = nil
	}
	ps := assemble(ctx, configs, store)
	// Group membership is materialized here, not in assemble, so the
	// assemble integration tests stay hermetic (no real groups/ read).
	// A load error is non-fatal: ungrouped is a safe default.
	if gm, gerr := registry.GroupMap(); gerr == nil {
		stampGroups(ps, gm)
	}
	// Attention-exclusion is resolved here too (not in assemble), for the
	// same hermeticity reason: the global attention_exclude_tags preference
	// lives in the real settings.toml. A missing/unparseable file degrades to
	// the zero-value Preferences (support.LoadPreferences's own documented
	// behavior), which AttentionExcludeTagsOrDefault turns into the built-in
	// ["research-fixture"] default -- so a broken settings.toml fails OPEN to
	// still hiding fixtures, never silently un-hides them.
	prefs, _ := support.LoadPreferences()
	stampAttentionExclusion(ps, configs, support.AttentionExcludeTagsOrDefault(prefs.AttentionExcludeTags))
	// Custom avatar images live in the real support dir (icons/), so the
	// lookup happens here, not in assemble (hermetic), mirroring groups.
	stampIcons(ps, identity.ImageDir())
	// Agent enrichment is done here, not in assemble, so the assemble
	// integration tests stay hermetic (no real agents.json read).
	if as, aerr := agents.LoadStore(); aerr == nil {
		// Hoist ListRuns() out of the per-project loop and bucket by project
		// ONCE: O(P + R) instead of O(P x R) (the prior code re-fetched the
		// full run list and re-scanned it for every project, on every
		// snapshot tick -- a latency tax that grows with run history).
		runsByProject := map[string][]*agents.AgentRun{}
		for _, r := range as.ListRuns() {
			runsByProject[r.Project] = append(runsByProject[r.Project], r)
		}
		for i := range ps {
			if st := as.Get(ps[i].Name); st != nil {
				ps[i].Agent = &project.AgentStatus{
					Task:      st.Task,
					Phase:     string(st.Phase),
					UpdatedAt: st.UpdatedAt,
				}
				// Surface the chat proxy's "waiting for user input"
				// flag on ClaudeStatus so it flows through status/
				// stream to the menubar sidebar dot.
				if st.WaitingInput {
					if ps[i].Claude == nil {
						ps[i].Claude = &project.ClaudeStatus{}
					}
					ps[i].Claude.WaitingInput = true
				}
				// Provider-neutral sibling (Mission 111 follow-up): any
				// chat proxy, including non-claude agents, can set this.
				if st.ChatWaitingInput {
					ps[i].ChatWaitingInput = true
					ps[i].ChatWaitingAgent = st.ChatWaitingAgent
				}
			}
			// Runtime AgentRuns (the runner / enqueue model) override
			// the legacy State pointer when the project has a more
			// actionable run - so an awaiting-approval run surfaces
			// even if a stale `ask` State lingers.
			if r := mostActionableRun(runsByProject[ps[i].Name], ps[i].Name); r != nil {
				ps[i].Agent = &project.AgentStatus{
					Task:      r.Task,
					Phase:     string(r.Phase),
					UpdatedAt: runStamp(r),
					RunID:     r.RunID,
				}
			}
		}
	}
	return ps, configs, nil
}

// runPriority ranks an AgentRun phase by how much it wants the user's
// attention: awaiting-approval/context-review/killed (act now) > in-flight > queued >
// terminal. Higher wins. -1 = ignore (no run).
func runPriority(p agents.Phase) int {
	switch p {
	case agents.AwaitingApproval, agents.AwaitingContextReview, agents.Killed:
		return 4
	case agents.Planning, agents.Executing, agents.WaitingQuota:
		return 3
	case agents.Queued:
		return 2
	case agents.Done, agents.Failed:
		return 1
	default:
		return 0
	}
}

// mostActionableRun returns the highest-priority run for project, or
// nil if it has none. Ties break on the most recent activity.
func mostActionableRun(runs []*agents.AgentRun, project string) *agents.AgentRun {
	var best *agents.AgentRun
	for _, r := range runs {
		if r.Project != project {
			continue
		}
		if best == nil || runPriority(r.Phase) > runPriority(best.Phase) ||
			(runPriority(r.Phase) == runPriority(best.Phase) &&
				runStamp(r).After(runStamp(best))) {
			best = r
		}
	}
	return best
}

// runStamp is the run's last-activity time for display/tiebreak.
func runStamp(r *agents.AgentRun) time.Time {
	switch {
	case !r.EndedAt.IsZero():
		return r.EndedAt
	case !r.StartedAt.IsZero():
		return r.StartedAt
	default:
		return r.EnqueuedAt
	}
}

// stampIcons sets each project's IconImage to its custom avatar under
// dir (identity.FindImage), when one exists. Dir-injectable so it's
// unit-testable against a fixture dir; projects without a custom image
// keep the emoji/monogram fallbacks already stamped in assemble.
func stampIcons(ps []project.Project, dir string) {
	for i := range ps {
		if img := identity.FindImage(dir, ps[i].Name); img != "" {
			ps[i].IconImage = img
		}
	}
}

// stampGroups sets each project's Group from a project-name -> group
// index (registry.GroupMap). Pure + hermetic so it's unit-testable
// without the real groups/ dir. Non-members are left ungrouped.
func stampGroups(ps []project.Project, gm map[string]string) {
	for i := range ps {
		if g, ok := gm[ps[i].Name]; ok {
			ps[i].Group = g
		}
	}
}

// stampAttentionExclusion resolves registry.ResolveAttentionExcluded for
// each project against its own config (the per-project [attention]
// exclude_tags override, if any) and the already-resolved global exclude
// list, stamping project.Project.AttentionExcluded/AttentionExcludedTag so
// rules.Bucket can read it as plain data. Pure (no I/O of its own) and
// index-paired with configs: assemble appends exactly one project per
// config, in order, so ps[i] always corresponds to configs[i] -- the same
// assumption every other same-package caller of assemble's output already
// relies on implicitly (e.g. the agent-enrichment loop in FetchWithConfigs
// indexes ps directly). Unit-tested without a real settings.toml by passing
// globalExclude directly.
func stampAttentionExclusion(ps []project.Project, configs []registry.ProjectConfig, globalExclude []string) {
	for i := range ps {
		if i >= len(configs) {
			break
		}
		if excluded, tag := registry.ResolveAttentionExcluded(configs[i], ps[i].Tags, globalExclude); excluded {
			ps[i].AttentionExcluded = true
			ps[i].AttentionExcludedTag = tag
			continue
		}
		// A scratch registration (a folder under the system temp dirs) or
		// one whose folder is gone is not work a person is waiting on.
		// Excluded from attention like a fixture, so it shows in the quiet
		// group (with this reason in its status line) instead of inflating
		// "needs you". Opt out with COMMANDEM_TEMP_ATTENTION=1.
		if reason := EphemeralReason(ps[i].WorkingDir, ps[i].DirMissing); reason != "" {
			ps[i].AttentionExcluded = true
			ps[i].AttentionExcludedTag = reason
		}
	}
}

// assemble merges registry configs with check-store results and
// long-running inspection into the merged project view. Same-package
// (lowercase) so integration tests can drive it with fixture configs
// + an in-memory store without touching the real support dir.
// dirExists reports whether path is an existing directory on disk (used to flag
// a project whose working_dir was moved/renamed away).
func dirExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func assemble(ctx context.Context, configs []registry.ProjectConfig, store *checks.CheckStore) []project.Project {
	projects := make([]project.Project, 0, len(configs))
	for _, cfg := range configs {
		p := project.Project{
			Name:       cfg.Name,
			WorkingDir: cfg.WorkingDir,
			// The working_dir went missing (moved/renamed) -> flag it so the
			// app can offer a "Locate..." repoint. A non-empty dir that doesn't
			// stat is the signal; an empty dir is a config error handled elsewhere.
			DirMissing: cfg.WorkingDir != "" && !dirExists(cfg.WorkingDir),
			IsPeriodic: cfg.IsPeriodic(),
			LogGlob:    cfg.LogGlob,
			Tags:       cfg.Tags,
			AgentCLI:   cfg.Agent,
			TokenBudget: func() *project.TokenBudgetStatus {
				if cfg.BudgetTokensWeek <= 0 {
					return nil
				}
				return &project.TokenBudgetStatus{Limit: cfg.BudgetTokensWeek, Window: "7d"}
			}(),
			// Visual identity: emoji from the manifest; monogram + color
			// deterministically from the name (pure, so assemble stays
			// hermetic). The custom-image lookup (a support-dir stat)
			// happens in FetchWithConfigs, like group stamping.
			IconEmoji: cfg.IconEmoji,
			IconColor: identity.Color(cfg.Name),
			Monogram:  identity.Monogram(cfg.Name),
			AttentionRules: project.AttentionRules{
				StaleBranchDays:     cfg.Attention.StaleBranchDays,
				MaxUncommittedFiles: cfg.Attention.MaxUncommittedFiles,
				RequireRecentCommit: cfg.Attention.RequireRecentCommit,
			},
		}
		if cfg.IsLongRunning() {
			if lr, err := longrun.Inspect(ctx, cfg); err == nil && lr != nil {
				p.RunningPID = lr.RunningPID
				p.RunningElapsed = lr.RunningElapsed
				p.LastCompletion = lr.LastCompletion
				p.LastCompletionAt = lr.LastCompletionAt
				p.ProgressDone = lr.ProgressDone
				p.ProgressTotal = lr.ProgressTotal
				if lr.Error != "" {
					p.Error = lr.Error
				}
			}
		}
		if store != nil {
			if rep := store.Get(cfg.Name); rep != nil {
				// Report the last-known result as-is. This matches
				// beacon's behavior: status shows the most recent
				// check outcome, not a live re-run. Staleness is NOT
				// treated as failure — flipping CheckOK or setting
				// Error here forces every project into the attention
				// bucket whenever the daemon isn't running, which
				// destroys the signal. A non-poisoning "(stale, Nh
				// old)" annotation can be added later as a separate
				// field that doesn't affect bucketing.
				ok := rep.AllOK()
				p.CheckOK = &ok
				for _, r := range rep.Results {
					p.CheckResults = append(p.CheckResults, project.CheckResult{
						Name: r.Name,
						OK:   r.OK,
						Msg:  r.Msg,
					})
				}
			}
		}
		projects = append(projects, p)
	}
	return projects
}

// Available reports whether the commandem-native source has any data
// (registry contains at least one project). When false, callers fall
// back to the beacon source for the transitional period.
func Available() bool {
	configs, err := registry.Load()
	return err == nil && len(configs) > 0
}

// EphemeralReason names why a registration is not real, ongoing work, or ""
// when it is: its working_dir sits under a system temp location (/tmp,
// /private/tmp, /var/folders, /private/var/folders) or the folder no longer
// exists. Pure (the missing flag is passed in) so it is testable without disk.
func EphemeralReason(workingDir string, missing bool) string {
	if os.Getenv("COMMANDEM_TEMP_ATTENTION") == "1" {
		return ""
	}
	dir := filepath.Clean(workingDir)
	for _, root := range []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders"} {
		if dir == root || strings.HasPrefix(dir, root+"/") {
			return "temporary folder"
		}
	}
	if missing {
		return "missing folder"
	}
	return ""
}
