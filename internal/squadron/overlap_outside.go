package squadron

import (
	"fmt"
	"sort"
	"strings"
)

// LaneTouch is one live workbench lane of the project and the files its own
// unlanded work changes (commits ahead of trunk plus dirty files).
type LaneTouch struct {
	Lane   string // workbench agent name, e.g. claude-5
	Dir    string // workbench directory, used to skip the lanes that are members
	Paths  []string
	Branch string
}

// Overlap kinds on the wire.
const (
	OverlapMember      = "member"
	OverlapOutsideLane = "outside_lane"
)

// OutsideOverlaps compares every live member with every project lane that is
// not itself a member, so a collision with work outside the squadron shows.
// It is pure: the lane list is observed once by the caller (and only when git
// observation was asked for), never per render.
func OutsideOverlaps(ms []MemberView, project string, lanes func(string) []LaneTouch) []Overlap {
	if lanes == nil {
		return nil
	}
	var live []MemberView
	memberDirs := map[string]bool{}
	for _, m := range ms {
		if k := workbenchKey(m.WorkbenchDir); k != "" {
			memberDirs[k] = true
		}
		if m.Live() && !m.Dismissed {
			live = append(live, m)
		}
	}
	if len(live) == 0 {
		return nil
	}
	var outside []LaneTouch
	for _, l := range lanes(project) {
		if k := workbenchKey(l.Dir); k != "" && memberDirs[k] {
			continue
		}
		if len(l.Paths) > 0 {
			outside = append(outside, l)
		}
	}
	sort.Slice(outside, func(i, j int) bool { return outside[i].Lane < outside[j].Lane })
	var out []Overlap
	for _, m := range live {
		for _, l := range outside {
			o := Overlap{Members: []string{m.ID}, OtherKind: OverlapOutsideLane, OtherLane: l.Lane}
			seen := map[string]bool{}
			for _, pa := range m.TouchedPaths {
				for _, pb := range l.Paths {
					if PathsOverlap(pa, pb) {
						p := pa
						if len(pb) > len(pa) {
							p = pb
						}
						if !seen[p] {
							seen[p] = true
							o.Paths = append(o.Paths, p)
						}
					}
				}
			}
			if ra, rb := reservedOf(m.TouchedPaths), reservedOf(l.Paths); len(ra) > 0 && len(rb) > 0 {
				o.Reserved = unionSorted(ra, rb)
			}
			if len(o.Paths) == 0 && len(o.Reserved) == 0 {
				continue
			}
			sort.Strings(o.Paths)
			o.Reason = outsideReason(m.ID, l.Lane, o)
			out = append(out, o)
		}
	}
	return out
}

func outsideReason(member, lane string, o Overlap) string {
	files, shared := o.Paths, true
	if len(files) == 0 {
		files, shared = o.Reserved, false
	}
	shown := files
	if len(shown) > 3 {
		shown = shown[:3]
	}
	more := ""
	if n := len(files) - len(shown); n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	if shared {
		return fmt.Sprintf("%s overlaps outside lane %s on %s%s (both edit it, unlanded)", member, lane, strings.Join(shown, ", "), more)
	}
	return fmt.Sprintf("%s and outside lane %s both hold reserved files %s%s (one lane at a time)", member, lane, strings.Join(shown, ", "), more)
}

func memberReason(a, b string, o Overlap) string {
	var what []string
	if len(o.Paths) > 0 {
		what = append(what, "edit "+strings.Join(o.Paths, ", "))
	}
	if len(o.Claims) > 0 {
		what = append(what, "claim "+strings.Join(o.Claims, ", "))
	}
	if len(what) == 0 {
		what = append(what, "hold reserved files "+strings.Join(o.Reserved, ", ")+" (one lane at a time)")
	}
	return fmt.Sprintf("%s and %s both %s", a, b, strings.Join(what, " and "))
}
