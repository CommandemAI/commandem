package activity

import "time"

// GroupEvents folds two activity-noise classes identified by the committee
// audit (Mission: m-6719091c) into fewer, more legible rows. It is a PURE
// post-pass over an already newest-first-sorted event slice (Gather's and
// GatherProject's own post-sort order); it never re-sorts and never changes
// the relative order of surviving rows.
//
// Two independent, consecutive-run rules:
//
//  1. Repeated same-title RUN events, within the SAME project, collapse
//     into one row regardless of day boundary -- the "10 of the last 20
//     news rows were stale duplicate 'autopilot verified/blocked' rows,
//     16+ days old, with no dedup at all" finding. This covers both
//     successful (feature) and unsuccessful (attention) runs: the noise is
//     the repetition, not the outcome.
//  2. Consecutive events of the SAME KIND, on the SAME CALENDAR DAY (the
//     machine's local day -- commandem runs on the user's own Mac, so
//     time.Local is the user's), both classified SignificanceMaintenance,
//     collapse into one row. This ports menubar's
//     ActivityFeedView.groupedForDisplay rule verbatim (see
//     ActivityFeedGroupingTests.swift, whose cases this file's tests
//     mirror) so the Home feed and Project News fold the identical rows
//     the identical way once the Swift lane switches to reading this
//     field instead of re-deriving its own grouping.
//
// A lone event never "collapses" into a one-member group (matching the
// Swift precedent: "1 maintenance commit" is not a simplification), a kind
// change always breaks a run, and -- for rule 2 -- a day boundary or a
// non-maintenance event in between always breaks a run too. The surviving
// row for a real group is the NEWEST member verbatim (ID/Title/Kind/OK/
// Significance included), annotated with GroupCount/GroupOldestTS.
func GroupEvents(events []Event) []Event {
	out := make([]Event, 0, len(events))
	var run []Event
	flush := func() {
		switch len(run) {
		case 0:
			return
		case 1:
			out = append(out, run[0])
		default:
			out = append(out, foldGroup(run))
		}
		run = nil
	}
	for _, e := range events {
		if len(run) > 0 && continuesRun(run[len(run)-1], e) {
			run = append(run, e)
		} else {
			flush()
			run = []Event{e}
		}
	}
	flush()
	return out
}

// continuesRun reports whether next may extend a run whose most recent
// member is last, under EITHER grouping rule. The two rules are mutually
// exclusive in practice (KindRun is never SignificanceMaintenance), so no
// event can be absorbed by both.
func continuesRun(last, next Event) bool {
	sameTitleRun := last.Kind == KindRun && next.Kind == KindRun &&
		last.Project == next.Project && last.Title == next.Title
	maintenanceRun := last.Significance == SignificanceMaintenance &&
		next.Significance == SignificanceMaintenance &&
		last.Kind == next.Kind && sameLocalDay(last.TS, next.TS)
	return sameTitleRun || maintenanceRun
}

// sameLocalDay reports whether a and b fall on the same calendar day in the
// machine's local timezone -- the Go-side twin of Swift's
// `Calendar.current.dateComponents([.year, .month, .day], from:)` day
// bucketing (CommandemMenuBar's ActivityFeedView.dayKey), which also resolves
// against the local calendar. commandem is local-first (it runs on the same
// Mac the Swift app renders on), so time.Local here is the SAME timezone the
// app's day-separator headers group by.
func sameLocalDay(a, b time.Time) bool {
	ay, am, ad := a.Local().Date()
	by, bm, bd := b.Local().Date()
	return ay == by && am == bm && ad == bd
}

// foldGroup collapses 2+ members (newest-first, i.e. members[0] is newest)
// into one row: the newest member verbatim, annotated with the fold.
func foldGroup(members []Event) Event {
	row := members[0]
	row.GroupCount = len(members)
	row.GroupOldestTS = members[len(members)-1].TS
	return row
}
