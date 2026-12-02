package debrief

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/codexprice"
)

// Render produces the human text. An absent or unknown gate reads
// "unverified", never as success.
func Render(d Debrief) string {
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	w("Debrief: run %s (%s)", d.RunID, nonEmpty(d.Project, "unknown project"))
	w("Asked for: %s", nonEmpty(d.AskedFor.Task, "(task not recorded)"))
	if d.MissionRef != "" {
		w("Mission:   %s %s", d.MissionRef, quoteIf(d.AskedFor.MissionTitle))
	} else {
		w("Mission:   none")
	}
	who := strings.Join(nonEmptyAll(d.Who.Agent, d.Who.Model, d.Who.Effort, d.Who.Account), " / ")
	w("Who:       %s", nonEmpty(who, "not recorded"))
	if d.Posture != nil {
		w("Ran under: %s", postureLine(d.Posture))
	}
	if len(d.ReviewCaveats) > 0 {
		w("Review: the captured tree is the run's index plus git add -A, not the files on disk, for %s (the run marked them assume-unchanged or skip-worktree); review the branch diff, not the worktree", strings.Join(capList(d.ReviewCaveats, 5), ", "))
	}
	if len(d.NotCaptured) > 0 {
		w("Not captured: %s (a nested repository, a submodule change or a path outside the sparse checkout; its work stays in the kept worktree)", strings.Join(d.NotCaptured, ", "))
	}
	if len(d.PersonalDataSent) > 0 {
		w("Personal data sent: %s (logged on a privacy receipt, not blocked)", strings.Join(capList(d.PersonalDataSent, 5), ", "))
	}
	w("Result:    %s%s, stopped by %s", d.Result.Phase, parenIf(reasonWords(d.Result.Reason)), d.Result.StoppedBy)
	if d.Trust != nil {
		// The word for the work comes from the one rule, never from the stop
		// reason above.
		w("Trust:     %s", d.Trust.TrustLabel)
		w("How known: %s", d.Trust.KnownBy)
	}
	if d.DurationSecond > 0 {
		w("Duration:  %ds", d.DurationSecond)
	}
	switch d.Gate.State {
	case "passed":
		w("Gate:      passed via %s (%s) %s", d.Gate.Source, d.Gate.Name, d.Gate.Evidence)
	case "failed":
		w("Gate:      FAILED via %s (%s) %s", d.Gate.Source, d.Gate.Name, d.Gate.Evidence)
	case "vacuous":
		w("Gate:      VACUOUS: it passed without checking any change. Unverified.")
	case "unknown":
		w("Gate:      unknown. Unverified. %s", d.Gate.Evidence)
	default:
		w("Gate:      none. Unverified: nothing checked this work.")
	}
	switch d.Changes.State {
	case "known":
		w("Changes:   %d file(s), +%d -%d on %s", d.Changes.Files, d.Changes.Insertions, d.Changes.Deletions, d.Changes.Branch)
	case "none":
		w("Changes:   none on %s", d.Changes.Branch)
	default:
		extra := ""
		if d.Changes.Files > 0 {
			extra = fmt.Sprintf(" (receipt records %d file(s), +%d -%d)", d.Changes.Files, d.Changes.Insertions, d.Changes.Deletions)
		}
		w("Changes:   unknown%s", extra)
	}
	if d.Changes.LeftDirty == "no_checkout" {
		w("Left dirty: no checkout of this branch remains")
	} else {
		w("Left dirty: %s", d.Changes.LeftDirty)
	}
	if d.Changes.BaseNote != "" {
		w("  (%s)", d.Changes.BaseNote)
	}
	if len(d.Changes.TouchedRules) > 0 {
		more := ""
		if d.Changes.TouchedRulesTruncated {
			more = " (list truncated)"
		}
		w("Touched its own rules%s: %s", more, strings.Join(d.Changes.TouchedRules, ", "))
	}
	if d.Cost.State == "reported" {
		capNote := ""
		if d.Cost.CapUSD > 0 {
			capNote = fmt.Sprintf(" (cap $%.2f)", d.Cost.CapUSD)
		}
		w("Cost:      $%.2f total%s over %s", d.Cost.USD, capNote, turnsText(d.Cost.Turns))
	} else {
		w("Cost:      not reported (%s)", turnsText(d.Cost.Turns))
		if d.Cost.EstState != "" {
			lbl := codexprice.Result{USD: d.Cost.EstUSD, State: d.Cost.EstState}.Label()
			w("  Estimate: %s", lbl)
		}
	}
	if d.Cost.Note != "" {
		w("  (%s)", d.Cost.Note)
	}
	if d.MissionRef != "" {
		w("Mission status: %s; changed during run: %s%s; backed by gate: %s",
			nonEmpty(d.Mission.Status, "unknown"), d.Mission.ChangedDuringRun, toIf(d.Mission.ChangedTo), d.Mission.BackedByGate)
		if d.Mission.Note != "" {
			w("  (%s)", d.Mission.Note)
		}
	}
	w("Evidence:  %s", d.Evidence.State)
	for _, m := range d.Evidence.Missing {
		w("  missing: %s", m)
	}
	if len(d.FailureSummary) > 0 {
		w("What the record shows:")
		for _, l := range d.FailureSummary {
			w("  - %s", l)
		}
	}
	w("Next:")
	for _, n := range d.Next {
		if n.Available {
			cmd := strings.Join(n.Argv, " ")
			if n.Surface == "app" {
				cmd = "(in the Commandem app)"
			} else if !n.Runnable {
				cmd = cmd + "  [not runnable as shown: add " + n.NeedsInput + "]"
			}
			w("  %-9s %s: %s", n.ID, n.Label, cmd)
			if n.SideEffects != "" {
				w("            effects: %s", n.SideEffects)
			}
		} else {
			w("  %-9s unavailable: %s", n.ID, n.UnavailableReason)
		}
	}
	return b.String()
}

