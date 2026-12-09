package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/spf13/cobra"
)

// cmdWorkbench manages durable per-agent git worktrees. See the package doc
// in internal/workbench for the causal chain; the short version is that two
// agents on one checkout collide on the per-project agent lock AND on
// pre-commit's stash, and a separate worktree fixes both by construction.
//
// `land` is the verb that keeps this trunk-based: it returns the agent branch
// to EQUAL trunk every time, so a workbench never accumulates into a
// long-lived divergent branch.
func cmdWorkbench(cmd *cobra.Command, args []string) int {
	force, _ := cmd.Flags().GetBool("force")
	jsonOut, _ := cmd.Flags().GetBool("json")
	keepWork, _ := cmd.Flags().GetBool("keep-work")
	readyFile, _ := cmd.Flags().GetString("ready")

	action, rest := "ls", []string(nil)
	if len(args) > 0 {
		action, rest = args[0], args[1:]
	}

	if cmd.Flags().Changed("ready") && action != "land" {
		fmt.Fprintln(os.Stderr, "commandem: --ready requires workbench land.")
		return 2
	}
	var states []wblease.State
	for _, state := range []wblease.State{wblease.Landed, wblease.Abandoned, wblease.Stale} {
		if enabled, _ := cmd.Flags().GetBool(string(state)); enabled {
			states = append(states, state)
		}
	}
	if len(states) > 0 && action != "ls" && action != "list" {
		fmt.Fprintln(os.Stderr, "commandem: lease state filters require workbench ls.")
		return 2
	}
	if keepWork && (force || (action != "rm" && action != "remove" && action != "prune")) {
		fmt.Fprintln(os.Stderr, "commandem: --keep-work requires workbench rm or prune and cannot be combined with --force.")
		return 2
	}

	// Project scoping is a trailing POSITIONAL, never --project (the CLI
	// convention, enforced by TestFlagNamingConventions): `ls [<pattern>]`
	// and `<action> <agent> [<pattern>]`. Absent, it is the project whose
	// working_dir contains the cwd. `prune` takes NO agent positional (like
	// `ls`) -- its scope is every agent workbench under one project, or
	// (pattern absent) every project's.
	want := 1
	if action == "ls" || action == "list" || action == "prune" {
		want = 0
	}
	release, _ := cmd.Flags().GetString("release")
	if action == "take" && release != "" {
		want = 0 // `take --release <slot> [<pattern>]`: no provider positional
	}
	project := ""
	if len(rest) > want {
		project = rest[want]
		rest = rest[:want]
	}

	// `prune` is the one action that is meaningful with NO project at all
	// (it then covers every registered project's workbenches), so it
	// resolves its own scope instead of going through workbenchBase, which
	// hard-errors when an empty pattern can't be inferred from the cwd.
	if action == "prune" {
		apply, _ := cmd.Flags().GetBool("apply")
		olderThan, _ := cmd.Flags().GetString("older-than")
		return workbenchPrune(project, olderThan, apply, keepWork, jsonOut)
	}

	if action == "owns" {
		if len(rest) != 0 || project != "" {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench owns [--dir <tree>] [--json]")
			return 2
		}
		return workbenchOwns(cmd, jsonOut)
	}

	base, code := workbenchBase(project)
	if base == nil {
		return code
	}

	switch action {
	case "ls", "list":
		return workbenchList(base.Name, base.WorkingDir, jsonOut, states...)
	case "new", "add":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench new <agent> [<project>]")
			return 2
		}
		return workbenchNew(cmd, base, rest[0])
	case "land":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench land <agent> [<project>]")
			return 2
		}
		push, _ := cmd.Flags().GetBool("push")
		rm, _ := cmd.Flags().GetBool("rm")
		return workbenchLand(base, rest[0], push, rm, readyFile)
	case "take":
		if release != "" {
			if len(rest) != 0 {
				fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench take --release <slot> [<project>]")
				return 2
			}
			return workbenchRelease(base, release)
		}
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench take <provider> [<project>]")
			return 2
		}
		return workbenchTake(cmd, base, rest[0], jsonOut)
	case "claim":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench claim <slot> [<project>] [--json]")
			return 2
		}
		return workbenchClaim(cmd, base, rest[0], jsonOut)
	case "rm", "remove":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench rm <agent> [<project>]")
			return 2
		}
		return workbenchRemove(base, rest[0], force, keepWork, jsonOut)
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown workbench action %q (ls|new|take|claim|owns|land|rm|prune).\n", action)
		return 2
	}
}

