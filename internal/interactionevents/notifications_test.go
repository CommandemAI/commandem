package interactionevents

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func notificationEvent(id, stage, source, surface, action string) Event {
	return Event{
		SchemaVersion: SchemaVersion, ID: id, Family: "notification", Stage: stage,
		ObservedAt: time.Unix(10, 0), NotificationID: id, Source: source,
		Surface: surface, ActionClass: action, PrivacyMode: "unknown",
		Producer: "macos_app", Redaction: "content-free",
	}
}

func TestNotificationContractRejectsUnknownOrUnboundEvidence(t *testing.T) {
	valid := notificationEvent("notification-1", "acted", "plan", "notification_center", "approve")
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid notification: %v", err)
	}
	for name, mutate := range map[string]func(*Event){
		"stage":   func(e *Event) { e.Stage = "delivered" },
		"source":  func(e *Event) { e.Source = "private title" },
		"surface": func(e *Event) { e.Surface = "unknown" },
		"id":      func(e *Event) { e.NotificationID = "" },
		"action":  func(e *Event) { e.ActionClass = "" },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := valid
			mutate(&candidate)
			if err := candidate.Validate(); err == nil {
				t.Fatal("expected validation failure")
			}
		})
	}
}

func TestNotificationRequestedRequiresPositiveAttempt(t *testing.T) {
	requested := notificationEvent("notification-1", "requested", "plan", "native", "")
	requested.Attempt = 1
	if err := requested.Validate(); err != nil {
		t.Fatalf("valid requested notification: %v", err)
	}
	requested.Attempt = 0
	if err := requested.Validate(); err == nil {
		t.Fatal("expected missing attempt to fail validation")
	}
}

func TestNotificationMetricsKeepSubmissionDistinctFromObservedPresentation(t *testing.T) {
	events := []Event{
		notificationEvent("n1", "submitted", "plan", "native", ""),
		notificationEvent("n1", "presented", "plan", "notification_center", ""),
		notificationEvent("n1", "acted", "plan", "notification_center", "approve"),
		notificationEvent("n1", "acted", "plan", "notification_center", "approve"),
		notificationEvent("n2", "submitted", "message", "osascript", ""),
		notificationEvent("n2", "opened", "message", "native", "default"),
		notificationEvent("n3", "suppressed", "review", "native", ""),
		notificationEvent("n4", "cleared", "run", "notification_center", "clear_all"),
	}
	metrics := buildNotificationMetrics(events, time.Unix(20, 0))
	if metrics == nil {
		t.Fatal("missing notification metrics")
	}
	if metrics.Submitted != 2 || metrics.Presented != 1 || metrics.Opened != 1 ||
		metrics.Acted != 1 || metrics.Cleared != 1 || metrics.Suppressed != 1 {
		t.Fatalf("unexpected funnel: %+v", metrics)
	}
	if metrics.SubmissionToOpenRate != 0.5 || metrics.PresentationToAction != 1 {
		t.Fatalf("unexpected rates: %+v", metrics)
	}
	if metrics.Actions["approve"] != 1 || metrics.Sources["plan"] != 3 {
		t.Fatalf("unexpected groups: %+v", metrics)
	}
}

func TestNotificationMetricsRatesRequireJoinedLifecycleEvidence(t *testing.T) {
	events := []Event{
		notificationEvent("submitted-opened", "submitted", "plan", "native", ""),
		notificationEvent("submitted-opened", "opened", "plan", "native", "default"),
		notificationEvent("submitted-only", "submitted", "message", "native", ""),
		notificationEvent("presented-acted", "presented", "review", "notification_center", ""),
		notificationEvent("presented-acted", "acted", "review", "notification_center", "open"),
		notificationEvent("orphan-open", "opened", "system", "native", "default"),
		notificationEvent("orphan-action", "acted", "system", "notification_center", "settings"),
	}

	metrics := buildNotificationMetrics(events, time.Unix(20, 0))
	if metrics.SubmissionToOpenRate != 0.5 {
		t.Fatalf("orphan open inflated submission rate: %+v", metrics)
	}
	if metrics.PresentationToAction != 1 {
		t.Fatalf("orphan action inflated presentation rate: %+v", metrics)
	}
}

