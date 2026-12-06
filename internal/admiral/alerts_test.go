package admiral

import (
	"testing"
	"time"
)

func TestLiveAlertsGroupAndClearWithCurrentSnapshot(t *testing.T) {
	at := time.Date(2026, 12, 5, 17, 0, 0, 0, time.UTC)
	first := AlertObservation{Kind: "sandbox-stuck", Subject: "root-ref", Lane: "build", Project: "fixture", Title: "Sandbox blocked progress", Since: at}
	repeated := first
	repeated.Since = at.Add(time.Minute)
	other := AlertObservation{Kind: "policy-source", Subject: "project-policy", Lane: "review", Project: "fixture", Title: "Policy unavailable"}
	initial := ProjectAlerts([]AlertObservation{repeated, other, first})
	if len(initial) != 2 || initial[0].Kind != first.Kind || initial[0].Since == nil || !initial[0].Since.Equal(at) {
		t.Fatalf("want two grouped alerts with the earliest evidence, got %+v", initial)
	}
	after := ProjectAlerts([]AlertObservation{other})
	if len(after) != 1 || after[0].ID != initial[1].ID {
		t.Fatalf("resolved alert lingered or other alert identity changed: %+v", after)
	}
}