// workbenchBase resolves the repo the workbenches belong to: an explicit
// trailing positional pattern, else the project whose working_dir contains
// the cwd.
func workbenchBase(pattern string) (*registry.ProjectConfig, int) {
	if pattern != "" {
		return resolveConfig(pattern)
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	best := -1
	for i, c := range configs {
		if c.WorkingDir != "" && strings.HasPrefix(cwd+string(filepath.Separator), c.WorkingDir+string(filepath.Separator)) {
			if best < 0 || len(c.WorkingDir) > len(configs[best].WorkingDir) {
				best = i
			}
		}
	}
	if best < 0 {
		fmt.Fprintln(os.Stderr, "commandem: not inside a registered project; pass the project as an argument, e.g. `commandem workbench ls <project>`.")
		return nil, 2
	}
	return &configs[best], 0
}

func workbenchList(project, repo string, jsonOut bool, states ...wblease.State) int {
	if err := workbench.WriteList(os.Stdout, project, repo, reservationStore(project), workbenchEnvStore(), workbenchLeaseViews(time.Now()), states, jsonOut); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return 0
}

func workbenchLeaseViews(now time.Time) workbench.LeaseViews {
	ledger, _ := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	prefs, _ := support.LoadPreferencesReadOnly()
	return workbench.NewLeaseViews(wblease.Default(), ledger, admiralProcessMatches, prefs.LaneLiveMinutes, now)
}

// agentWorkbenchConfig resolves an agent's durable worktree while retaining
// the base project as the UI/session-preference identity. The returned config
// is deliberately ephemeral: the workbench is registered separately for fleet
// visibility, but chat and sessions need only its name and working directory.
func agentWorkbenchConfig(base registry.ProjectConfig, agent string) (*registry.ProjectConfig, error) {
	b, err := workbench.Lookup(base.WorkingDir, agent)
	if err != nil {
		return nil, err
	}
	if b != nil {
		cfg := base
		cfg.Name = workbench.ProjectFor(base.Name, agent)
		cfg.WorkingDir = b.Dir
		cfg.Agent = agent
		return &cfg, nil
	}
	return nil, fmt.Errorf("no workbench for %q; create it with `commandem workbench new %s %s`", agent, agent, base.Name)
}

// createWorkbench makes one workbench: worktree on agent/<agent>, registered
// as its own project. Shared by `workbench new` and `workbench take`.
func createWorkbench(base *registry.ProjectConfig, agent string) (dir, branch string, err error) {
	repo := base.WorkingDir
	dir = workbench.DirFor(repo, base.Name, agent)
	branch = workbench.BranchFor(agent)
	name := workbench.ProjectFor(base.Name, agent)

	if _, serr := os.Stat(dir); serr == nil {
		return "", "", fmt.Errorf("%s already exists; `commandem workbench ls` to inspect it", dir)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", "", err
	}
	if err := workbench.Create(repo, dir, branch); err != nil {
		return "", "", err
	}

	// Register the worktree as its OWN project. This is the point of the
	// exercise: the agent lock keys on working_dir, so a distinct entry is
	// what gives this agent a slot of its own. It is written directly rather
	// than via `commandem add`, which reads the in-repo manifest name and
	// would REPOINT the base project's entry at the worktree.
	//
	// Checks and commands are deliberately blank: the base project already
	// owns them, and duplicating them would double every check and alert.
	if _, err := registry.Register(registry.ProjectConfig{
		Name:       name,
		WorkingDir: dir,
		IconEmoji:  "🔧",
		Agent:      agent,
		Tags:       []string{workbench.Tag},
	}); err != nil {
		return dir, branch, fmt.Errorf("worktree created but registration failed: %w", err)
	}
	home, homeErr := os.UserHomeDir()
	if homeErr == nil {
		homeErr = workbench.RecordOwnWorkbench(support.Dir(), home, repo, dir)
	}
	if homeErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: workbench registered, but its write-policy identity could not be recorded: %v\n", homeErr)
	}
	cache.Invalidate()
	return dir, branch, nil
}

