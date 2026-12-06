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
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/spf13/cobra"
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
	// Squadron is the squadron the lane was enrolled in at hand-out (the
	// project's single open one, or COMMANDEM_SQUADRON). OutsideSquadron is
	// true when none applied. Both additive.
	Squadron        string `json:"squadron,omitempty"`
	OutsideSquadron bool   `json:"outside_squadron,omitempty"`
	// KeptBranch names the keep/ branch that received a landed slot's leftover
	// files before it was reset to trunk. Additive.
	KeptBranch string `json:"kept_branch,omitempty"`
}

// reservationStore is the per-project reservation file under the support dir.
func reservationStore(baseName string) workbench.Reservations {
	return workbench.Reservations{Path: filepath.Join(support.Dir(), "workbench-reservations", workbench.Slugify(baseName)+".json")}
}

// workbenchTake serialises the whole take decision under a per-project lock
// and records the reservation and lease before handing out a slot. Two
// callers racing the same moment can never be given one slot. See
// internal/workbench/reserve.go.
func workbenchTake(cmd *cobra.Command, base *registry.ProjectConfig, provider string, jsonOut bool) int {
	prov := workbench.Slugify(provider)
	if prov == "" {
		fmt.Fprintln(os.Stderr, "commandem: workbench take needs a provider name, e.g. `claude`.")
		return 2
	}
	if err := checkStaffBuildAdmission(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: workbench take: %v\n", err)
		return 1
	}
	store := reservationStore(base.Name)
	lease := takeLeaseMetadata(cmd, base.Name, prov)
	code := 1
	var handed *takeResult
	err := store.WithLock(workbench.TakeLockWait, func() error {
		// The fast environment steps (ports, copy) run under the lock; setup
		// can take minutes, so it runs after the lock is released. The slot is
		// already reserved by then.
		code = workbenchTakeLocked(base, prov, store, lease, func(r takeResult) int {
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

// workbenchRelease clears one slot's reservation and owner lease.
func workbenchRelease(base *registry.ProjectConfig, slot string) int {
	slot = workbench.Slugify(slot)
	if slot == "" {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench take --release <slot> [<project>]")
		return 2
	}
	store := reservationStore(base.Name)
	if err := store.WithLock(workbench.TakeLockWait, func() error {
		return releaseWorkbenchLocked(base, store, slot)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "commandem: released any reservation and owner lease on %s.\n", slot)
	return 0
}

func releaseWorkbenchLocked(base *registry.ProjectConfig, store workbench.Reservations, slot string) error {
	held, _, err := store.Load()
	if err != nil {
		return err
	}
	// Refuse an unreadable or newer lease before clearing the reservation.
	if err := wblease.Default().Delete(workbench.Slugify(base.Name), base.Name, slot); err != nil {
		return fmt.Errorf("cannot clear the slot lease: %w", err)
	}
	remaining := slices.DeleteFunc(held, func(r workbench.Reservation) bool { return r.Slot == slot })
	if len(remaining) == len(held) {
		return nil
	}
	if err := store.Save(remaining); err != nil {
		return fmt.Errorf("slot lease cleared, but reservation could not be cleared: %w", err)
	}
	return nil
}

func workbenchTakeLocked(base *registry.ProjectConfig, prov string, store workbench.Reservations, lease wblease.Lease, emit func(takeResult) int) int {
	return workbenchTakeWithin(base, prov, store, lease, workbenchPoolSize(), func(r takeResult) int {
		if e := squadronJoinOnTake(base.Name, r); e.Squadron != "" {
			r.Squadron = e.Squadron
		} else if e.Outside {
			r.OutsideSquadron = true
		}
		return emit(r)
	})
}

// workbenchTakeWithin uses the caller's reservation lock and pool cap. The
// caller owns squadron membership publication for this reservation.
func workbenchTakeWithin(base *registry.ProjectConfig, prov string, store workbench.Reservations, lease wblease.Lease, size int, emit func(takeResult) int) int {
	repo := base.WorkingDir

	cwds, invErr := workbench.RunningCwdsChecked(context.Background())
	if invErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: process inventory unavailable; cannot tell whether a slot is in use: %v\n", invErr)
		return 1
	}
	benches, err := workbench.ListFor(repo, base.Name)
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
	now := time.Now().UTC()
	ownerPID, ownerStart, ownerKnown := workbench.DiscoverOwner()
	lease.Slot = fmt.Sprintf("%s-%d", prov, size)
	lease.TakenAt = now.Format(time.RFC3339Nano)
	lease.UpdatedAt = lease.TakenAt
	lease.Owner = observeTakeLeaseOwner(lease.Owner, ownerPID, ownerStart, ownerKnown)
	if err := lease.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	baseSlug := workbench.Slugify(base.Name)
	leases := wblease.Default()
	checkLease := func(agent string) bool {
		if _, err := leases.Read(baseSlug, base.Name, agent); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot read the slot lease: %v\n", err)
			return false
		}
		return true
	}

	// holder names who last took a slot, from its lease, so a refusal says
	// whose work is in the way. Unreadable or absent leases say nothing.
	holder := func(agent string) string {
		l, err := leases.Read(baseSlug, base.Name, agent)
		if err != nil || l == nil {
			return ""
		}
		who := l.Owner.Agent
		if l.Owner.SessionID != "" {
			who += " session " + l.Owner.SessionID
		}
		if who == "" {
			return ""
		}
		return " (held by " + who + ")"
	}

	resByAgent := map[string]workbench.Reservation{}
	for _, r := range held {
		resByAgent[r.Slot] = r
	}
	liveOwner := map[string]bool{} // slots whose reserving process still runs
	dirty := false                 // reservations changed by this decision
	// settle applies the reservation rules for one slot and reports a reason
	// when the slot is still reserved for another taker.
	settle := func(agent string, st workbench.State, exists bool) string {
		r, has := resByAgent[agent]
		if has && r.PID > 0 && workbench.OwnerAlive(r) {
			liveOwner[agent] = true
		}
		if !has {
			return ""
		}
		if !exists || st.Missing {
			delete(resByAgent, agent)
			dirty = true
			return ""
		}
		if workbench.ReleasesOnLand(workbench.LandedSince(st, r.Tip), r.OwnerKnown, workbench.OwnerAlive(r)) {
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
	// The reservation and lease must both be durable before handing out a
	// slot. Reserve first so a reservation failure leaves the old lease intact.
	reserve := func(agent string, r *takeResult) bool {
		rec := workbench.Reservation{Slot: agent, PID: ownerPID, PIDStart: ownerStart, Caller: os.Getpid(), OwnerKnown: ownerKnown, At: now, Tip: workbench.TrunkHead(repo)}
		resByAgent[agent] = rec
		dirty = true
		if err := flush(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot record the slot reservation: %v\n", err)
			return false
		}
		lease.Slot = agent
		if err := leases.Write(baseSlug, lease); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot record the slot lease: %v\n", err)
			delete(resByAgent, agent)
			if err := flush(); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: could not roll back the slot reservation: %v\n", err)
			}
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
			if !checkLease(agent) {
				return 1
			}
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
			why = append(why, agent+": "+reason+holder(agent))
			continue
		}
		if !ok {
			if firstAbsent == 0 {
				firstAbsent = i
			}
			continue
		}
		keptBranch := ""
		leaseLive := false
		if l, lerr := leases.Read(baseSlug, base.Name, agent); lerr == nil && l != nil && l.Owner.PID > 0 {
			ps := workbench.ProcessStart(l.Owner.PID)
			leaseLive = ps != "" && (l.Owner.PIDStart == "" || ps == l.Owner.PIDStart)
		}
		if workbench.FreesWithKeep(st, workbench.LandedSince(st, resByAgent[agent].Tip), workbench.IsBusy(st.Dir, cwds), liveOwner[agent] || leaseLive) {
			kept, kerr := workbench.KeepAndReset(repo, st, now)
			if kerr != nil {
				why = append(why, fmt.Sprintf("%s: could not keep leftover files: %v", agent, kerr))
				continue
			}
			keptBranch = kept.Branch
			st.Dirty, st.Behind = false, 0
		}
		switch {
		case st.Dirty:
			why = append(why, agent+": uncommitted changes"+holder(agent))
		case st.Ahead > 0:
			why = append(why, fmt.Sprintf("%s: %d commit(s) not landed%s", agent, st.Ahead, holder(agent)))
		case workbench.IsBusy(st.Dir, cwds):
			why = append(why, agent+": a running process is inside it"+holder(agent))
		default:
			if !checkLease(agent) {
				return 1
			}
			advanced := 0
			if st.Behind > 0 && keptBranch == "" {
				if err := workbench.FastForward(st.Dir, st.Trunk); err != nil {
					why = append(why, fmt.Sprintf("%s: could not bring to %s: %v", agent, st.Trunk, err))
					continue
				}
				advanced = st.Behind
			}
			res := takeResult{
				Project: workbench.ProjectFor(base.Name, agent), Provider: prov, Agent: agent,
				Dir: st.Dir, Branch: st.Branch, PoolSize: size, Advanced: advanced, KeptBranch: keptBranch,
			}
			if !reserve(agent, &res) {
				return 1
			}
			return emit(res)
		}
	}

	if firstAbsent > 0 {
		agent := fmt.Sprintf("%s-%d", prov, firstAbsent)
		if !checkLease(agent) {
			return 1
		}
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

func takeLeaseMetadata(cmd *cobra.Command, base, provider string) wblease.Lease {
	value := func(flag, env string) string {
		if cmd.Flags().Changed(flag) {
			v, _ := cmd.Flags().GetString(flag)
			return v
		}
		return os.Getenv(env)
	}
	return wblease.Lease{
		SchemaVersion: wblease.SchemaVersion,
		BaseProject:   base,
		Task:          value("task", "COMMANDEM_SQUADRON_TASK"),
		Mission:       value("mission", "COMMANDEM_SQUADRON_MISSION"),
		Squadron:      os.Getenv("COMMANDEM_SQUADRON"),
		Owner: wblease.Owner{
			Agent:         provider,
			MemberID:      value("member", "COMMANDEM_SQUADRON_MEMBER"),
			ParentSession: value("parent-session", "COMMANDEM_SQUADRON_PARENT_SESSION"),
		},
	}
}

func observeTakeLeaseOwner(owner wblease.Owner, pid int, birth string, known bool) wblease.Owner {
	if known && pid > 0 && birth != "" {
		owner.PID, owner.PIDStart = pid, birth
	}
	id := laneid.CallerWithAncestry(func() (int, string, bool) { return pid, birth, known })
	return ownerWithIdentity(owner, id)
}

// ownerWithIdentity fills what the caller's resolved identity knows. Values
// the caller already set (flags) win.
func ownerWithIdentity(owner wblease.Owner, id laneid.Identity) wblease.Owner {
	if owner.SessionID == "" {
		owner.SessionID = id.SessionID
	}
	if owner.LaneKey == "" {
		owner.LaneKey = id.LaneKey
	}
	if owner.MemberID == "" {
		owner.MemberID = id.MemberID
	}
	if owner.ParentSession == "" {
		owner.ParentSession = id.ParentSession
	}
	owner.Account = takeLeaseAccount(owner.Agent, id)
	return owner
}

// leaseHolder adapts a lease owner for laneid.SameHolder.
func leaseHolder(o wblease.Owner) laneid.Holder {
	return laneid.Holder{SessionID: o.SessionID, LaneKey: o.LaneKey, ParentSession: o.ParentSession, MemberID: o.MemberID}
}

func takeLeaseAccount(agent string, id laneid.Identity) string {
	if id.Agent == agent {
		return id.Account
	}
	return ""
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

// takeSessionID names the session taking the slot: the explicit Commandem
// variable first, then the id the agent engine exports to its children. A
// lane that only has the engine's id must still be recorded, or `ls` shows
// every slot as owner unknown.
func takeSessionID() string { return laneid.Caller().SessionID }
