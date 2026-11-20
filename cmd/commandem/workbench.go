package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/registry"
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

	action, rest := "ls", []string(nil)
	if len(args) > 0 {
		action, rest = args[0], args[1:]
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
		return workbenchPrune(project, olderThan, apply, jsonOut)
	}

	base, code := workbenchBase(project)
	if base == nil {
		return code
	}
	repo := base.WorkingDir

	switch action {
	case "ls", "list":
		return workbenchList(base.Name, repo, jsonOut)
	case "new", "add":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench new <agent> [<project>]")
			return 2
		}
		return workbenchNew(base, rest[0])
	case "land":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench land <agent> [<project>]")
			return 2
		}
		push, _ := cmd.Flags().GetBool("push")
		rm, _ := cmd.Flags().GetBool("rm")
		return workbenchLand(base, rest[0], push, rm)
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
		return workbenchTake(base, rest[0], jsonOut)
	case "rm", "remove":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench rm <agent> [<project>]")
			return 2
		}
		return workbenchRemove(base, rest[0], force)
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown workbench action %q (ls|new|take|land|rm|prune).\n", action)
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

type workbenchListItem struct {
	Agent   string `json:"agent"`
	Branch  string `json:"branch"`
	Dir     string `json:"dir"`
	Trunk   string `json:"trunk"`
	Dirty   bool   `json:"dirty"`
	Ahead   int    `json:"ahead"`
	Behind  int    `json:"behind"`
	Summary string `json:"summary"`
	// Missing is true when the workbench's working directory was removed
	// out from under git (its admin record survives as "prunable"); Dir is
	// still populated so a caller can suggest `git worktree prune` without
	// a second lookup. Additive field -- an older consumer that ignores it
	// still sees every other field unchanged.
	Missing bool `json:"missing,omitempty"`
	// Reserved is the live take reservation ("reserved by pid N since T"),
	// empty when the slot is not reserved. Additive.
	Reserved string `json:"reserved,omitempty"`
	// Ports is the slot's recorded port block (additive; set when the
	// project's [workbench] section asks for ports).
	Ports *workbenchPorts `json:"ports,omitempty"`
}

// liveReservations reads (never writes) the project's reservations and maps
// slot -> reason for those still live against the slot's present state.
func liveReservations(baseName string, benches []workbench.State) map[string]string {
	held, _, err := reservationStore(baseName).Load()
	if err != nil || len(held) == 0 {
		return nil
	}
	byAgent := map[string]workbench.State{}
	for _, b := range benches {
		byAgent[b.Agent] = b
	}
	out := map[string]string{}
	now := time.Now()
	for _, r := range held {
		st, ok := byAgent[r.Slot]
		if !ok || st.Missing {
			continue
		}
		if v, why := workbench.DecideReservation(r, !st.Dirty, st.Ahead == 0, workbench.OwnerAlive(r), now, workbench.ReservationTTL, workbench.ReservationGrace); v == workbench.ReservationLive {
			out[r.Slot] = why
		}
	}
	return out
}