func TestNotificationMetricsMeasureAttemptsLatencyAndStaleNativeSubmissions(t *testing.T) {
	now := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	at := func(event Event, stamp time.Time) Event {
		event.ObservedAt = stamp
		return event
	}
	request1 := notificationEvent("n1", "requested", "plan", "native", "")
	request1.Attempt = 1
	request2 := notificationEvent("n1", "requested", "plan", "native", "")
	request2.Attempt = 2
	submitted := notificationEvent("n1", "submitted", "plan", "native", "")
	submitted.Outcome = "accepted"
	presented := notificationEvent("n1", "presented", "plan", "notification_center", "")
	acted := notificationEvent("n1", "acted", "plan", "notification_center", "approve")
	stale := notificationEvent("stale", "submitted", "message", "native", "")
	stale.Outcome = "accepted"
	fallback := notificationEvent("fallback", "submitted", "message", "osascript", "")
	fallback.Outcome = "attempted"

	metrics := buildNotificationMetrics([]Event{
		at(request1, now.Add(-2*time.Hour)),
		at(request2, now.Add(-90*time.Minute)),
		at(submitted, now.Add(-time.Minute)),
		at(presented, now.Add(-50*time.Second)),
		at(acted, now.Add(-20*time.Second)),
		at(stale, now.Add(-25*time.Hour)),
		at(fallback, now.Add(-26*time.Hour)),
	}, now)

	if metrics.Requests != 2 || metrics.DuplicateRequests != 1 || metrics.DuplicateRequestRate != 0.5 {
		t.Fatalf("duplicate request metrics=%+v", metrics)
	}
	if metrics.PresentationActionP50 != 30_000 || metrics.PresentationActionP95 != 30_000 {
		t.Fatalf("action latency metrics=%+v", metrics)
	}
	if metrics.NativeSubmissions != 2 || metrics.StaleSubmissions != 1 || metrics.StaleSubmissionRate != 0.5 {
		t.Fatalf("stale native metrics=%+v", metrics)
	}
}

func TestNotificationOpenLatencyUsesLatestSubmissionAndExactIdentity(t *testing.T) {
	now := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	at := func(event Event, stamp time.Time) Event {
		event.ObservedAt = stamp
		return event
	}
	first := notificationEvent("n1", "submitted", "plan", "native", "")
	first.Attempt = 1
	first.Outcome = "accepted"
	replacement := first
	replacement.Attempt = 2
	opened := notificationEvent("n1", "opened", "plan", "native", "default")
	opened.Attempt = 2
	orphan := notificationEvent("orphan", "opened", "plan", "native", "default")

	metrics := buildNotificationMetrics([]Event{
		at(first, now.Add(-10*time.Minute)),
		at(replacement, now.Add(-2*time.Minute)),
		at(opened, now.Add(-time.Minute)),
		at(orphan, now),
	}, now)
	if metrics.SubmissionToOpenP50 != 60_000 || metrics.SubmissionToOpenP95 != 60_000 {
		t.Fatalf("open latency should join the latest exact submission: %+v", metrics)
	}
}

func TestNotificationStalenessKeepsEveryAcceptedAttempt(t *testing.T) {
	now := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	at := func(event Event, stamp time.Time) Event {
		event.ObservedAt = stamp
		return event
	}
	first := notificationEvent("n1", "submitted", "plan", "native", "")
	first.Attempt = 1
	first.Outcome = "accepted"
	replacement := first
	replacement.Attempt = 2
	opened := notificationEvent("n1", "opened", "plan", "native", "default")
	opened.Attempt = 2

	metrics := buildNotificationMetrics([]Event{
		at(first, now.Add(-25*time.Hour)),
		at(replacement, now.Add(-2*time.Minute)),
		at(opened, now.Add(-time.Minute)),
	}, now)
	if metrics.NativeSubmissions != 2 || metrics.StaleSubmissions != 1 ||
		metrics.StaleSubmissionRate != 0.5 {
		t.Fatalf("a newer resolved duplicate must not erase an older unresolved attempt: %+v", metrics)
	}
}

