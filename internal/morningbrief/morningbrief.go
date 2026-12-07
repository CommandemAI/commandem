// Package morningbrief builds the owner's morning brief: what happened
// overnight, from deterministic data only (the run ledger, the roadmap's owner
// steps, the nightly suite result, cached usage). No model writes any of it
// (Mission m-179a8ce1, Admiral panel).
//
// Build is a pure function of its Input, so a fixed fixture night produces a
// known brief. Gathering lives in the caller; dismissal is one small file per
// day (Dismiss), written only when the owner taps dismiss.
package morningbrief

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// SchemaVersion is the wire version of Brief (additive only).
const SchemaVersion = 1

// WindowHours is how far back "overnight" reaches.
const WindowHours = 18

// FailedWindowHours is how far back a failed run counts. It is the ONE
// window for the failed count: the Bridge "Failed, last 24h" tile and this
// brief both read it from here (the app renders the number, never recounts).
const FailedWindowHours = 24

// IsFailedPhase is the one definition of a failed run: the ledger phase is
// failed, or the run was killed or stopped.
func IsFailedPhase(phase string) bool { return phase == "failed" || phase == "killed" }

// FailedRunsCap bounds failed_runs; failed_count stays exact beyond it.
const FailedRunsCap = 50

// FailedRun is one run in failed_runs.
type FailedRun struct {
	Project string `json:"project"`
	RunID   string `json:"run_id"`
	Label   string `json:"label"`
	EndedAt string `json:"ended_at"`
	Kind    string `json:"kind"` // failed or killed
	Reason  string `json:"reason,omitempty"`
	Branch  string `json:"branch,omitempty"`
}

// maxItems caps each list in the brief; the count stays exact.
const maxItems = 5

// Run is one finished agent run from the ledger.
type Run struct {
	RunID   string
	Branch  string // worktree branch, when the run was isolated
	Project string
	Task    string
	Phase   string // "done" or "failed"
	Reason  string
	EndedAt time.Time
}

// Step is one owner step waiting.
type Step struct {
	Project string
	Title   string
	Kind    string // "decision" or "task"
}

// Nightly is the newest nightly suite result.
type Nightly struct {
	Known     bool
	State     string // "passing", "failing" or "stale"
	StartedAt time.Time
	HowKnown  string
}

// Usage is one usage meter's headroom.
type Usage struct {
	Provider   string
	Account    string
	Window     string
	UsedPct    *float64
	LimitState string
}

// Input is everything Build reads.
type Input struct {
	Now       time.Time
	Runs      []Run
	Steps     []Step
	StepCount int
	Nightly   Nightly
	Usage     []Usage
}

// Item is one line in a list.
type Item struct {
	Project string `json:"project"`
	Text    string `json:"text"`
	At      string `json:"at,omitempty"`
}

// StepsSection is the owner steps waiting.
type StepsSection struct {
	Count int    `json:"count"`
	Items []Item `json:"items"`
}

// NightlySection is the nightly suite result, with how it is known.
type NightlySection struct {
	State    string `json:"state"` // passing, failing, stale or unknown
	At       string `json:"at,omitempty"`
	HowKnown string `json:"how_known,omitempty"`
}

// UsageRow is one meter, tightest first.
type UsageRow struct {
	Provider   string   `json:"provider"`
	Account    string   `json:"account,omitempty"`
	Window     string   `json:"window,omitempty"`
	UsedPct    *float64 `json:"used_pct"`
	LimitState string   `json:"limit_state"`
}

// Brief is the morning brief. Top-level key on the wire: "morning_brief".
type Brief struct {
	SchemaVersion int    `json:"schema_version"`
	Day           string `json:"day"` // local date, the dismissal key
	Since         string `json:"since"`
	Headline      string `json:"headline"`
	Quiet         bool   `json:"quiet"` // nothing to report
	Landed        []Item `json:"landed"`
	LandedCount   int    `json:"landed_count"`
	Failed        []Item `json:"failed"`
	FailedCount   int    `json:"failed_count"`
	// FailedWindowHours and FailedByProject (additive) state the window the
	// failed count covers and split it per project; the Bridge tile reads them.
	FailedWindowHours int            `json:"failed_window_hours"`
	FailedByProject   map[string]int `json:"failed_by_project"`
	// FailedRuns (additive) is the list under the Bridge "Failed in the last 24
	// hours" tile: the SAME runs failed_count counts (one window, one
	// definition), newest first, capped at FailedRunsCap, with run ids.
	FailedRuns []FailedRun    `json:"failed_runs"`
	OwnerSteps StepsSection   `json:"owner_steps"`
	Nightly    NightlySection `json:"nightly"`
	Usage      []UsageRow     `json:"usage"`
	Dismissed  bool           `json:"dismissed"`
	// Notes names a source that could not be read, so a missing section is
	// never mistaken for a quiet night. Additive; omitted when empty.
	Notes []string `json:"notes,omitempty"`
}

// Day is the local calendar date used as the dismissal key.
func Day(now time.Time) string { return now.Local().Format("2006-01-02") }