func workbenchList(project, repo string, jsonOut bool) int {
	benches, err := workbench.List(repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	reserved := liveReservations(project, benches)
	if jsonOut {
		items := make([]workbenchListItem, 0, len(benches))
		for _, b := range benches {
			items = append(items, workbenchListItem{
				Agent: b.Agent, Branch: b.Branch, Dir: b.Dir, Trunk: b.Trunk,
				Dirty: b.Dirty, Ahead: b.Ahead, Behind: b.Behind, Summary: b.Summary(),
				Missing: b.Missing, Reserved: reserved[b.Agent],
				Ports: workbenchPortsFor(project, b.Agent),
			})
		}
		return emitJSON(map[string]any{"project": project, "workbenches": items})
	}
	if len(benches) == 0 {
		fmt.Println("No agent workbenches. Create one with `commandem workbench new <agent>`.")
		return 0
	}
	for _, b := range benches {
		line := b.Summary()
		if why := reserved[b.Agent]; why != "" {
			line += "; " + why
		}
		fmt.Printf("%-14s %-16s %s\n", b.Agent, b.Branch, line)
		fmt.Printf("%-14s %s\n", "", b.Dir)
		if p := workbenchPortsFor(project, b.Agent); p != nil {
			fmt.Printf("%-14s ports %d-%d\n", "", p.Start, p.Start+p.Count-1)
		}
	}
	return 0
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
	cache.Invalidate()
	return dir, branch, nil
}

func workbenchNew(base *registry.ProjectConfig, agent string) int {
	dir, branch, err := createWorkbench(base, agent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	name := workbench.ProjectFor(base.Name, agent)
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

// workbenchLand lands agent's workbench onto trunk. When rm is set, a
// successful (or already-in-sync) land is followed by removal through the
// SAME safety path as `workbench rm` -- see landRemoveIfRequested -- so a
// per-task workbench doesn't linger once its work has reached trunk.
func workbenchLand(base *registry.ProjectConfig, agent string, push, rm bool) int {
	squadronCoordinatorBeat() // the coordinator landing is alive; best-effort, silent
	repo := base.WorkingDir
	st, code := workbenchState(repo, agent)
	if st == nil {
		return code
	}
	primary, err := workbench.PrimaryDir(repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	act, err := workbench.DecideLand(*st)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if act.NoOp {
		fmt.Printf("commandem: %s is already in sync with %s; nothing to land.\n", st.Branch, st.Trunk)
		return landRemoveIfRequested(base, agent, rm)
	}
	landed, mergeOutput, err := workbench.Land(*st, primary, act)
	if err != nil {
		if strings.TrimSpace(mergeOutput) != "" {
			fmt.Println(strings.TrimSpace(mergeOutput))
		}
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if landed == 0 {
		fmt.Printf("commandem: %s caught up to %s (nothing of its own to land).\n", st.Branch, st.Trunk)
		return landRemoveIfRequested(base, agent, rm)
	}
	fmt.Printf("commandem: landed %d commit(s) from %s onto %s; divergence is back to zero.\n",
		landed, st.Branch, st.Trunk)
	// Relay whatever the ff-merge (and, in the primary checkout, its
	// post-merge -> post-commit installer) printed to stdout. Previously
	// discarded entirely (internal/workbench/git.go), so "make install
	// FAILED" reached the user only via an osascript notification -- see
	// the Land doc comment.
	if trimmed := strings.TrimSpace(mergeOutput); trimmed != "" {
		fmt.Println(trimmed)
	}
	if push {
		if err := workbench.Push(primary, st.Trunk); err != nil {
			// The land SUCCEEDED; only publishing failed. Say so precisely so
			// nobody re-lands work that is already on local trunk. Deliberately
			// return before any --rm removal: a workbench whose trunk commits
			// failed to publish is safer kept around to retry the push from.
			fmt.Fprintf(os.Stderr, "commandem: landed locally, but push failed: %v\n", err)
			return 1
		}
		fmt.Printf("commandem: pushed %s.\n", st.Trunk)
	}
	return landRemoveIfRequested(base, agent, rm)
}

// landRemoveIfRequested is `land --rm`'s tail. It RE-OBSERVES the workbench
// fresh (the pre-land State is stale: Land just changed Ahead/Behind) and
// removes it through removeWorkbenchState with force=false -- the exact same
// safety path `workbench rm` uses, never a forced discard. If anything about
// the freshly-observed workbench still looks unsafe (DecideRemove refuses),
// this refuses too and leaves the workbench exactly as it is; it never
// attempts removal at all when land itself failed, because the caller only
// reaches here after a successful (or already-in-sync) land.
func landRemoveIfRequested(base *registry.ProjectConfig, agent string, rm bool) int {
	if !rm {
		return 0
	}
	fresh, code := workbenchState(base.WorkingDir, agent)
	if fresh == nil {
		return code
	}
	if err := removeWorkbenchState(base, agent, fresh, false); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: landed, but --rm could not remove it: %v\n", err)
		return 1
	}
	cache.Invalidate()
	fmt.Printf("commandem: removed workbench %q (%s) after landing.\n",
		workbench.ProjectFor(base.Name, agent), fresh.Branch)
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

func workbenchRemove(base *registry.ProjectConfig, agent string, force bool) int {
	repo := base.WorkingDir
	// A reservation never outlives `rm` of its slot, even when the folder is
	// already gone and the removal below takes a dead-entry path.
	defer func() {
		if err := reservationStore(base.Name).Clear(workbench.Slugify(agent)); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: could not clear the reservation for %s: %v\n", agent, err)
		}
	}()
	st := missingWorkbench(repo, agent)
	code := 0
	if st == nil {
		st, code = workbenchState(repo, agent)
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
	if err := removeWorkbenchState(base, agent, st, force); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cache.Invalidate()
	fmt.Printf("commandem: removed workbench %q (%s).\n", workbench.ProjectFor(base.Name, agent), st.Branch)
	return 0
}

// removeWorkbenchState is the ONE path that discards a workbench: DecideRemove's
// safety check, then the worktree/branch removal, then the registry entry.
// Shared by `workbench rm`, `land --rm`, and `workbench prune --apply` so
// there is exactly one place that can delete a workbench's files.
func removeWorkbenchState(base *registry.ProjectConfig, agent string, st *workbench.State, force bool) error {
	if st.Missing {
		// Folder already deleted outside `workbench rm`: nothing to lose on
		// disk. Prune git's record, keep an unmerged branch, drop the entry.
		kept, err := workbench.RemoveMissing(base.WorkingDir, st.Branch)
		if err != nil {
			return err
		}
		if kept {
			fmt.Fprintf(os.Stderr, "commandem: kept branch %s (not fully merged); delete it by hand if it is not needed.\n", st.Branch)
		}
	} else {
		if err := workbench.DecideRemove(*st, force); err != nil {
			return err
		}
		workbenchEnvTeardown(base, agent, st)
		if err := workbench.Remove(base.WorkingDir, st.Dir, st.Branch, force); err != nil {
			return err
		}
	}
	_ = workbenchEnvStore().Forget(base.Name, agent)
	if err := workbench.ConfirmRemoved(st.Dir); err != nil {
		return err
	}
	// A removed slot cannot stay reserved (best-effort: a stale record for a
	// missing slot is also dropped by the next take).
	if err := reservationStore(base.Name).Clear(workbench.Slugify(agent)); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: could not clear the reservation for %s: %v\n", agent, err)
	}
	name := workbench.ProjectFor(base.Name, agent)
	if _, err := registry.Remove(name); err != nil {
		if errors.Is(err, registry.ErrNotRegistered) {
			// Already absent -- e.g. a concurrent `commandem remove`/doctor
			// sweep, or a prior --rm attempt that got this far before
			// failing elsewhere. The worktree/branch removal above already
			// succeeded and the registry now holds exactly the state we
			// wanted (no entry), so this is success, not a failure to
			// report upward; log it so it's still visible, not silent.
			fmt.Fprintf(os.Stderr, "commandem: registry entry %q was already absent.\n", name)
			return nil
		}
		return fmt.Errorf("worktree removed but registry entry %q remains: %w", name, err)
	}
	return nil
}

// workbenchState finds one agent's workbench, or explains that it doesn't exist.
func workbenchState(repo, agent string) (*workbench.State, int) {
	b, err := workbench.Lookup(repo, agent)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	if b != nil {
		return b, 0
	}
	fmt.Fprintf(os.Stderr, "commandem: no workbench for %q; create it with `commandem workbench new %s`.\n", agent, agent)
	return nil, 1
}
