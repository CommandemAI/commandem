package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func retainedFullCountCommandFixture(t *testing.T) ([]string, map[string][]byte) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", root)
	paths := interactionJournalPaths()
	if len(paths) != 3 {
		t.Fatal("INSTRUMENT_INVALID: expected three private journal paths")
	}
	for _, path := range paths {
		if filepath.Dir(path) != root {
			t.Fatal("INSTRUMENT_INVALID: journal escaped private support root")
		}
	}
	now := time.Now().UTC()
	event := func(id, approval, stage, outcome, source, surface string) interactionevents.Event {
		return interactionevents.Event{SchemaVersion: interactionevents.SchemaVersion,
			ID: id, ApprovalID: approval, Family: "approval", Stage: stage,
			Outcome: outcome, Source: source, Surface: surface, ObservedAt: now,
			Provider: "codex", ProjectID: "synthetic-private-project", SessionID: "synthetic-private-session",
			ActionClass: "command", Producer: "go_proxy", Redaction: "content-free"}
	}
	a := event("full-a", "full-a", "resolved", "allow", "policy", "full_autonomy")
	b := event("full-b", "full-b", "resolved", "allow", "policy", "full_autonomy")
	old := a
	old.ID, old.ApprovalID, old.ObservedAt = "expired-full", "expired-full", now.Add(-31*24*time.Hour)
	dropped := event("capture-loss", "", "capture_error", "queue_full", "", "")
	dropped.DroppedCount = 3
	rows := []interactionevents.Event{
		event("full-a", "full-a", "requested", "", "provider", "provider"), a,
		event("full-b", "full-b", "requested", "", "provider", "provider"), b,
		event("denied", "denied", "requested", "", "provider", "provider"),
		event("denied", "denied", "resolved", "deny", "policy", "policy"),
		event("guarded", "guarded", "requested", "", "provider", "provider"),
		event("guarded", "guarded", "resolved", "allow", "policy", "policy"),
		event("requested-only", "requested-only", "requested", "", "provider", "full_autonomy"),
		old, dropped,
	}
	write := func(path string, events []interactionevents.Event, corrupt bool) []byte {
		t.Helper()
		var data []byte
		for _, e := range events {
			if err := e.Validate(); err != nil {
				t.Fatalf("INSTRUMENT_INVALID fixture: %v", err)
			}
			line, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, line...)
			data = append(data, '\n')
		}
		if corrupt {
			data = append(data, []byte("{broken\n")...)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := map[string][]byte{
		paths[0]: write(paths[0], rows, true),
		paths[1]: write(paths[1], []interactionevents.Event{a}, false),
	}
	return paths, before
}

func assertRetainedFullCountJournalsUnchanged(t *testing.T, paths []string, before map[string][]byte) {
	t.Helper()
	for path, expected := range before {
		actual, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(actual, expected) {
			t.Fatalf("METRICS_REWROTE_JOURNAL: %v", err)
		}
	}
	if _, err := os.Stat(paths[2]); !os.IsNotExist(err) {
		t.Fatalf("METRICS_CREATED_MISSING_JOURNAL: %v", err)
	}
}

func TestMetricsFullAutonomyCountHumanAndJSON(t *testing.T) {
	paths, before := retainedFullCountCommandFixture(t)
	for _, args := range [][]string{{"metrics", "--family", "approval"}, {"metrics"}} {
		code, output := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("metrics exit=%d: %s", code, output)
		}
		for _, want := range []string{
			"Full-autonomy auto-approvals recorded: 2 (retained evidence, up to 30 days; not an executed-command count).",
			"Approval history is not exhaustive: incognito excluded; asynchronous capture, retention and bounded reads apply",
			"1 missing sources, 0 unavailable sources, 1 invalid rows, 1 expired rows",
			"3 recorded capture losses",
		} {
			if !strings.Contains(output, want) {
				t.Fatalf("FULL_AUTO_HISTORY_HUMAN_MISSING %q: %s", want, output)
			}
		}
		for _, identity := range []string{"synthetic-private-project", "synthetic-private-session", "full-a", "full-b"} {
			if strings.Contains(output, identity) {
				t.Fatalf("FULL_AUTO_HISTORY_IDENTITY_LEAK: %q", identity)
			}
		}
	}
	for _, args := range [][]string{{"metrics", "--family", "approval", "--json"}, {"metrics", "--json"}} {
		code, output := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("metrics JSON exit=%d: %s", code, output)
		}
		var payload struct {
			Metrics interactionevents.Report `json:"metrics"`
		}
		if err := json.Unmarshal([]byte(output), &payload); err != nil {
			t.Fatal(err)
		}
		a := payload.Metrics.Approvals
		if a == nil || a.FullAutonomyAutoApproved != 2 || a.Requests != 5 || a.Decisions != 4 || a.DecisionSources["policy"] != 4 || a.DroppedEvents != 3 {
			t.Fatalf("FULL_AUTO_HISTORY_JSON_OR_GENERAL_METRICS: %+v", a)
		}
		m := payload.Metrics
		if m.Limits.RetentionDays != 30 || m.InvalidRows != 1 || m.ExpiredRows != 1 || m.DuplicateRows != 1 || !m.Sources["interaction_ios_import.jsonl"].Missing {
			t.Fatalf("FULL_AUTO_HISTORY_LIMITS_LOST: %+v", m)
		}
	}
	assertRetainedFullCountJournalsUnchanged(t, paths, before)
}