// Build assembles the brief. Runs outside the window are ignored; lists are
// newest first, then by project and text, and capped at maxItems.
func Build(in Input) Brief {
	since := in.Now.Add(-WindowHours * time.Hour)
	b := Brief{SchemaVersion: SchemaVersion, Day: Day(in.Now), Since: since.UTC().Format(time.RFC3339),
		Landed: []Item{}, Failed: []Item{}, OwnerSteps: StepsSection{Items: []Item{}}, Usage: []UsageRow{}}

	failedSince := in.Now.Add(-FailedWindowHours * time.Hour)
	b.FailedWindowHours = FailedWindowHours
	b.FailedByProject = map[string]int{}
	var landed, failed []Run
	for _, r := range in.Runs {
		if r.EndedAt.IsZero() || r.EndedAt.After(in.Now) {
			continue
		}
		switch {
		case r.Phase == "done" && !r.EndedAt.Before(since):
			landed = append(landed, r)
		case IsFailedPhase(r.Phase) && !r.EndedAt.Before(failedSince):
			failed = append(failed, r)
			b.FailedByProject[r.Project]++
		}
	}
	b.Landed, b.LandedCount = runItems(landed, false)
	b.Failed, b.FailedCount = runItems(failed, true)
	b.FailedRuns = failedRunList(failed)

	b.OwnerSteps.Count = in.StepCount
	if b.OwnerSteps.Count < len(in.Steps) {
		b.OwnerSteps.Count = len(in.Steps)
	}
	steps := append([]Step(nil), in.Steps...)
	sort.SliceStable(steps, func(i, j int) bool {
		if steps[i].Kind != steps[j].Kind {
			return steps[i].Kind == "decision" // a decision blocks more than a task
		}
		if steps[i].Project != steps[j].Project {
			return steps[i].Project < steps[j].Project
		}
		return steps[i].Title < steps[j].Title
	})
	for i, s := range steps {
		if i >= maxItems {
			break
		}
		b.OwnerSteps.Items = append(b.OwnerSteps.Items, Item{Project: s.Project, Text: oneLine(s.Title)})
	}

	switch {
	case !in.Nightly.Known:
		b.Nightly = NightlySection{State: "unknown"}
	default:
		b.Nightly = NightlySection{State: in.Nightly.State, At: in.Nightly.StartedAt.UTC().Format(time.RFC3339), HowKnown: in.Nightly.HowKnown}
	}

	rows := make([]UsageRow, 0, len(in.Usage))
	for _, u := range in.Usage {
		rows = append(rows, UsageRow{Provider: u.Provider, Account: u.Account, Window: u.Window, UsedPct: u.UsedPct, LimitState: u.LimitState})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, c := pct(rows[i].UsedPct), pct(rows[j].UsedPct)
		if a != c {
			return a > c // the tightest meter first
		}
		if rows[i].Provider != rows[j].Provider {
			return rows[i].Provider < rows[j].Provider
		}
		return rows[i].Account < rows[j].Account
	})
	if len(rows) > maxItems {
		rows = rows[:maxItems]
	}
	b.Usage = rows

	b.Headline = headline(b)
	b.Quiet = b.LandedCount == 0 && b.FailedCount == 0 && b.OwnerSteps.Count == 0 && b.Nightly.State != "failing"
	return b
}

func pct(p *float64) float64 {
	if p == nil {
		return -1
	}
	return *p
}

func runItems(runs []Run, failed bool) ([]Item, int) {
	sort.SliceStable(runs, func(i, j int) bool {
		if !runs[i].EndedAt.Equal(runs[j].EndedAt) {
			return runs[i].EndedAt.After(runs[j].EndedAt)
		}
		if runs[i].Project != runs[j].Project {
			return runs[i].Project < runs[j].Project
		}
		return runs[i].Task < runs[j].Task
	})
	out := []Item{}
	for i, r := range runs {
		if i >= maxItems {
			break
		}
		text := oneLine(r.Task)
		if failed && strings.TrimSpace(r.Reason) != "" {
			text += " (" + oneLine(r.Reason) + ")"
		}
		out = append(out, Item{Project: r.Project, Text: text, At: r.EndedAt.UTC().Format(time.RFC3339)})
	}
	return out, len(runs)
}

// failedRunList is the list under the Bridge tile: every run failed_count
// counts (newest first), capped at FailedRunsCap, with run ids.
func failedRunList(runs []Run) []FailedRun {
	out := []FailedRun{}
	for i, r := range runs { // runItems has already sorted runs newest first
		if i >= FailedRunsCap {
			break
		}
		kind := "failed"
		if r.Phase == "killed" {
			kind = "killed"
		}
		out = append(out, FailedRun{Project: r.Project, RunID: r.RunID, Label: oneLine(r.Task),
			EndedAt: r.EndedAt.UTC().Format(time.RFC3339), Kind: kind, Reason: oneLine(r.Reason), Branch: r.Branch})
	}
	return out
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		return string(r[:119]) + "…"
	}
	return s
}

func headline(b Brief) string {
	var parts []string
	if b.LandedCount > 0 {
		parts = append(parts, fmt.Sprintf("%d finished", b.LandedCount))
	}
	if b.FailedCount > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", b.FailedCount))
	}
	if b.OwnerSteps.Count > 0 {
		parts = append(parts, fmt.Sprintf("%d waiting on you", b.OwnerSteps.Count))
	}
	if b.Nightly.State == "failing" {
		parts = append(parts, "nightly failing")
	}
	if len(parts) == 0 {
		return "Quiet night: nothing needs you."
	}
	return strings.Join(parts, ", ")
}
