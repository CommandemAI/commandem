package interactionevents

import (
	"testing"
	"time"
)

func TestFullAutonomyCountObservedZeroAndDefaultFamily(t *testing.T) {
	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	rows := retainedFullCountFixture(now)
	admitRetainedFullCountFixture(t, rows)
	all := BuildReportFromCorpus(Corpus{Events: rows}, now, "")
	if all.Approvals == nil || all.Approvals.FullAutonomyAutoApproved != 2 {
		t.Fatalf("DEFAULT_METRICS_FULL_COUNT_MISSING: %+v", all.Approvals)
	}
	var noFull []Event
	for _, e := range rows {
		if e.Stage == "resolved" && e.Outcome == "allow" && e.Source == "policy" && e.Surface == "full_autonomy" {
			continue
		}
		noFull = append(noFull, e)
	}
	report := BuildReportFromCorpus(Corpus{Events: noFull}, now, "approval")
	if report.Approvals == nil || report.Approvals.FullAutonomyAutoApproved != 0 {
		t.Fatalf("OPPOSED_CATEGORIES_OVERCOUNTED: %+v", report.Approvals)
	}
}

func TestFullAutonomyCountRecordedAllowIdentityAndLegacyFallback(t *testing.T) {
	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	makeEvent := func(eventID, approvalID, outcome, surface string) Event {
		return Event{SchemaVersion: SchemaVersion, ID: eventID, ApprovalID: approvalID, Family: "approval", Stage: "resolved", Outcome: outcome, Source: "policy", Surface: surface, ObservedAt: now, Producer: "go_proxy", Redaction: "content-free"}
	}
	rows := []Event{
		makeEvent("same-deny", "same-approval", "deny", "policy"),
		makeEvent("same-allow", "same-approval", "allow", "full_autonomy"),
		makeEvent("same-allow-import", "same-approval", "allow", "full_autonomy"),
		makeEvent("legacy-event", "", "allow", "full_autonomy"),
		makeEvent("legacy-event", "", "allow", "full_autonomy"),
	}
	admitRetainedFullCountFixture(t, rows)
	report := BuildReportFromCorpus(Corpus{Events: rows}, now, "approval")
	a := report.Approvals
	// Count records, not lifecycle truth: the first generic terminal remains
	// unchanged while a later recorded Full allow is counted independently.
	if a == nil || a.FullAutonomyAutoApproved != 2 || a.Decisions != 2 || a.DecisionSources["policy"] != 2 {
		t.Fatalf("RECORDED_ALLOW_IDENTITY_OR_GENERAL_RULE_CHANGED: %+v", a)
	}
}
