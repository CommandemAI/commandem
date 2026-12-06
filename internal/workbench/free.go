package workbench

import (
	"fmt"
	"time"
)

// LandedEvidence is the pure test for "this slot's work is already in trunk":
// the branch adds nothing trunk lacks (a plain merge, a land, a batch land or
// a content match) AND trunk has moved past the branch tip. A slot sitting
// exactly at trunk is indistinguishable from an untouched one, so it carries
// no landed evidence and stays under the ordinary reservation rules.
func LandedEvidence(st State) bool {
	return !st.Missing && st.Ahead == 0 && (st.Behind > 0 || st.LandedBy != "")
}

// ReleasesOnLand reports whether a reservation is dropped without waiting for
// the grace or TTL: the owner is known to be gone and the slot's work landed.
func ReleasesOnLand(st State, ownerKnown, ownerAlive bool) bool {
	return LandedEvidence(st) && ownerKnown && !ownerAlive
}

// FreesWithKeep reports whether a landed slot that still holds uncommitted or
// untracked files may be freed by first keeping those files on a branch. A
// process inside the slot blocks it.
func FreesWithKeep(st State, busy bool) bool {
	return LandedEvidence(st) && st.Dirty && !busy
}

// KeepAndReset commits every leftover file in a landed slot to a keep/<slot>-
// branch (KeepWork never discards and never stashes), then resets the slot to
// trunk. The keep ref is verified before the reset, so the files stay
// reachable from it.
func KeepAndReset(repo string, st State, now time.Time) (KeptWork, error) {
	if !LandedEvidence(st) {
		return KeptWork{}, fmt.Errorf("slot %s has no landed work to free", st.Agent)
	}
	kept, err := KeepWork(repo, st, now)
	if err != nil {
		return kept, err
	}
	if _, err := git(st.Dir, "reset", "--hard", st.Trunk); err != nil {
		return kept, fmt.Errorf("kept work on %s but could not reset %s to %s: %w", kept.Branch, st.Agent, st.Trunk, err)
	}
	return kept, nil
}