func workbenchNew(cmd *cobra.Command, base *registry.ProjectConfig, agent string) int {
	dir, branch, err := createWorkbench(base, agent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	name := workbench.ProjectFor(base.Name, agent)
	// A slot made by `new` is owned from the start: without a lease `ls`
	// could only call it free or unknown (Mission m-8d15bb06).
	if err := writeSlotLease(cmd, base, workbench.Slugify(agent), nil); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: workbench created, but its lease was not recorded: %v\n", err)
	}
	envOut := workbenchEnvPrepare(base, agent, dir)
	workbenchEnvSetup(base, agent, dir, envOut)
	reportEnv(envOut)
	fmt.Printf("commandem: workbench %q ready.\n", name)
	fmt.Printf("  dir     %s\n", dir)
	fmt.Printf("  branch  %s\n", branch)
	fmt.Println("  Its own lock key, index and working files, so it cannot")
	fmt.Println("  contend with the main checkout or split a pre-commit stash.")
	fmt.Printf("  Land it often: commandem workbench land %s\n", agent)
	return 0
}

func workbenchLand(base *registry.ProjectConfig, agent string, push, rm bool, readyFile string) int {
	project, err := workbenchWindowProject(base)
	if err == nil {
		err = checkWriteWindow(project)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: land refused: %v\n", err)
		return 1
	}
	squadronCoordinatorBeat() // the coordinator landing is alive; best-effort, silent
	if benches, lerr := workbench.ListFor(base.WorkingDir, base.Name); lerr == nil {
		backfillOwnWorkbenches(base.WorkingDir, benches)
	}
	var remove func(*workbench.State) error
	if rm {
		remove = func(fresh *workbench.State) error {
			if err := removeWorkbenchState(base, agent, fresh, false); err != nil {
				return err
			}
			cache.Invalidate()
			return nil
		}
	}
	leases := wblease.Default()
	baseSlug, slot := workbench.Slugify(base.Name), workbench.Slugify(agent)
	original, leaseErr := leases.Read(baseSlug, base.Name, slot)
	afterLand := func() {
		err := leaseErr
		if original != nil && err == nil {
			clear := ""
			err = leases.UpdateProgress(baseSlug, *original, wblease.Progress{Blocked: &clear, Touch: true}, time.Now())
		}
		if err != nil {
			log.Warnf("workbench: landed locally but lease for %s could not be updated: %v", slot, err)
		}
	}
	review := func(state workbench.State, source, result workbench.LandingRefs, refsErr error) {
		recordWorkbenchLandingReview(base.Name, state, original, readyFile, source, result, refsErr)
	}
	if err := workbench.LandAndReport(os.Stdout, base.Name, base.WorkingDir, agent, push, afterLand, remove, review, func() error { return checkWriteWindow(project) }); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return 0
}

// missingWorkbench finds an agent's workbench whose folder is already gone
// (Lookup deliberately errors on those so chat never opens one; removal is
// the one caller that wants them).
func missingWorkbench(repo, agent string) *workbench.State {
	if _, err := workbench.Lookup(repo, agent); err == nil {
		return nil
	}
	benches, err := workbench.List(repo)
	if err != nil {
		return nil
	}
	for i := range benches {
		if benches[i].Missing && benches[i].Agent == workbench.Slugify(agent) {
			return &benches[i]
		}
	}
	return nil
}

