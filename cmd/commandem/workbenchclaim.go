package main

// `commandem workbench claim <slot> [<project>]` records the lane that is
// already working in a pool slot. take writes a lease only on hand-out, so a
// lane that entered a slot another way (a folder it was pointed at, a slot it
// renamed the branch in) was invisible: ls could only say "owner unknown".
// Mission m-8d15bb06.

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/spf13/cobra"
)

var slotProviderRE = regexp.MustCompile(`-[0-9]+$`)

// slotProvider is the agent prefix of a slot name ("claude-2" -> "claude").
func slotProvider(slot string) string {
	if p := slotProviderRE.ReplaceAllString(slot, ""); p != "" {
		return p
	}
	return slot
}

type claimResult struct {
	Project   string `json:"project"`
	Slot      string `json:"slot"`
	Agent     string `json:"agent"`
	Session   string `json:"session,omitempty"`
	Dir       string `json:"dir,omitempty"`
	Refreshed bool   `json:"refreshed"`
}

// errSlotHeld is returned when another live session holds the slot's lease.
type errSlotHeld struct{ slot, who string }

func (e errSlotHeld) Error() string {
	return fmt.Sprintf("%s is held by %s; that lane must `commandem workbench take --release %s` first", e.slot, e.who, e.slot)
}

// writeSlotLease writes or refreshes the lease for slot with the caller's
// owner metadata, under the project's take lock. A held lease naming a
// DIFFERENT session is refused unless held says it no longer holds anything.
// state, when non-nil, supplies the slot's lease-derived state for that test.
func writeSlotLease(cmd *cobra.Command, base *registry.ProjectConfig, slot string, state *wblease.State) error {
	lease := takeLeaseMetadata(cmd, base.Name, slotProvider(slot))
	ownerPID, ownerStart, ownerKnown := workbench.DiscoverOwner()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	lease.Slot, lease.TakenAt, lease.UpdatedAt = slot, now, now
	lease.Owner = observeTakeLeaseOwner(lease.Owner, ownerPID, ownerStart, ownerKnown)
	if err := lease.Validate(); err != nil {
		return err
	}
	baseSlug := workbench.Slugify(base.Name)
	leases := wblease.Default()
	return reservationStore(base.Name).WithLock(workbench.TakeLockWait, func() error {
		existing, err := leases.Read(baseSlug, base.Name, slot)
		if err != nil {
			return err
		}
		if existing != nil {
			// Same tab (lane key) or same session: a resumed or restarted
			// tab refreshes its lease in place and keeps taken_at.
			same := sameLeaseHolder(existing.Owner, lease.Owner)
			if !same && (existing.Owner.SessionID != "" || existing.Owner.LaneKey != "") &&
				(lease.Owner.SessionID != "" || lease.Owner.LaneKey != "") && state != nil && holdsSlot(*state) {
				return errSlotHeld{slot: slot, who: leaseHolderLabel(existing)}
			}
			if same {
				// Refresh: keep what the first take recorded.
				lease.TakenAt = existing.TakenAt
				if lease.Task == "" {
					lease.Task = existing.Task
				}
				if lease.Mission == "" {
					lease.Mission = existing.Mission
				}
				if lease.Squadron == "" {
					lease.Squadron = existing.Squadron
				}
				lease.Blocked = existing.Blocked
			}
		}
		return leases.Write(baseSlug, lease)
	})
}

// holdsSlot is true for lease states that mean another lane may still be
// working: everything except a verified-gone or already-landed holder.
func holdsSlot(s wblease.State) bool {
	switch s {
	case wblease.Landed, wblease.Abandoned, wblease.Stale:
		return false
	}
	return true
}

// sameLeaseHolder is laneid.SameHolder between a recorded owner and the owner
// being written for the caller.
func sameLeaseHolder(holder, caller wblease.Owner) bool {
	return laneid.SameHolder(leaseHolder(holder), laneid.Identity{
		SessionID: caller.SessionID, LaneKey: caller.LaneKey,
		ParentSession: caller.ParentSession, MemberID: caller.MemberID,
	})
}

func leaseHolderLabel(l *wblease.Lease) string {
	who := l.Owner.Agent
	if l.Owner.SessionID != "" {
		who += " session " + l.Owner.SessionID
	}
	if l.Owner.LaneKey != "" {
		who += " tab " + l.Owner.LaneKey
	}
	return strings.TrimSpace(who)
}

func workbenchClaim(cmd *cobra.Command, base *registry.ProjectConfig, slotArg string, jsonOut bool) int {
	slot := workbench.Slugify(slotArg)
	if slot == "" {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem workbench claim <slot> [<project>]")
		return 2
	}
	benches, err := workbench.ListFor(base.WorkingDir, base.Name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	var found *workbench.State
	for i := range benches {
		if benches[i].Agent == slot && !benches[i].Missing {
			found = &benches[i]
		}
	}
	if found == nil {
		fmt.Fprintf(os.Stderr, "commandem: no workbench slot %q for %s; see `commandem workbench ls %s`.\n", slot, base.Name, base.Name)
		return 1
	}
	// Derive the holder's state only when a different session holds a lease.
	var state *wblease.State
	baseSlug := workbench.Slugify(base.Name)
	caller := laneid.Caller()
	if existing, rerr := wblease.Default().Read(baseSlug, base.Name, slot); rerr == nil && existing != nil &&
		!laneid.SameHolder(leaseHolder(existing.Owner), caller) {
		facts := &wblease.GitFacts{Ahead: found.Ahead, Behind: found.Behind, Dirty: found.Dirty}
		_, v, _ := workbenchLeaseViews(time.Now()).Read(base.Name, slot, facts)
		state = &v.State
	}
	before, _ := wblease.Default().Read(baseSlug, base.Name, slot)
	if err := writeSlotLease(cmd, base, slot, state); err != nil {
		var held errSlotHeld
		if errors.As(err, &held) {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Fprintf(os.Stderr, "commandem: cannot record the slot lease: %v\n", err)
		return 1
	}
	res := claimResult{
		Project: workbench.ProjectFor(base.Name, slot), Slot: slot, Agent: slotProvider(slot),
		Session: caller.SessionID, Dir: found.Dir, Refreshed: before != nil,
	}
	if jsonOut {
		return emitJSON(map[string]any{"claim": res})
	}
	verb := "claimed"
	if res.Refreshed {
		verb = "refreshed the claim on"
	}
	fmt.Fprintf(os.Stderr, "commandem: %s workbench slot %s.\n", verb, slot)
	fmt.Println(found.Dir)
	return 0
}
