// Package ownereye scores Commandem's own presentation surfaces against the
// owner, not the agents: three checks that catch the class of bug the owner
// would otherwise have to notice by hand (Mission 801, triggered by the
// 2026-10-13 audit cadence -- "check what the owner SEES, not just
// mechanics"). It is READ-ONLY and audit-shaped by construction: every
// function here is a pure scorer over data the caller already gathered from
// real local state (board.jsonl, the inbox/queue/activity/roadmap --json
// surfaces, real session transcripts). Nothing in this package writes a
// file, spends a model call, or spawns a subprocess -- that stays in the
// cmd/commandem gathering code, which is the ONLY impure layer, by design
// (so every check here gets a fixture test with no I/O).
//
// The three checks:
//   - NotificationBudget (budget.go): per-kind notification volume over
//     24h/7d against a budget, repeats collapsed, every kind mapped to a
//     concrete action.
//   - TruthfulStatus (truthfulstatus.go): whether a surface that shows
//     failed tool results distinguishes an ordinary command exit from a
//     real disruption (the class the neutral-exit fix 877f660b addressed
//     for live chat; this measures whether OTHER surfaces still conflate
//     them).
//   - RenderSentinels (sentinel.go): zero Go time values, NaN/negative
//     ages, empty display names, and count-consistency leaking onto the
//     --json wire the apps actually read.
package ownereye

import (
	"fmt"
	"time"
)

// Status is a check or finding's verdict. A closed, three-value vocabulary
// (like agents.FailureKind) so a caller can switch on it exhaustively.
type Status string

const (
	StatusPass Status = "pass"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

// Finding is one self-describing result. Every failing (or warning) finding
// carries a Fix naming the concrete remedy -- "name the fix for each failing
// check in the output" -- and Evidence grounding the claim in real numbers,
// never a bare assertion.
type Finding struct {
	Name     string         `json:"name"`
	Status   Status         `json:"status"`
	Message  string         `json:"message"`
	Fix      string         `json:"fix,omitempty"`
	Evidence map[string]any `json:"evidence,omitempty"`
}

// Check is one named audit (notification_budget, truthful_status,
// render_sentinels), rolled up from its own findings: fail if any finding
// fails, else warn if any warns, else pass.
type Check struct {
	Name     string    `json:"name"`
	Status   Status    `json:"status"`
	Message  string    `json:"message"`
	Findings []Finding `json:"findings"`
}

// rollUp derives a Check's overall status + summary message from its
// findings, so every check here uses the identical aggregation rule.
func rollUp(name, passMessage string, findings []Finding) Check {
	if findings == nil {
		findings = []Finding{}
	}
	var failN, warnN int
	for _, f := range findings {
		switch f.Status {
		case StatusFail:
			failN++
		case StatusWarn:
			warnN++
		}
	}
	status := StatusPass
	msg := passMessage
	switch {
	case failN > 0:
		status = StatusFail
		msg = fmt.Sprintf("%d failing, %d warning, %d passing", failN, warnN, len(findings)-failN-warnN)
	case warnN > 0:
		status = StatusWarn
		msg = fmt.Sprintf("%d warning, %d passing", warnN, len(findings)-warnN)
	}
	return Check{Name: name, Status: status, Message: msg, Findings: findings}
}

// Report is the top-level `commandem doctor --owner-eye` result: every
// check plus one overall verdict (fail if any check fails, else warn if any
// warns, else pass).
type Report struct {
	GeneratedAt time.Time `json:"generated_at"`
	Status      Status    `json:"status"`
	Checks      []Check   `json:"checks"`
}

// BuildReport rolls a set of already-scored checks into one Report.
func BuildReport(generatedAt time.Time, checks ...Check) Report {
	status := StatusPass
	for _, c := range checks {
		if c.Status == StatusFail {
			status = StatusFail
		} else if c.Status == StatusWarn && status == StatusPass {
			status = StatusWarn
		}
	}
	return Report{GeneratedAt: generatedAt, Status: status, Checks: checks}
}