func workbenchRemove(base *registry.ProjectConfig, agent string, force, keepWork, jsonOut bool) int {
	repo := base.WorkingDir
	// A reservation never outlives `rm` of its slot, even when the folder is
	// already gone and the removal below takes a dead-entry path.
	if !keepWork {
		defer func() {
			if err := reservationStore(base.Name).Clear(workbench.Slugify(agent)); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: could not clear the reservation for %s: %v\n", agent, err)
			}
		}()
	}
	st := missingWorkbench(repo, agent)
	code := 0
	if st == nil {
		st, code = workbenchSlotState(base, agent)
	}
	if st == nil && keepWork {
		return code
	}
	if st == nil {
		// git no longer knows it, but a dead registry entry may remain.
		name := workbench.ProjectFor(base.Name, agent)
		if cfgs, err := registry.Load(); err == nil {
			for _, c := range cfgs {
				if c.Name == name && workbench.IsTagged(c.Tags) {
					if _, serr := os.Lstat(c.WorkingDir); os.IsNotExist(serr) {
						if _, rerr := registry.Remove(name); rerr != nil {
							fmt.Fprintf(os.Stderr, "commandem: %v\n", rerr)
							return 1
						}
						cache.Invalidate()
						fmt.Printf("commandem: removed dead registry entry %q (folder already gone).\n", name)
						return 0
					} else {
						fmt.Fprintf(os.Stderr, "commandem: workbench directory remains or cannot be inspected at %s, but Git no longer recognizes it; registry entry %q retained; inspect the leftover before retrying.\n", c.WorkingDir, name)
						return 1
					}
				}
			}
		}
		return code
	}
	kept, err := removeWorkbenchStateWithKeep(base, agent, st, force, keepWork, true)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cache.Invalidate()
	project := workbench.ProjectFor(base.Name, agent)
	if keepWork && jsonOut {
		result := map[string]any{"project": project, "agent": agent, "branch": st.Branch, "removed": true}
		if kept.Branch != "" {
			result["kept_branch"], result["kept_head"] = kept.Branch, kept.Head
		}
		return emitJSON(map[string]any{"workbench": result})
	}
	if kept.Branch != "" {
		fmt.Printf("commandem: kept work on %s (%s).\n", kept.Branch, kept.Head)
	}
	branchLabel := st.Branch
	if branchLabel == "" {
		branchLabel = "detached HEAD"
	}
	fmt.Printf("commandem: removed workbench %q (%s).\n", project, branchLabel)
	return 0
}

// removeWorkbenchState is the ONE path that discards a workbench: DecideRemove's
// safety check, then the worktree/branch removal, then the registry entry.
// Shared by `workbench rm`, `land --rm`, and `workbench prune --apply` so
// there is exactly one place that can delete a workbench's files.
func removeWorkbenchState(base *registry.ProjectConfig, agent string, st *workbench.State, force bool) error {
	_, err := removeWorkbenchStateWithKeep(base, agent, st, force, false, false)
	return err
}

