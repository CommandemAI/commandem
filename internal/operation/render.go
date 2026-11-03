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

	theaterNote := ""
	if c.Theater != "" {
		theaterNote = fmt.Sprintf("; theater %s", c.Theater)
	}
	fmt.Fprintf(&b, "%s (%s%s; %d lane(s) in %d stage(s))\n", displayName(c), c.Status, theaterNote, laneCount, len(c.Stages))
	if c.Theater != "" {
		fmt.Fprintf(&b, "Scope: only [op]-opted-in Missions whose own Campaign declares theater %s. The theater progress in `roadmap`/`week` counts every Mission of the member projects, so its totals are larger.\n", c.Theater)
	}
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
			if l.GateContract != nil {
				fmt.Fprintf(&b, "           Mission gate: %s (%s)\n", l.GateContract.ID, l.GateContract.Revision)
			}
			// P3 dispatch outcome: only printed once a lane has actually run
			// (State beyond "planned"), so a pre-dispatch plan preview stays
			// exactly as terse as it always was.
			if l.State != LanePlanned {
				switch {
				case l.Branch != "":
					fmt.Fprintf(&b, "           -> %s: branch %s (%s)%s\n", l.State, l.Branch, firstNonEmpty(l.DiffStat, "no diffstat"), errSuffix(l.Err))
				case l.Err != "":
					fmt.Fprintf(&b, "           -> %s: %s%s\n", l.State, l.Reason, errSuffix(l.Err))
				default:
					fmt.Fprintf(&b, "           -> %s: %s, no changes\n", l.State, firstNonEmpty(l.Reason, "done"))
				}
			}
		}
		if g.Integration != nil {
			renderIntegration(&b, g.Integration)
		}
	}

	warnings := append([]PlanWarning(nil), pr.Warnings...)
	for _, finding := range GateWarnings(c) {
		known := false
		for _, prior := range warnings {
			if prior.Kind == finding.Kind && prior.MissionRef == finding.MissionRef {
				known = true
				break
			}
		}
		if !known {
			warnings = append(warnings, finding)
		}
	}
	if len(warnings) > 0 {
		b.WriteString("\nWarnings:\n")
		for _, w := range warnings {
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
		fmt.Fprintf(&b, "This plan will likely span ~%d week(s) (%d lane(s) / %d per week; the budget is `--runs-per-week`, a weekly figure on every plan shape).\n", windows, laneCount, pr.RunsPerWindow)
	}

	// The dry-run trailer is only honest for an un-authorized plan preview --
	// once `op start` has run, `op show`/`op report` render this SAME
	// Operation record and must not claim nothing happened.
	if c.Status == StatusDraft {
		b.WriteString("\nDRY-RUN. Nothing authorized, nothing staged, nothing spent.\n")
	}
	return b.String()
}

// renderIntegration prints one stage's integrator evidence (Mission 850 P3,
// `op status`/`op report`'s "per-lane gate verdicts with evidence"
// requirement): the per-lane base/branch gate verdicts, the stacked
// full-suite run(s), and the landed/conflicted lane lists.
func renderIntegration(b *strings.Builder, integ *Integration) {
	fmt.Fprintf(b, "  Integration: %s\n", integ.Status)
	for _, v := range integ.LaneVerdicts {
		mark := "FAIL"
		if v.Eligible {
			mark = "ok"
		}
		fmt.Fprintf(b, "    %-8s gate %-4s  base-failed=%-5t branch-passed=%-5t", v.LaneID, mark, v.BaseFailed, v.BranchPassed)
		if v.BaseGate != nil || v.BranchGate != nil {
			base, branch := "unknown", "unknown"
			if v.BaseGate != nil && v.BaseGate.Status != "" {
				base = string(v.BaseGate.Status)
			}
			if v.BranchGate != nil && v.BranchGate.Status != "" {
				branch = string(v.BranchGate.Status)
			}
			fmt.Fprintf(b, " base-gate=%s branch-gate=%s", base, branch)
		}
		if v.Reason != "" {
			fmt.Fprintf(b, "  (%s)", v.Reason)
		}
		b.WriteString("\n")
	}
	for _, sr := range integ.SuiteRuns {
		status := "FAIL"
		if sr.Passed {
			status = "pass"
		}
		fmt.Fprintf(b, "    suite[%s] %s (%ds): %s\n", sr.Scope, status, sr.DurationS, sr.Command)
		renderVerifierGuard(b, sr.VerifyGuard)
	}
	if len(integ.Landed) > 0 {
		fmt.Fprintf(b, "    landed: %s\n", strings.Join(integ.Landed, ", "))
	}
	if len(integ.Conflicted) > 0 {
		fmt.Fprintf(b, "    conflicted/unlanded: %s\n", strings.Join(integ.Conflicted, ", "))
	}
	for _, n := range integ.Notes {
		fmt.Fprintf(b, "    note: %s\n", n)
	}
}

func errSuffix(err string) string {
	if err == "" {
		return ""
	}
	return fmt.Sprintf(" [%s]", err)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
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
