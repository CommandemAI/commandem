package interactionevents

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/privacy"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func reliabilityRow(id, stage, outcome string, ms int64, at time.Time) Event {
	return Event{SchemaVersion: 1, ID: id, Family: "mobile", Stage: stage, Outcome: outcome, ObservedAt: at, ElapsedMS: ms, Producer: "ios_app", Redaction: "content-free"}
}
func writeReliabilityRows(t *testing.T, rows []Event, extra string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "events.jsonl")
	var data []byte
	for _, e := range rows {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, append(b, '\n')...)
	}
	data = append(data, extra...)
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func reliabilityNamed(t *testing.T, r ReliabilityReport, name string) ReliabilityMetric {
	t.Helper()
	for _, m := range r.Metrics {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("missing %s", name)
	return ReliabilityMetric{}
}
func TestReliabilityDenominatorIncludesIncompleteAndRejectsUnpairedOrInvalidJoins(t *testing.T) {
	now := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	start := now.Add(-time.Minute)
	end := start.Add(time.Second)
	rows := []Event{
		reliabilityRow("good", "chat_send_started", "", 0, start), reliabilityRow("good", "chat_stream_finished", "success", 500, end),
		reliabilityRow("incomplete", "chat_send_started", "", 0, start),
		reliabilityRow("orphan", "chat_stream_finished", "success", 12, end),
		reliabilityRow("unknown-clock", "chat_send_started", "", 0, start), reliabilityRow("unknown-clock", "chat_stream_finished", "failed", 0, end),
		reliabilityRow("inverted", "chat_send_started", "", 0, end), reliabilityRow("inverted", "chat_stream_finished", "success", 7, start),
		reliabilityRow("future", "chat_send_started", "", 0, start), reliabilityRow("future", "chat_stream_finished", "success", 7, now.Add(time.Second)),
		reliabilityRow("route", "chat_send_started", "", 0, start), reliabilityRow("route", "chat_stream_finished", "success", 4, end),
	}
	rows[10].Provider = "codex"
	rows[11].Provider = "claude"
	p := writeReliabilityRows(t, append(rows, rows[0]), "{torn\n")
	before, _ := os.ReadFile(p)
	r, err := BuildReliability([]string{p, filepath.Join(t.TempDir(), "missing.jsonl")}, now, "mobile", privacy.ModeStandard)
	if err != nil {
		t.Fatal(err)
	}
	m := reliabilityNamed(t, r, "chat_stream")
	if m.Starts != 6 || m.Completed != 2 || m.Incomplete != 4 || m.OrphanTerminals != 1 || m.Ambiguous != 1 || m.ClockAnomalies != 2 {
		t.Fatalf("bad counts %+v", m)
	}
	if m.Successes != 1 || m.SuccessRate == nil || *m.SuccessRate != 1.0/6 {
		t.Fatalf("completion-only rate %+v", m)
	}
	if m.Latency.Samples != 1 || m.Latency.Unknown != 1 || m.Latency.P50 == nil || *m.Latency.P50 != 500 || *m.Latency.P95 != 500 {
		t.Fatalf("timing %+v", m.Latency)
	}
	if r.Invalid != 1 || r.Duplicates != 1 || r.SourceStatus["missing.jsonl"] != "missing" {
		t.Fatalf("coverage %+v", r)
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatal("read modified evidence")
	}
}
func TestReliabilityNoDataAndPrivacyAreNotMeasuredZero(t *testing.T) {
	now := time.Now()
	p := writeReliabilityRows(t, []Event{reliabilityRow("only-end", "pair_finished", "success", 10, now.Add(-time.Second))}, "")
	r, err := BuildReliability([]string{p}, now, "mobile", privacy.ModeStrict)
	if err != nil {
		t.Fatal(err)
	}
	m := reliabilityNamed(t, r, "pairing")
	if m.SuccessRate != nil || m.Latency.P50 != nil || m.OrphanTerminals != 1 {
		t.Fatalf("orphan implies evidence %+v", m)
	}
	m = reliabilityNamed(t, r, "chat_stream")
	if m.Status != "no_data" || m.Latency.P50 != nil {
		t.Fatalf("missing producer measured as zero %+v", m)
	}
	r, err = BuildReliability([]string{p}, now, "", privacy.ModeIncognito)
	if err != nil || r.Status != "suppressed_incognito" || len(r.Metrics) != 0 || len(r.Sources) != 0 || len(r.SourceStatus) != 0 {
		t.Fatalf("incognito read %+v %v", r, err)
	}
	e := reliabilityRow("excluded", "pair_requested", "", 0, now)
	e.PrivacyMode = "strict"
	p = writeReliabilityRows(t, []Event{e}, "")
	r, err = BuildReliability([]string{p}, now, "", privacy.ModeStandard)
	if err != nil || r.PrivacyExcluded != 1 {
		t.Fatalf("privacy row admitted %+v %v", r, err)
	}
	if _, err = BuildReliability([]string{p}, now, "chat", privacy.ModeStandard); err == nil {
		t.Fatal("unsupported family accepted")
	}
}
func TestReliabilityAppReleaseAndAmbiguousTerminalControls(t *testing.T) {
	now := time.Now()
	start := now.Add(-time.Minute)
	app := func(id, stage, build string, ms int64) Event {
		return Event{SchemaVersion: 1, ID: id, Family: "app", Stage: stage, Outcome: "ready", Source: "process", Surface: "app", AppVersion: "1.0", AppBuild: build, AppRevision: "abc123", ElapsedMS: ms, ObservedAt: start.Add(time.Duration(ms) * time.Millisecond), Producer: "desktop", Redaction: "content-free"}
	}
	rows := []Event{app("private-lifecycle-one", "launched", "44", 0), app("private-lifecycle-one", "launch_ready", "44", 400), app("private-lifecycle-two", "launched", "unknown", 0), app("private-lifecycle-two", "launch_ready", "unknown", 500)}
	p := writeReliabilityRows(t, rows, "")
	r, err := BuildReliability([]string{p}, now, "app", privacy.ModeStrict)
	if err != nil {
		t.Fatal(err)
	}
	known, unknown := false, false
	for _, m := range r.Metrics {
		if m.Name != "launch_ready" {
			continue
		}
		if m.Release == "unknown_build" {
			unknown = m.Latency.Unknown == 1 && m.Latency.P50 == nil
		} else {
			known = m.Latency.Samples == 1 && *m.Latency.P50 == 400
		}
	}
	if !known || !unknown {
		t.Fatalf("release attribution %+v", r.Metrics)
	}
	s := reliabilitySpecs[0]
	a := reliabilityRow("approval", "requested", "", 0, start)
	a.Family = "approval"
	b := a
	b.Stage = "resolved"
	b.Outcome = "allow"
	b.ElapsedMS = 100
	b.ObservedAt = start.Add(time.Second)
	b.Source = "mobile"
	c := b
	c.Stage = "expired"
	c.Outcome = "timeout"
	m := projectReliability(s, "not_attributed", []Event{a, b, c}, now)
	if m.Ambiguous != 1 || m.Completed != 0 || m.Latency.P50 != nil {
		t.Fatalf("two endings selected arbitrarily %+v", m)
	}
	m = projectReliability(s, "not_attributed", []Event{a, b}, now)
	if m.DecisionSources["mobile"] != 1 || m.Successes != 1 {
		t.Fatalf("decision attribution %+v", m)
	}
	a.ElapsedMS = 200
	b.ElapsedMS = 100
	m = projectReliability(s, "not_attributed", []Event{a, b}, now)
	if m.ClockAnomalies != 1 || m.Completed != 0 {
		t.Fatalf("elapsed clock reversal admitted %+v", m)
	}
	a.ElapsedMS = 0

	c.Outcome = "allow"
	c.Source = "timeout"
	m = projectReliability(s, "not_attributed", []Event{a, c}, now)
	if m.Successes != 0 || m.Outcomes["timeout"] != 1 {
		t.Fatalf("timeout allow misattributed %+v", m)
	}
	data, _ := json.Marshal(r)
	if strings.Contains(string(data), "private-lifecycle-one") || strings.Contains(string(data), "private-lifecycle-two") {
		t.Fatal("aggregate contains lifecycle IDs")
	}
}

func TestJournalReadFailureIsExplicitRatherThanEmptyEvidence(t *testing.T) {
	rows, stats := ReadBounded(filepath.Join(t.TempDir(), "absent.jsonl"), DefaultReadOptions(time.Now()))
	if len(rows) != 0 || !stats.Missing || stats.Unavailable {
		t.Fatalf("missing %+v", stats)
	}
	rows, stats = ReadBounded(t.TempDir(), DefaultReadOptions(time.Now()))
	if len(rows) != 0 || stats.Missing || !stats.Unavailable {
		t.Fatalf("unreadable %+v", stats)
	}
	r, err := BuildReliability([]string{t.TempDir()}, time.Now(), "mobile", privacy.ModeStandard)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range r.SourceStatus {
		if status != "non_regular_refused" {
			t.Fatal(status)
		}
	}
}

// TestReliabilityProjectsGoNotificationSends closes Mission 602 task 4's
// notification half: RecordGoNotification's requested->submitted/failed pairs
// already had a validated schema but were excluded from BuildReliability's
// family allowlist, so they never reached the same discriminating reliability
// report voice/app/approval/mobile already get.
func TestReliabilityProjectsGoNotificationSends(t *testing.T) {
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	start := now.Add(-time.Minute)
	end := start.Add(time.Second)
	notifRow := func(id, stage, outcome string, ms int64, at time.Time) Event {
		// A unique per-row ID (NewID() in production), joined by the SHARED
		// NotificationID; both rows carry Attempt 1 like RecordGoNotification.
		return Event{SchemaVersion: 1, ID: id + "-" + stage, Family: "notification", Stage: stage, Outcome: outcome,
			NotificationID: id, Source: "auth", Surface: "osascript", Attempt: 1, ObservedAt: at, ElapsedMS: ms,
			Producer: "go_cli", Redaction: "content-free"}
	}
	rows := []Event{
		notifRow("ok", "requested", "", 0, start), notifRow("ok", "submitted", "attempted", 40, end),
		notifRow("err", "requested", "", 0, start), notifRow("err", "failed", "error", 5, end),
	}
	p := writeReliabilityRows(t, rows, "")
	r, err := BuildReliability([]string{p}, now, "notification", privacy.ModeStandard)
	if err != nil {
		t.Fatal(err)
	}
	m := reliabilityNamed(t, r, "go_cli_send")
	if m.Starts != 2 || m.Completed != 2 || m.Successes != 1 {
		t.Fatalf("bad counts %+v", m)
	}
	if m.Outcomes["attempted"] != 1 || m.Outcomes["error"] != 1 {
		t.Fatalf("outcomes not bucketed, fell through to unknown: %+v", m.Outcomes)
	}
	if m.SuccessRate == nil || *m.SuccessRate != 0.5 {
		t.Fatalf("success rate %+v", m.SuccessRate)
	}
}
