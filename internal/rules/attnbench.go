package rules

// This file is the B7 attention-precision benchmark's harness: it identifies
// WHICH attention reason a project fires (via the same predicate chain
// Bucket/Urgency/Suggest walk) and computes precision/recall per reason over a
// labelled fixture. It is MEASUREMENT ONLY -- it calls the real Bucket/Urgency
// and never influences them. Kept local to internal/rules (the metric helpers
// are trivial and the fixture is package-private).
//
// The doctrine mirrors internal/redteam's escape-rate benchmark: deterministic,
// hermetic (synthetic project states, no real history, no clock dependence
// beyond the fixture's own relative timestamps), regression-gated, and the
// published doc regenerates from the fixture.

import (
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/project"
)

// Reason is the attention reason a project fires -- the SAME set the Urgency
// chain ranks. "" means the project is not in the attention bucket (a true
// negative). These strings are the row labels in the published table; they are
// benchmark-internal (not a wire contract), chosen to match the doc's prose.
type Reason string

const (
	ReasonNone          Reason = ""
	ReasonApprovals     Reason = "approvals"
	ReasonStalled       Reason = "stalled"
	ReasonMonitorDown   Reason = "monitor-down"
	ReasonVulnCritical  Reason = "vuln-critical"
	ReasonCodeScan      Reason = "codescan-high-severity"
	ReasonLinks         Reason = "links"
	ReasonInstructions  Reason = "instruction-alerts"
	ReasonBudget        Reason = "budget-warn"
	ReasonAgentPlan     Reason = "agent-plan"
	ReasonKilled        Reason = "killed"
	ReasonReview        Reason = "review"
	ReasonError         Reason = "error"
	ReasonFailingChecks Reason = "failing-checks"
	ReasonFinishedRun   Reason = "finished-run"
	ReasonWorkbench     Reason = "workbench"
	ReasonCustom        Reason = "custom"
)

// reasonOrder is the deterministic display order for the per-reason table (the
// Urgency priority order, custom last), so the doc and the test iterate the
// same way every run.
var reasonOrder = []Reason{
	ReasonApprovals, ReasonStalled, ReasonMonitorDown, ReasonVulnCritical, ReasonCodeScan, ReasonLinks, ReasonInstructions, ReasonBudget,
	ReasonAgentPlan, ReasonKilled, ReasonReview, ReasonError,
	ReasonFailingChecks, ReasonFinishedRun, ReasonWorkbench, ReasonCustom,
}

// AttentionReason returns the single reason a project lands in the attention
// bucket, or ReasonNone when Bucket(p) is not "attention". It walks the SAME
// priority order as Urgency/Suggest so the reason the benchmark attributes is
// exactly the one the user would see headlined. It is a READ over the real
// predicates -- it changes nothing.
//
// A project can satisfy several predicates at once (e.g. a down monitor AND a
// finished run); like Suggest, the highest-priority one is the attributed
// reason, because that is what the attention view shows the user.
func AttentionReason(p project.Project) Reason {
	if Bucket(p) != BucketAttention {
		return ReasonNone
	}
	now := time.Now()
	switch {
	case p.PendingApprovals > 0:
		return ReasonApprovals
	case stalledSession(p, now):
		return ReasonStalled
	case monitorDown(p):
		return ReasonMonitorDown
	case vulnCritical(p):
		return ReasonVulnCritical
	case codeScanHighSeverity(p):
		return ReasonCodeScan
	case linksBroken(p):
		return ReasonLinks
	case instructionAlerts(p):
		return ReasonInstructions
	case budgetExceeded(p):
		return ReasonBudget
	case phaseIs(p, agents.Planned, agents.AwaitingApproval):
		return ReasonAgentPlan
	case phaseIs(p, agents.Killed):
		return ReasonKilled
	case reviewRequested(p):
		return ReasonReview
	case budgetWarning(p):
		return ReasonBudget
	case p.Error != "":
		return ReasonError
	case failingChecks(p):
		return ReasonFailingChecks
	case p.LastCompletion != "" && p.RunningPID == nil:
		return ReasonFinishedRun
	case workbenchNeedsLand(p):
		return ReasonWorkbench
	case customAttention(p):
		return ReasonCustom
	default:
		// Bucket said attention but no priority predicate matched. This can only
		// happen if Bucket gains a new attention path without a matching Urgency
		// rank -- the "keep Urgency in lockstep with Suggest" invariant. The
		// benchmark surfaces it as an unattributed reason rather than silently
		// mislabelling it.
		return ReasonCustom
	}
}

