package squadron

import (
	"fmt"
	"sort"
	"strings"
)

// LandingStep is one lane in the suggested landing order.
type LandingStep struct {
	Member string `json:"member"`
	Rank   int    `json:"rank"`
	// SharedFiles counts distinct files this lane shares with the lanes still
	// waiting to land when its turn came.
	SharedFiles int `json:"shared_files"`
	// After lists those lanes: they land later, so they reconcile against this one.
	After []string `json:"after,omitempty"`
	// Ready is true for a lane that is done, clean and has commits to land.
	Ready bool   `json:"ready"`
	Why   string `json:"why"`
}

// LandingOrder suggests an order to land lanes with the fewest shared files
// first. It is a suggestion built from touched paths, not a conflict check.
//
// Candidates are live, undismissed members whose git state was observed and who
// have commits ahead of trunk or uncommitted changes. Repeatedly the candidate
// with the smallest (shared files with the remaining candidates, partner
// count, id) is taken and removed, and the rest are recomputed.
func LandingOrder(ms []MemberView) []LandingStep {
	var cands []MemberView
	for _, m := range ms {
		if m.Live() && !m.Dismissed && m.TouchedSource == "git" && (m.Ahead > 0 || m.Dirty) {
			cands = append(cands, m)
		}
	}
	out := []LandingStep{}
	for len(cands) > 0 {
		best, bestPartners := -1, 0
		bestShared := 0
		for i, c := range cands {
			files, partners := sharedWith(c, cands)
			n := len(files)
			if best < 0 || n < bestShared || (n == bestShared && (len(partners) < bestPartners ||
				(len(partners) == bestPartners && c.ID < cands[best].ID))) {
				best, bestShared, bestPartners = i, n, len(partners)
			}
		}
		c := cands[best]
		files, partners := sharedWith(c, cands)
		ready, notReady := landingReadiness(c)
		share := "no shared files"
		if len(files) > 0 {
			share = fmt.Sprintf("%d shared with %s", len(files), strings.Join(partners, ", "))
		}
		why := share + ", ready"
		if !ready {
			why = share + ", not ready: " + notReady
		}
		out = append(out, LandingStep{Member: c.ID, Rank: len(out) + 1, SharedFiles: len(files), After: partners, Ready: ready, Why: why})
		cands = append(cands[:best], cands[best+1:]...)
	}
	return out
}

// sharedWith returns the distinct files c shares with the other candidates and
// the sorted ids of those partners.
func sharedWith(c MemberView, cands []MemberView) (files, partners []string) {
	fileSet, partnerSet := map[string]bool{}, map[string]bool{}
	for _, o := range cands {
		if o.ID == c.ID {
			continue
		}
		for _, pa := range c.TouchedPaths {
			for _, pb := range o.TouchedPaths {
				if PathsOverlap(pa, pb) {
					p := pa
					if len(pb) > len(pa) {
						p = pb
					}
					fileSet[p] = true
					partnerSet[o.ID] = true
				}
			}
		}
	}
	for f := range fileSet {
		files = append(files, f)
	}
	for p := range partnerSet {
		partners = append(partners, p)
	}
	sort.Strings(files)
	sort.Strings(partners)
	return files, partners
}

func landingReadiness(m MemberView) (bool, string) {
	switch {
	case m.Dirty:
		return false, "uncommitted changes"
	case m.Status == StatusWaitingBuildSlot:
		return false, "waiting for a build slot"
	case m.Status != StatusDone && !m.Ready:
		return false, "not done yet (" + string(m.Status) + ")"
	case m.Ahead == 0:
		return false, "nothing committed to land"
	}
	return true, ""
}