func removeWorkbenchStateWithKeep(base *registry.ProjectConfig, agent string, st *workbench.State, force, keepWork, asOwner bool) (workbench.KeptWork, error) {
	leases := wblease.Default()
	baseSlug, slot := workbench.Slugify(base.Name), workbench.Slugify(agent)
	original, leaseErr := leases.Read(baseSlug, base.Name, slot)
	var kept workbench.KeptWork
	if keepWork {
		if leaseErr != nil {
			return kept, fmt.Errorf("cannot verify workbench lease: %w", leaseErr)
		}
		var err error
		kept, err = keepAndRemoveWorkbench(base, agent, st, asOwner)
		if err != nil {
			return kept, err
		}
		// Second chance after the worktree is gone: a leftover agent/<slot>
		// still blocks the next take. A ref already retired above is a no-op.
		if _, err = workbench.RetireSlotBranch(base.WorkingDir, *st, time.Now()); err != nil {
			return kept, fmt.Errorf("workbench removed but slot branch remains: %w", err)
		}
	} else if st.Missing {
		// Folder already deleted outside `workbench rm`: nothing to lose on
		// disk. Prune git's record, keep an unmerged branch, drop the entry.
		branchKept, err := workbench.RemoveMissing(base.WorkingDir, st.Branch)
		if err != nil {
			return kept, err
		}
		if branchKept {
			fmt.Fprintf(os.Stderr, "commandem: kept branch %s (not fully merged); delete it by hand if it is not needed.\n", st.Branch)
		}
	} else {
		if err := workbench.DecideRemove(*st, force); err != nil {
			return kept, err
		}
		workbenchEnvTeardown(base, agent, st)
		if err := workbench.Remove(base.WorkingDir, st.Dir, st.Branch, force); err != nil {
			return kept, err
		}
	}
	if err := workbench.ConfirmRemoved(st.Dir); err != nil {
		return kept, err
	}
	_ = workbenchEnvStore().Forget(base.Name, agent)
	if leaseErr == nil && original != nil {
		leaseErr = leases.DeleteTake(baseSlug, *original)
	}
	if leaseErr != nil {
		log.Warnf("workbench: removed slot %s but could not clear its lease: %v", slot, leaseErr)
	}
	// A removed slot cannot stay reserved (best-effort: a stale record for a
	// missing slot is also dropped by the next take).
	if err := reservationStore(base.Name).Clear(workbench.Slugify(agent)); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: could not clear the reservation for %s: %v\n", agent, err)
	}
	name := workbenchRegistryName(base, agent, st.Dir)
	if _, err := registry.Remove(name); err != nil {
		if errors.Is(err, registry.ErrNotRegistered) {
			// Already absent -- e.g. a concurrent `commandem remove`/doctor
			// sweep, or a prior --rm attempt that got this far before
			// failing elsewhere. The worktree/branch removal above already
			// succeeded and the registry now holds exactly the state we
			// wanted (no entry), so this is success, not a failure to
			// report upward; log it so it's still visible, not silent.
			fmt.Fprintf(os.Stderr, "commandem: registry entry %q was already absent.\n", name)
			return kept, nil
		}
		return kept, fmt.Errorf("worktree removed but registry entry %q remains: %w", name, err)
	}
	return kept, nil
}

// workbenchSlotState is workbenchState that also resolves a reused pool slot
// by its folder (see workbench.LookupSlot).
func workbenchSlotState(base *registry.ProjectConfig, agent string) (*workbench.State, int) {
	b, err := workbench.LookupSlot(base.WorkingDir, base.Name, agent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	if b == nil {
		fmt.Fprintf(os.Stderr, "commandem: no workbench for %q; create it with `commandem workbench new %s`.\n", agent, agent)
		return nil, 1
	}
	return b, 0
}

// workbenchRegistryName is the registry entry for the workbench at dir: the
// tagged entry whose folder is dir (a reused slot registers under its task
// branch name), else the agent-derived name.
func workbenchRegistryName(base *registry.ProjectConfig, agent, dir string) string {
	if cfgs, err := registry.Load(); err == nil && dir != "" {
		want, _ := filepath.EvalSymlinks(dir)
		for _, c := range cfgs {
			if !workbench.IsTagged(c.Tags) || c.WorkingDir == "" {
				continue
			}
			got, _ := filepath.EvalSymlinks(c.WorkingDir)
			if filepath.Clean(c.WorkingDir) == filepath.Clean(dir) || (got != "" && got == want) {
				return c.Name
			}
		}
	}
	return workbench.ProjectFor(base.Name, agent)
}

// workbenchState finds one agent's workbench, or explains that it doesn't exist.
func workbenchState(repo, agent string) (*workbench.State, int) {
	b, err := workbench.LookupRequired(repo, agent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	return b, 0
}

// backfillOwnWorkbenches records write-policy provenance for pool slots made
// before provenance existed. Best-effort and silent: a slot that cannot be
// verified simply keeps asking.
func backfillOwnWorkbenches(repo string, benches []workbench.State) {
	if home, err := os.UserHomeDir(); err == nil {
		workbench.BackfillOwnWorkbenches(support.Dir(), home, repo, benches)
	}
}