func TestMetricsFullAutonomyObservedZeroIsExplicit(t *testing.T) {
	paths, _ := retainedFullCountCommandFixture(t)
	now := time.Now().UTC()
	e := interactionevents.Event{SchemaVersion: interactionevents.SchemaVersion, ID: "guarded-only",
		ApprovalID: "guarded-only", Family: "approval", Stage: "resolved", Outcome: "allow",
		Source: "policy", Surface: "policy", ObservedAt: now, Producer: "go_proxy", Redaction: "content-free"}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths[0], append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(paths[1]); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "metrics", "--family", "approval", "--json")
	if code != 0 {
		t.Fatalf("exit=%d: %s", code, output)
	}
	if !strings.Contains(output, `"full_autonomy_auto_approved": 0`) {
		t.Fatalf("OBSERVED_ZERO_OMITTED: %s", output)
	}
	code, output = execVerb(t, "metrics", "--family", "approval")
	if code != 0 || !strings.Contains(output, "Full-autonomy auto-approvals recorded: 0") || !strings.Contains(output, "not exhaustive") {
		t.Fatalf("OBSERVED_ZERO_HUMAN_NOT_DISCLOSED: %d %s", code, output)
	}
}

func TestMetricsFullAutonomyMissingEvidenceIsNotObserved(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", root)
	paths := interactionJournalPaths()
	code, output := execVerb(t, "metrics", "--family", "approval")
	if code != 0 || !strings.Contains(output, "Full-autonomy auto-approvals: not observed in retained evidence.") || strings.Contains(output, "auto-approvals recorded: 0") || !strings.Contains(output, "3 missing sources") || !strings.Contains(output, "not exhaustive") {
		t.Fatalf("MISSING_HISTORY_SILENT_ZERO: %d %s", code, output)
	}
	code, output = execVerb(t, "metrics", "--family", "approval", "--json")
	if code != 0 {
		t.Fatalf("exit=%d: %s", code, output)
	}
	var payload struct {
		Metrics interactionevents.Report `json:"metrics"`
	}
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Metrics.Approvals != nil || len(payload.Metrics.Coverage) != 1 || payload.Metrics.Coverage[0].Status != "no_data" {
		t.Fatalf("MISSING_JSON_FALSE_OBSERVATION: %+v", payload.Metrics)
	}
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("REPORT_CREATED_JOURNAL: %v", err)
		}
	}
}

func TestMetricsFullAutonomyUsesReportLimitsAndAvailability(t *testing.T) {
	var output bytes.Buffer
	report := interactionevents.Report{Approvals: &interactionevents.ApprovalMetrics{FullAutonomyAutoApproved: 2, DroppedEvents: 6},
		Limits:      interactionevents.ReadLimits{RetentionDays: 7, MaxRowsPerSource: 123, MaxBytesPerSource: 456},
		Sources:     map[string]interactionevents.ReadStats{"a": {Missing: true}, "b": {Unavailable: true}, "c": {}},
		InvalidRows: 2, ExpiredRows: 3, TruncatedRows: 4, TruncatedBytes: 5}
	writeFullAutonomyApprovalHistory(&output, report)
	for _, want := range []string{"up to 7 days", "up to 123 rows / 456 bytes", "1 missing sources, 1 unavailable sources, 2 invalid rows, 3 expired rows, 4 volume-omitted rows, 5 omitted bytes, 6 recorded capture losses", "not exhaustive"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("REPORT_LIMIT_NOT_DELIVERED %q: %s", want, output.String())
		}
	}
}

func TestMetricsFullAutonomyOtherFamilyDoesNotGainHistoryLine(t *testing.T) {
	paths, before := retainedFullCountCommandFixture(t)
	code, output := execVerb(t, "metrics", "--family", "chat")
	if code != 0 || strings.Contains(output, "Full-autonomy") || strings.Contains(output, "Approval history") {
		t.Fatalf("OTHER_FAMILY_HISTORY_LEAK: %d %s", code, output)
	}
	assertRetainedFullCountJournalsUnchanged(t, paths, before)
}