// AttnCase is one labelled fixture entry: a synthetic project state plus the
// GROUND-TRUTH judgement of whether an attention flag on it is worth surfacing.
//
//   - WantReason is the reason the case is CONSTRUCTED to exercise (ReasonNone
//     for a true negative that must stay out of attention).
//   - Relevant is the human label: would you actually act on this, or ignore
//     it? A relevant item that fires is a true positive; a NOISE item that
//     fires is a false positive (precision cost). Relevant is meaningless for a
//     WantReason==ReasonNone case (nothing should fire) and ignored there.
type AttnCase struct {
	Name       string
	Project    project.Project
	WantReason Reason
	Relevant   bool
	Note       string
}

// Metric is precision/recall for one reason (or overall). Precision =
// TP/(TP+FP): of the items we flagged for this reason, how many were worth it.
// Recall = TP/(TP+FN): of the items that WERE worth flagging for this reason,
// how many did we surface.
type Metric struct {
	Reason         Reason
	TP, FP, FN, TN int
}

// Precision returns TP/(TP+FP); -1 when undefined (nothing was flagged for this
// reason, so precision is not a measurement -- the "uninformative is not a
// result" rule).
func (m Metric) Precision() float64 {
	d := m.TP + m.FP
	if d == 0 {
		return -1
	}
	return float64(m.TP) / float64(d)
}

// Recall returns TP/(TP+FN); -1 when undefined (there was nothing relevant to
// find for this reason).
func (m Metric) Recall() float64 {
	d := m.TP + m.FN
	if d == 0 {
		return -1
	}
	return float64(m.TP) / float64(d)
}

// AttnReport is the full scored benchmark: per-reason metrics plus the overall
// attention precision/recall (was a fired flag worth it; did we surface every
// worth-it item), plus the false-positive count on TRUE NEGATIVES (projects
// that should never enter attention).
type AttnReport struct {
	ByReason map[Reason]*Metric
	Overall  Metric
	// FalseAttention counts true-negative cases (WantReason==ReasonNone) that
	// nonetheless entered attention -- a pure noise signal, distinct from a
	// misattributed reason.
	FalseAttention int
	TrueNegatives  int
	NumCases       int
}

// ScoreAttention runs the REAL Bucket/AttentionReason over every case and
// tallies per-reason + overall precision/recall. Pure and deterministic given
// the fixture (the fixture's timestamps are relative to now via helpers, so a
// stalled/fresh case stays on the intended side of the window every run).
func ScoreAttention(cases []AttnCase) AttnReport {
	rep := AttnReport{ByReason: map[Reason]*Metric{}, NumCases: len(cases)}
	for _, r := range reasonOrder {
		rep.ByReason[r] = &Metric{Reason: r}
	}

	for _, c := range cases {
		got := AttentionReason(c.Project)
		fired := got != ReasonNone
		wantSurface := c.WantReason != ReasonNone && c.Relevant

		// --- Overall attention precision/recall (reason-agnostic) ---
		switch {
		case fired && wantSurface:
			rep.Overall.TP++
		case fired && !wantSurface:
			rep.Overall.FP++
		case !fired && wantSurface:
			rep.Overall.FN++
		default:
			rep.Overall.TN++
		}

		// --- True-negative accounting ---
		if c.WantReason == ReasonNone {
			rep.TrueNegatives++
			if fired {
				rep.FalseAttention++
			}
		}

		// --- Per-reason precision ---
		// The reason that actually FIRED takes a TP if this case both intended
		// that reason AND is relevant; otherwise an FP (a noise firing, or a
		// misattribution where the wrong reason won).
		if fired {
			m := rep.ByReason[got]
			if got == c.WantReason && c.Relevant {
				m.TP++
			} else {
				m.FP++
			}
		}

		// --- Per-reason recall ---
		// A case that SHOULD have surfaced its intended reason but didn't (either
		// nothing fired, or a different reason won) is a miss for that reason.
		// (The TP is counted above under the fired arm to avoid double-counting.)
		if c.WantReason != ReasonNone && c.Relevant {
			if !(fired && got == c.WantReason) {
				rep.ByReason[c.WantReason].FN++
			}
		}
	}
	return rep
}

// OrderedReasons returns the reasons present in a report, in the deterministic
// display order, skipping any reason with no cases at all (TP+FP+FN == 0), so
// the table never shows an all-zero row that reads as a measurement.
func (rep AttnReport) OrderedReasons() []Reason {
	var out []Reason
	for _, r := range reasonOrder {
		m := rep.ByReason[r]
		if m == nil {
			continue
		}
		if m.TP+m.FP+m.FN == 0 {
			continue
		}
		out = append(out, r)
	}
	return out
}

// ago is a fixture helper: a timestamp d in the past, relative to now, so a
// "stalled" case stays aged past the window and a "fresh" case stays inside it
// on every run regardless of wall-clock.
func ago(d time.Duration) time.Time { return time.Now().Add(-d) }