// TestRecordGoNotification_SuccessWritesRequestedAndSubmitted covers the Go
// CLI producer (the `commandem notify` attention watcher and triggers/
// automations notify actions) rather than the macOS app's native path: a
// successful send records a requested+submitted pair under one shared
// notification id, content-free, with "attempted" (not "accepted") because
// osascript/notify-send give no OS delivery acknowledgement.
func TestRecordGoNotification_SuccessWritesRequestedAndSubmitted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify.jsonl")
	journal := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return time.Unix(100, 0) }}
	RecordGoNotification(journal, "attention", "osascript", nil)

	events, stats := Read(path)
	if stats.Invalid != 0 || len(events) != 2 {
		t.Fatalf("events=%+v stats=%+v", events, stats)
	}
	if events[0].NotificationID == "" || events[0].NotificationID != events[1].NotificationID {
		t.Fatalf("expected both rows to share one notification id: %+v", events)
	}
	if events[0].Stage != "requested" || events[0].Attempt != 1 {
		t.Fatalf("expected a requested row with attempt 1, got %+v", events[0])
	}
	if events[1].Stage != "submitted" || events[1].Outcome != "attempted" {
		t.Fatalf("expected submitted/attempted, got %+v", events[1])
	}
	for _, e := range events {
		if e.Source != "attention" || e.Surface != "osascript" || e.Producer != "go_cli" {
			t.Fatalf("unexpected routing metadata: %+v", e)
		}
	}
}

// TestRecordGoNotification_FailureWritesFailedStage covers the sendErr != nil
// path: the terminal row is "failed", never a fabricated success.
func TestRecordGoNotification_FailureWritesFailedStage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify.jsonl")
	journal := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return time.Unix(100, 0) }}
	RecordGoNotification(journal, "system", "notify_send", errors.New("exec: notify-send: not found"))

	events, stats := Read(path)
	if stats.Invalid != 0 || len(events) != 2 {
		t.Fatalf("events=%+v stats=%+v", events, stats)
	}
	if events[1].Stage != "failed" || events[1].Outcome != "error" {
		t.Fatalf("expected failed/error terminal row, got %+v", events[1])
	}
	// No exec error text, command output, or path ever reaches the row.
	if events[1].Reason != "" || events[1].FailureClass != "" {
		t.Fatalf("expected no free-form error content, got %+v", events[1])
	}
}

// TestRecordGoNotification_RealCallSiteSourcesValidate pins every source
// string an actual cmd/commandem call site passes to RecordGoNotification
// (authalert.go "auth", claudecheck.go "claude-version", clis.go
// "cli-health", screenshots.go "screenshot"). Each previously shipped
// silently dropping its evidence: none were in notificationSourceSet, so
// validateNotificationEvent rejected both rows and Append's best-effort
// contract swallowed the error with no visible failure anywhere. Adding a
// new call site with an unlisted source must fail this test, not ship silent.
func TestRecordGoNotification_RealCallSiteSourcesValidate(t *testing.T) {
	for _, source := range []string{"auth", "claude-version", "cli-health", "screenshot"} {
		path := filepath.Join(t.TempDir(), "notify.jsonl")
		journal := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return time.Unix(100, 0) }}
		RecordGoNotification(journal, source, "osascript", nil)

		events, stats := Read(path)
		if stats.Invalid != 0 || len(events) != 2 {
			t.Fatalf("source %q: events=%+v stats=%+v (dropped -- not in notificationSourceSet)", source, events, stats)
		}
	}
}

// TestRecordGoNotification_FeedsNotificationMetrics proves the Go CLI
// producer lands in the same report.Notifications aggregation path the
// macOS app's producer already uses (Mission 602 task 4's "same reporting
// path" requirement), not a parallel, uncounted stream.
func TestRecordGoNotification_FeedsNotificationMetrics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify.jsonl")
	journal := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return time.Unix(100, 0) }}
	RecordGoNotification(journal, "attention", "osascript", nil)
	RecordGoNotification(journal, "system", "notify_send", errors.New("boom"))

	report := BuildReportFromCorpus(Load([]string{path}, DefaultReadOptions(time.Unix(200, 0))), time.Unix(200, 0), "")
	if report.Notifications == nil {
		t.Fatal("expected notification metrics to be populated")
	}
	if report.Notifications.Requests != 2 || report.Notifications.Submitted != 1 || report.Notifications.Failed != 1 {
		t.Fatalf("unexpected notification metrics: %+v", report.Notifications)
	}
}

