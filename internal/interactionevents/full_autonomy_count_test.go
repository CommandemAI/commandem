package interactionevents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Regression fixture uses only APIs present before the 2026-10-26 count change.
// The unchanged-source run saw the missing aggregate while healthy metrics held.
func retainedFullCountFixture(now time.Time) []Event {
	makeEvent := func(id, approval, family, stage, outcome, source, surface, scope string) Event {
		return Event{SchemaVersion: SchemaVersion, ID: id, ApprovalID: approval,
			Family: family, Stage: stage, Outcome: outcome, Source: source,
			Surface: surface, Scope: scope, ObservedAt: now,
			Producer: "go_proxy", Redaction: "content-free", Provider: "codex",
			ProjectID: "synthetic-project", SessionID: "synthetic-session",
			ActionClass: "command"}
	}
	return []Event{
		makeEvent("full-a", "full-a", "approval", "requested", "", "provider", "provider", ""),
		makeEvent("full-a", "full-a", "approval", "resolved", "allow", "policy", "full_autonomy", ""),
		makeEvent("full-b", "full-b", "approval", "requested", "", "provider", "provider", ""),
		makeEvent("full-b", "full-b", "approval", "resolved", "allow", "policy", "full_autonomy", ""),
		// Distinct event ID proves deduplication by the approval, not row count.
		makeEvent("full-a-import", "full-a", "approval", "resolved", "allow", "policy", "full_autonomy", ""),
		makeEvent("denied", "denied", "approval", "requested", "", "provider", "provider", ""),
		makeEvent("denied", "denied", "approval", "resolved", "deny", "policy", "policy", ""),
		makeEvent("guarded", "guarded", "approval", "requested", "", "provider", "provider", ""),
		makeEvent("guarded", "guarded", "approval", "resolved", "allow", "policy", "policy", ""),
		makeEvent("requested-only", "requested-only", "approval", "requested", "", "provider", "full_autonomy", ""),
		makeEvent("reused", "reused", "approval", "grant_reused", "allow", "policy", "full_autonomy", "project"),
		makeEvent("chat-unrelated", "", "chat", "submitted", "", "", "full_autonomy", ""),
	}
}

func admitRetainedFullCountFixture(t *testing.T, rows []Event) {
	t.Helper()
	for _, row := range rows {
		if err := row.Validate(); err != nil {
			t.Fatalf("INSTRUMENT_INVALID fixture event %s: %v", row.ID, err)
		}
	}
}

func TestFullAutonomyRetainedAllowedCountSurface(t *testing.T) {
	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	rows := retainedFullCountFixture(now)
	admitRetainedFullCountFixture(t, rows)
	report := BuildReportFromCorpus(Corpus{Events: rows}, now, "approval")
	if report.Approvals == nil || report.Approvals.Requests != 5 || report.Approvals.Decisions != 4 || report.Approvals.DecisionSources["policy"] != 4 {
		t.Fatalf("INSTRUMENT_INVALID existing approval pipeline: %+v", report.Approvals)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID marshal: %v", err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("INSTRUMENT_INVALID report decode: %v", err)
	}
	var approvals map[string]json.RawMessage
	if err := json.Unmarshal(payload["approvals"], &approvals); err != nil {
		t.Fatalf("INSTRUMENT_INVALID approval decode: %v", err)
	}
	countBytes, exists := approvals["full_autonomy_auto_approved"]
	if !exists {
		t.Fatal("FULL_AUTO_RETAINED_COUNT_MISSING: approval history report does not expose the retained Full-autonomy allow count")
	}
	var count int
	if err := json.Unmarshal(countBytes, &count); err != nil {
		t.Fatalf("FULL_AUTO_RETAINED_COUNT_INVALID: %v", err)
	}
	if count != 2 {
		t.Fatalf("FULL_AUTO_RETAINED_COUNT_WRONG: got %d want 2; deny, guarded, requested-only, grant reuse, unrelated family and duplicate are opposed controls", count)
	}
}

func TestFullAutonomyCountGeneralApprovalMetricsHealthy(t *testing.T) {
	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	rows := retainedFullCountFixture(now)
	admitRetainedFullCountFixture(t, rows)
	report := BuildReportFromCorpus(Corpus{Events: rows}, now, "approval")
	a := report.Approvals
	if a == nil || a.Requests != 5 || a.Decisions != 4 || a.Presented != 0 || a.Timeouts != 0 || a.DecisionSources["policy"] != 4 || a.GrantReuseByScope["project"] != 1 || a.ActionClassRecurrences != 4 {
		t.Fatalf("GENERAL_APPROVAL_METRICS_CHANGED: %+v", a)
	}
	if report.Limits.RetentionDays != 30 || report.Limits.MaxRowsPerSource != DefaultMaxLines || report.Limits.MaxBytesPerSource != DefaultMaxReadBytes {
		t.Fatalf("RETENTION_LIMITS_CHANGED: %+v", report.Limits)
	}
}

func TestFullAutonomyCountRetentionDuplicateAndCorruptionHealthy(t *testing.T) {
	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	rows := retainedFullCountFixture(now)
	recent := rows[1]
	old := recent
	old.ID, old.ApprovalID, old.ObservedAt = "old-full", "old-full", now.Add(-31*24*time.Hour)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.jsonl"), filepath.Join(dir, "second.jsonl")
	write := func(path string, items []Event, broken bool) {
		t.Helper()
		var data []byte
		for _, row := range items {
			b, err := json.Marshal(row)
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, b...)
			data = append(data, '\n')
		}
		if broken {
			data = append(data, []byte("{broken\n")...)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(first, []Event{recent, old}, true)
	write(second, []Event{recent}, false)
	report := BuildReport([]string{first, second}, now, "approval")
	if report.UniqueEvents != 1 || report.ExpiredRows != 1 || report.InvalidRows != 1 || report.DuplicateRows != 1 || report.Approvals == nil || report.Approvals.Decisions != 1 {
		t.Fatalf("RETAINED_READER_CONTROL_FAILED: unique=%d expired=%d invalid=%d duplicate=%d metrics=%+v", report.UniqueEvents, report.ExpiredRows, report.InvalidRows, report.DuplicateRows, report.Approvals)
	}
}

func TestFullAutonomyCountMissingEvidenceIsNotCompleteZeroHealthy(t *testing.T) {
	now := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	absent := filepath.Join(t.TempDir(), "absent.jsonl")
	report := BuildReport([]string{absent}, now, "approval")
	if report.Approvals != nil || !report.Sources["absent.jsonl"].Missing || len(report.Coverage) != 1 || report.Coverage[0].Family != "approval" || report.Coverage[0].Status != "no_data" {
		t.Fatalf("MISSING_EVIDENCE_SILENT_COMPLETE_ZERO: approvals=%+v sources=%+v coverage=%+v", report.Approvals, report.Sources, report.Coverage)
	}
	if _, err := os.Stat(absent); !os.IsNotExist(err) {
		t.Fatalf("REPORT_MUTATED_MISSING_JOURNAL: %v", err)
	}
}
