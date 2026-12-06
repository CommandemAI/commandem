package workbench

import (
	"fmt"
	"strings"
	"time"
)

// LandedCommits reports whether the slot's branch made commits that reached
// trunk: trunk content-matched them (LandedBy), or the tip moved off the
// commit the branch was created at AND the tip is an ancestor of trunk. A tip
// still at its fork point is never landed, however far behind trunk it is. An
// unreadable reflog means no evidence.
func LandedCommits(st State) bool {
	if st.Missing || st.Ahead != 0 {
		return false
	}
	if st.LandedBy != "" {
		return true
	}
	if st.Behind == 0 {
		return false
	}
	out, err := gitRO(st.Dir, "reflog", "show", "--format=%H", "refs/heads/"+st.Branch)
	if err != nil || out == "" {
		return false
	}
	lines := strings.Split(out, "\n")
	fork := strings.TrimSpace(lines[len(lines)-1])
	tip, err := gitRO(st.Dir, "rev-parse", "--verify", "refs/heads/"+st.Branch)
	if err != nil || fork == "" || tip == fork {
		return false
	}
	_, err = gitRO(st.Dir, "merge-base", "--is-ancestor", tip, st.Trunk)
	return err == nil
}

// ReleasesOnLand reports whether a reservation is dropped without waiting for
// the grace or TTL: the owner is known to be gone and the work landed.
func ReleasesOnLand(landed, ownerKnown, ownerAlive bool) bool {
	return landed && ownerKnown && !ownerAlive
}

// FreesWithKeep reports whether a landed slot holding uncommitted or
// untracked files may be freed by keeping those files first. A process inside
// the slot or a live owner blocks it, whatever the cwd inventory says.
func FreesWithKeep(st State, landed, busy, ownerLive bool) bool {
	return landed && st.Dirty && !busy && !ownerLive
}

// KeepAndReset commits every leftover file in a landed slot to a keep/<slot>-
// branch (KeepWork never discards and never stashes), then resets the slot to
// trunk. The keep ref is verified before the reset, so the files stay
// reachable from it.
func KeepAndReset(repo string, st State, now time.Time) (KeptWork, error) {
	if st.Missing || st.Ahead != 0 {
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