// Trigger (unit 5, 2026-11-04): `metrics --family notification` showed 3
// presented / 0 opened / 0 acted on a heavily used app. `acted` counts
// dismissals, so it is not "the notification led to the item".
func TestNotificationMetricsSplitDismissedFromActedOnItem(t *testing.T) {
	events := []Event{
		notificationEvent("dismissed", "presented", "plan", "notification_center", ""),
		notificationEvent("dismissed", "acted", "plan", "notification_center", "dismiss"),
		notificationEvent("approved", "presented", "plan", "notification_center", ""),
		notificationEvent("approved", "acted", "plan", "notification_center", "approve"),
		notificationEvent("clicked", "submitted", "run", "native", ""),
		notificationEvent("clicked", "opened", "run", "native", "default"),
		notificationEvent("ignored", "submitted", "run", "native", ""),
		notificationEvent("settings", "presented", "update", "notification_center", ""),
		notificationEvent("settings", "acted", "update", "notification_center", "settings"),
		notificationEvent("muted", "suppressed", "update", "native", ""),
		notificationEvent("orphan", "acted", "system", "notification_center", "open"),
		// CLI-sent notifications (osascript, notify-send) cannot report an open,
		// so they must not sit in the rate's denominator.
		notificationEvent("cli-1", "submitted", "cli-health", "osascript", ""),
		notificationEvent("cli-2", "submitted", "cli-health", "notify_send", ""),
	}
	m := buildNotificationMetrics(events, time.Unix(20, 0))
	// Existing meaning is unchanged: every acted row, dismissals included.
	if m.Acted != 4 {
		t.Fatalf("acted must keep counting every action: %+v", m)
	}
	if m.Dismissed != 1 || m.ActedOnItem != 2 {
		t.Fatalf("dismissed=%d acted_on_item=%d: %+v", m.Dismissed, m.ActedOnItem, m)
	}
	// Shown: a submitted or presented row exists (suppressed and the orphan have none). Led to the item: approved, clicked.
	if m.Shown != 7 || m.ShownOpenable != 5 || m.ShownUnopenable != 2 {
		t.Fatalf("shown=%d openable=%d unopenable=%d: %+v", m.Shown, m.ShownOpenable, m.ShownUnopenable, m)
	}
	if m.LedToItem != 2 || m.LedToItemRate != 0.4 || m.OrphanLed != 1 {
		t.Fatalf("led=%d rate=%v orphan=%d: %+v", m.LedToItem, m.LedToItemRate, m.OrphanLed, m)
	}
}

// Trigger (unit 5): rare notification rows shared interaction_go.jsonl with
// ~1000 approval rows an hour, so the 20000-row cap evicted them within a day.
func TestGoNotificationEvidenceHasDedicatedJournal(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	RecordGoNotification(DefaultJournal(), "attention", "osascript", nil)

	if events, _ := Read(NotificationJournal().Path); len(events) != 2 {
		t.Fatalf("expected the requested+submitted pair in the notification journal, got %+v", events)
	}
	if events, _ := Read(DefaultJournal().Path); len(events) != 0 {
		t.Fatalf("notification rows must not share the busy approval journal: %+v", events)
	}
}

func TestNotificationRowsSurviveApprovalChatter(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	RecordGoNotification(DefaultJournal(), "attention", "osascript", nil)
	busy := DefaultJournal()
	busy.MaxLines = 10
	for i := 0; i < 40; i++ {
		id := NewID()
		_, err := busy.Append(Event{ID: id, Family: "approval", Stage: "requested", ApprovalID: id,
			Source: "policy", Surface: "full_autonomy", Producer: "go_proxy", Redaction: "content-free"}, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	if events, _ := Read(NotificationJournal().Path); len(events) != 2 {
		t.Fatalf("approval chatter evicted notification evidence (%d rows left)", len(events))
	}
}

// osascript and notify-send always show a banner, so the Go producer records
// interruption "alert"; and a failed-deploy banner is a known source (it used
// to be silently dropped as unknown).
func TestRecordGoNotification_RecordsAlertInterruptionAndDeployFailedSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify.jsonl")
	journal := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return time.Unix(100, 0) }}
	RecordGoNotification(journal, "deploy_failed", "osascript", nil)
	events, stats := Read(path)
	if stats.Invalid != 0 || len(events) != 2 {
		t.Fatalf("events=%+v stats=%+v", events, stats)
	}
	for _, e := range events {
		if e.Interruption != "alert" {
			t.Fatalf("Go banners are alerts, got %+v", e)
		}
	}
}
