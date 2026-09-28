package interactionevents

import (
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
	metrics := buildNotificationMetrics(events)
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

	metrics := buildNotificationMetrics(events)
	if metrics.SubmissionToOpenRate != 0.5 {
		t.Fatalf("orphan open inflated submission rate: %+v", metrics)
	}
	if metrics.PresentationToAction != 1 {
		t.Fatalf("orphan action inflated presentation rate: %+v", metrics)
	}
}
