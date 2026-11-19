package main

// `commandem workbench take <provider> <project>` hands out a free slot from
// a small per-provider pool (<provider>-1..N) instead of one workbench per
// task (trigger 2026-11-12: 102 registered workbenches, 66 with deleted
// folders). A slot is free when it has no uncommitted changes, no commits
// missing from trunk, and no running process with its cwd inside. A free slot
// is brought to trunk (fast-forward only; never a reset) and its path is
// printed. A new one is created only while fewer than N exist.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

const (
	defaultWorkbenchPool = 4
	maxWorkbenchPool     = 16
)

func workbenchPoolSize() int {
	if p, err := support.LoadPreferences(); err == nil && p.WorkbenchPoolSize >= 1 {
		if p.WorkbenchPoolSize > maxWorkbenchPool {
			return maxWorkbenchPool
		}
		return p.WorkbenchPoolSize
	}
	return defaultWorkbenchPool
}

type takeResult struct {
	Project  string `json:"project"`
	Provider string `json:"provider"`
	Agent    string `json:"agent"`
	Dir      string `json:"dir"`
	Branch   string `json:"branch"`
	Created  bool   `json:"created"`
	PoolSize int    `json:"pool_size"`
	Advanced int    `json:"advanced_commits,omitempty"`
	// ReservedUntil is when the hand-out's reservation lapses at the latest
	// (RFC 3339). Additive.
	ReservedUntil string `json:"reserved_until,omitempty"`
	// Env reports the [workbench] environment (ports, copied names, setup).
	// Additive; absent when the project has no [workbench] section.
	Env *envOutcome `json:"env,omitempty"`
}

// reservationStore is the per-project reservation file under the support dir.
func reservationStore(baseName string) workbench.Reservations {
	return workbench.Reservations{Path: filepath.Join(support.Dir(), "workbench-reservations", workbench.Slugify(baseName)+".json")}
}

