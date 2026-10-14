package operation

import (
	"fmt"
	"math"
	"strings"
)

// Render produces the dry-run preview text for a planned (not yet
// authorized) operation: every stage, its lanes, dependency notes, every
// warning, and a disclosed-heuristic cost/window estimate -- the same shape
// `conduct`'s and `saturate`'s existing dry-run previews already use,
// one level up. Pure: no I/O, so a test asserts on exact lines.
//
// This is the "dry-run renderer" the P1 scope calls for; it has nothing to
// do with executing or staging the plan -- it is read-only text over an
// already-built PlanResult (or any Operation, draft or not).
func Render(pr PlanResult) string {
	var b strings.Builder
	c := pr.Operation
	laneCount := c.LaneCount()

	fmt.Fprintf(&b, "%s (%s; %d lane(s) in %d stage(s))\n", displayName(c), c.Status, laneCount, len(c.Stages))
	if laneCount == 0 {
		b.WriteString("\nNo candidates survived into this plan.\n")
	}

	statuses := StageDisplayStatuses(c)
	for gi, g := range c.Stages {
		b.WriteString("\n")
		if gi == 0 {
			fmt.Fprintf(&b, "Stage %d (%s):\n", g.Index, statuses[gi])
		} else {
			fmt.Fprintf(&b, "Stage %d (%s -- waits on stage %d):\n", g.Index, statuses[gi], gi-1)
		}
		for _, l := range g.Lanes {
			dep := ""
			if len(l.DependsOn) > 0 {
				dep = "  (depends on " + strings.Join(l.DependsOn, ", ") + ")"
			}
			fmt.Fprintf(&b, "  %-8s %-24s %-32s ~$%.2f%s\n", l.ID, l.Project, l.Title, l.EstCostUSD, dep)
		}
	}

	if len(pr.Warnings) > 0 {
		b.WriteString("\nWarnings:\n")
		for _, w := range pr.Warnings {
			fmt.Fprintf(&b, "  - %s [%s]: %s\n", w.MissionRef, w.Kind, w.Detail)
		}
	}

	total := 0.0
	for _, g := range c.Stages {
		for _, l := range g.Lanes {
			total += l.EstCostUSD
		}
	}
	fmt.Fprintf(&b, "\nEstimated total: ~$%.2f across %d lane(s) in %d stage(s) (a flat-plan heuristic, not an invoice).\n", total, laneCount, len(c.Stages))

	if pr.RunsPerWindow > 0 && laneCount > 0 {
		windows := int(math.Ceil(float64(laneCount) / float64(pr.RunsPerWindow)))
		fmt.Fprintf(&b, "This plan will likely span ~%d x 5-hour window(s) (%d lane(s) / %d per window).\n", windows, laneCount, pr.RunsPerWindow)
	}

	b.WriteString("\nDRY-RUN. Nothing authorized, nothing staged, nothing spent.\n")
	return b.String()
}

func displayName(c *Operation) string {
	if c.Name != "" {
		return c.Name
	}
	if c.Week != "" {
		return "Week of " + c.Week
	}
	return c.ID
}