func nonEmptyAll(s ...string) []string {
	out := []string{}
	for _, v := range s {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}
func quoteIf(s string) string {
	if s == "" {
		return ""
	}
	return fmt.Sprintf("%q", s)
}

// reasonWords renders a stop reason for people. The frozen value "verified"
// means the in-loop verify command passed, which is not what the word
// verified means anywhere else, so the text says what happened instead.
// --json keeps the machine value.
func reasonWords(reason string) string {
	if reason == "verified" {
		return "verify command passed"
	}
	return reason
}

func parenIf(s string) string {
	if s == "" {
		return ""
	}
	return " (" + s + ")"
}
func toIf(s string) string {
	if s == "" {
		return ""
	}
	return " to " + s
}

func turnsText(t *int) string {
	if t == nil {
		return "an unknown number of turns"
	}
	return fmt.Sprintf("%d turn(s)", *t)
}

// postureLine says how the engine was run. An enforcement of none or unknown
// reads "unverified", the same class as a missing gate, never as a floor.
func postureLine(p *agents.EnginePosture) string {
	enforce := p.Enforcement
	if enforce == "none" || enforce == "unknown" || enforce == "" {
		enforce = "unverified (nothing known to confine this engine)"
	} else if p.Engine == "antigravity" && enforce == "kernel_sandbox" {
		enforce = "kernel_sandbox (filesystem writes confined; network egress is unconstrained)"
	}
	cost := "cost reported"
	if p.CostReported != "yes" {
		cost = "cost not reported"
	}
	capText := "capped by " + p.OperativeCap
	if p.OperativeCap == "none" {
		capText = "no Commandem turn, time or dollar cap"
	}
	return fmt.Sprintf("%s in %s mode, limits by %s, %s, %s", p.Engine, p.ModeUsed, enforce, cost, capText)
}

// capList shortens a long path list for one line.
func capList(p []string, n int) []string {
	if len(p) <= n {
		return p
	}
	out := append([]string{}, p[:n]...)
	return append(out, fmt.Sprintf("and %d more", len(p)-n))
}