// workbenchTake serialises the whole take decision under a per-project lock
// and records a reservation for the slot it hands out, so two callers racing
// the same moment can never be given one slot (2026-11-12). See
// internal/workbench/reserve.go.
func workbenchTake(base *registry.ProjectConfig, provider string, jsonOut bool) int {
	prov := workbench.Slugify(provider)
	if prov == "" {
		fmt.Fprintln(os.Stderr, "commandem: workbench take needs a provider name, e.g. `claude`.")
		return 2
	}
	store := reservationStore(base.Name)
	code := 1
	var handed *takeResult
	err := store.WithLock(workbench.TakeLockWait, func() error {
		// The fast environment steps (ports, copy) run under the lock; setup
		// can take minutes, so it runs after the lock is released. The slot is
		// already reserved by then.
		code = workbenchTakeLocked(base, prov, store, jsonOut, func(r takeResult) int {
			r.Env = workbenchEnvPrepare(base, r.Agent, r.Dir)
			handed = &r
			return 0
		})
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if code == 0 && handed != nil {
		workbenchEnvSetup(base, handed.Agent, handed.Dir, handed.Env)
		return emitTake(*handed, jsonOut)
	}
	return code
}

// workbenchRelease clears one slot's reservation explicitly.
func workbenchRelease(base *registry.ProjectConfig, slot string) int {
	slot = workbench.Slugify(slot)
	if slot == "" {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench take --release <slot> [<project>]")
		return 2
	}
	if err := reservationStore(base.Name).Clear(slot); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "commandem: released any reservation on %s.\n", slot)
	return 0
}

func workbenchTakeLocked(base *registry.ProjectConfig, prov string, store workbench.Reservations, jsonOut bool, emit func(takeResult) int) int {
	repo := base.WorkingDir
	size := workbenchPoolSize()

	cwds, invErr := workbench.RunningCwdsChecked(context.Background())
	if invErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: process inventory unavailable; cannot tell whether a slot is in use: %v\n", invErr)
		return 1
	}
	benches, err := workbench.List(repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	byAgent := map[string]workbench.State{}
	for _, b := range benches {
		byAgent[b.Agent] = b
	}
	held, _, rerr := store.Load()
	if rerr != nil {
		if errors.Is(rerr, workbench.ErrReservationsNewer) {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", rerr)
		} else {
			fmt.Fprintf(os.Stderr, "commandem: cannot read workbench reservations: %v\n", rerr)
		}
		return 1
	}
	now := time.Now()
	resByAgent := map[string]workbench.Reservation{}
	for _, r := range held {
		resByAgent[r.Slot] = r
	}
	dirty := false // reservations changed by this decision
	// settle applies the reservation rules for one slot and reports a reason
	// when the slot is still reserved for another taker.
	settle := func(agent string, st workbench.State, exists bool) string {
		r, has := resByAgent[agent]
		if !has {
			return ""
		}
		if !exists || st.Missing {
			delete(resByAgent, agent)
			dirty = true
			return ""
		}
		v, why := workbench.DecideReservation(r, !st.Dirty, st.Ahead == 0, workbench.OwnerAlive(r), now, workbench.ReservationTTL, workbench.ReservationGrace)
		if v == workbench.ReservationLive {
			return why
		}
		delete(resByAgent, agent)
		dirty = true
		return ""
	}
	flush := func() error {
		if !dirty {
			return nil
		}
		out := make([]workbench.Reservation, 0, len(resByAgent))
		for _, r := range resByAgent {
			out = append(out, r)
		}
		return store.Save(out)
	}
	ownerPID, ownerStart, ownerKnown := workbench.DiscoverOwner()
	// reserve records the hand-out BEFORE the lock is released.
	reserve := func(agent string, r *takeResult) bool {
		rec := workbench.Reservation{Slot: agent, PID: ownerPID, PIDStart: ownerStart, Caller: os.Getpid(), OwnerKnown: ownerKnown, At: now.UTC()}
		resByAgent[agent] = rec
		dirty = true
		if err := flush(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot record the slot reservation: %v\n", err)
			return false
		}
		r.ReservedUntil = rec.Until(workbench.ReservationTTL).UTC().Format(time.RFC3339)
		return true
	}

	var why []string
	firstAbsent := 0
	for i := 1; i <= size; i++ {
		agent := fmt.Sprintf("%s-%d", prov, i)
		st, ok := byAgent[agent]
		if ok && st.Missing {
			// Folder deleted out from under git: clear the dead record so the
			// slot can be recreated. An unmerged branch is kept and the slot
			// skipped rather than overwritten.
			kept, rerr := workbench.RemoveMissing(repo, st.Branch)
			if rerr != nil || kept {
				why = append(why, fmt.Sprintf("%s: folder gone, branch %s has unmerged commits", agent, st.Branch))
				continue
			}
			_, _ = registry.Remove(workbench.ProjectFor(base.Name, agent))
			ok = false
		}
		if reason := settle(agent, st, ok); reason != "" {
			why = append(why, agent+": "+reason)
			continue
		}
		if !ok {
			if firstAbsent == 0 {
				firstAbsent = i
			}
			continue
		}
		switch {
		case st.Dirty:
			why = append(why, agent+": uncommitted changes")
		case st.Ahead > 0:
			why = append(why, fmt.Sprintf("%s: %d commit(s) not landed", agent, st.Ahead))
		case workbench.IsBusy(st.Dir, cwds):
			why = append(why, agent+": a running process is inside it")
		default:
			advanced := 0
			if st.Behind > 0 {
				if err := workbench.FastForward(st.Dir, st.Trunk); err != nil {
					why = append(why, fmt.Sprintf("%s: could not bring to %s: %v", agent, st.Trunk, err))
					continue
				}
				advanced = st.Behind
			}
			res := takeResult{
				Project: workbench.ProjectFor(base.Name, agent), Provider: prov, Agent: agent,
				Dir: st.Dir, Branch: st.Branch, PoolSize: size, Advanced: advanced,
			}
			if !reserve(agent, &res) {
				return 1
			}
			squadronJoinOnTake(base.Name, res)
			return emit(res)
		}
	}

	if firstAbsent > 0 {
		agent := fmt.Sprintf("%s-%d", prov, firstAbsent)
		dir, branch, cerr := createWorkbench(base, agent)
		if cerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", cerr)
			return 1
		}
		res := takeResult{
			Project: workbench.ProjectFor(base.Name, agent), Provider: prov, Agent: agent,
			Dir: dir, Branch: branch, Created: true, PoolSize: size,
		}
		if !reserve(agent, &res) {
			return 1
		}
		squadronJoinOnTake(base.Name, res)
		return emit(res)
	}
	if err := flush(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: cannot update workbench reservations: %v\n", err)
	}

	fmt.Fprintf(os.Stderr, "commandem: all %d %s workbench slot(s) for %s are in use or reserved:\n", size, prov, base.Name)
	for _, w := range why {
		fmt.Fprintf(os.Stderr, "  %s\n", w)
	}
	fmt.Fprintln(os.Stderr, "Land or finish one (`commandem workbench land <slot>`), then take again. A reservation lapses on its own (owner gone, or 30 minutes untouched); clear one now with `commandem workbench take --release <slot>`. Raise the pool with `commandem prefs --set workbench_pool_size N`.")
	return 1
}

func emitTake(r takeResult, jsonOut bool) int {
	if jsonOut {
		return emitJSON(map[string]any{"take": r})
	}
	verb := "reusing"
	if r.Created {
		verb = "created"
	}
	fmt.Fprintf(os.Stderr, "commandem: %s workbench %s (%s, pool of %d).\n", verb, r.Project, strings.TrimPrefix(r.Branch, workbench.BranchPrefix), r.PoolSize)
	if r.Advanced > 0 {
		fmt.Fprintf(os.Stderr, "commandem: brought %s up to trunk (%d commit(s)).\n", r.Agent, r.Advanced)
	}
	reportEnv(r.Env)
	fmt.Println(r.Dir)
	return 0
}
