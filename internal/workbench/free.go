package workbench

import (
	"fmt"
	"strings"
	"time"
)

// LandedSince reports whether the slot made commits that reached trunk
// after base, the trunk head recorded when the slot was reserved: trunk
// content-matched them (LandedBy), or the branch tip moved off base AND the
// tip is an ancestor of trunk. With no recorded base there is no evidence.
// (Audit 2026-12-06: the reflog fork point was moved by take's own
// fast-forward, so every reused slot read as landed and uncommitted work
// could be reset under a live worker.)
func LandedSince(st State, base string) bool {
	if st.Missing || st.Ahead != 0 {
		return false
	}
	if st.LandedBy != "" {
		return true
	}
	tip, err := gitRO(st.Dir, "rev-parse", "--verify", "refs/heads/"+st.Branch)
	if err != nil {
		return false
	}
	tip = strings.TrimSpace(tip)
	// A merge on trunk that took the tip as a side parent is direct evidence
	// that the branch's own commits landed (land.sh, batch-land and --no-ff
	// merges). Take's fast-forward puts a slot on trunk's first-parent line,
	// which never matches this.
	if mergedAsSideParent(st, tip) {
		return true
	}
	base = strings.TrimSpace(base)
	if base == "" || tip == base {
		return false
	}
	_, err = gitRO(st.Dir, "merge-base", "--is-ancestor", tip, st.Trunk)
	return err == nil
}

// mergedAsSideParent reports whether one of trunk's recent merges (bounded)
// has tip as a non-first parent.
func mergedAsSideParent(st State, tip string) bool {
	out, err := gitRO(st.Dir, "rev-list", "--merges", "--parents", "--max-count=2000", st.Trunk)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		for _, p := range f[min(2, len(f)):] {
			if p == tip {
				return true
			}
		}
	}
	return false
}

// TrunkHead is the commit trunk points at in repo; "" when unreadable.
func TrunkHead(repo string) string {
	trunk, err := TrunkBranch(repo)
	if err != nil {
		return ""
	}
	out, err := gitRO(repo, "rev-parse", "--verify", "refs/heads/"+trunk)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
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
