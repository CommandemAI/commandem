package collabsync

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func assertHealthEvidence615(t *testing.T, health SurfaceHealthRecord) {
	t.Helper()
	raw, err := json.Marshal(health)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["evidence_scope"] != "local_runtime_records" || fields["provider_health"] != "unknown" {
		t.Errorf("local health must not imply provider verification: %s", raw)
	}
	explanation, _ := fields["explanation"].(string)
	for _, phrase := range []string{"stored", "availability", "credentials", "ACL", "not checked"} {
		if !strings.Contains(explanation, phrase) {
			t.Errorf("health explanation lacks %q: %q", phrase, explanation)
		}
	}
}

func TestSurfaceHealthEvidenceNewBindingIsLocalOnly(t *testing.T) {
	store, clock, binding, _ := newOperationsFixture(t, DirectionBoth)
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(state)
	snapshot, err := CollaborationSurfaceFromState(state, clock.Now())
	if err != nil || len(snapshot.Health) != 1 {
		t.Fatalf("actual projection failed: %+v %v", snapshot.Health, err)
	}
	health := snapshot.Health[0]
	if health.BindingID != binding.ID || health.State != "healthy" || health.Queued+health.Retrying+health.Failed+health.PendingInbox+health.PendingConflicts != 0 {
		t.Fatalf("legacy no-blocker state changed: %+v", health)
	}
	assertHealthEvidence615(t, health)
	after, _ := json.Marshal(state)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("read-only projection changed state")
	}
	// An older consumer still receives the original state and identity.
	raw, _ := json.Marshal(health)
	var legacy struct {
		BindingID string `json:"binding_id"`
		State     string `json:"state"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil || legacy.BindingID != binding.ID || legacy.State != "healthy" {
		t.Fatalf("legacy decoding changed: %+v %v", legacy, err)
	}
}

func TestSurfaceHealthEvidenceKeepsLocalStateDiscrimination(t *testing.T) {
	now := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	const id = "health-evidence-binding"
	bindings := map[string]CapabilityBinding{id: {ID: id, UpdatedAt: now}}
	for _, tc := range []struct {
		name                                    string
		state                                   OperationsState
		want                                    string
		queued, retry, failed, inbox, conflicts int
	}{
		{name: "no blockers", want: "healthy"},
		{name: "queued is not failure", state: OperationsState{CapabilityOutbox: []CapabilityOperation{{Capability: CollaborationCapability, BindingID: id, State: DeliveryQueued}}}, want: "healthy", queued: 1},
		{name: "retry", state: OperationsState{CapabilityOutbox: []CapabilityOperation{{Capability: CollaborationCapability, BindingID: id, State: DeliveryRetry}}}, want: "degraded", retry: 1},
		{name: "failure", state: OperationsState{CapabilityOutbox: []CapabilityOperation{{Capability: CollaborationCapability, BindingID: id, State: DeliveryFailed}}}, want: "attention", failed: 1},
		{name: "inbox", state: OperationsState{CapabilityInbox: []CapabilityInboxEvent{{Capability: CollaborationCapability, BindingID: id, State: InboxPending}}}, want: "healthy", inbox: 1},
		{name: "conflict", state: OperationsState{CapabilityConflicts: []CapabilityConflict{{Capability: CollaborationCapability, BindingID: id, State: "pending"}}}, want: "attention", conflicts: 1},
		{name: "rate limited", state: OperationsState{Checkpoints: []BindingCheckpoint{{BindingID: capabilityCheckpointID(CollaborationCapability, id), RateLimitedUntil: now.Add(time.Minute)}}}, want: "degraded"},
		{name: "expired rate limit", state: OperationsState{Checkpoints: []BindingCheckpoint{{BindingID: capabilityCheckpointID(CollaborationCapability, id), RateLimitedUntil: now.Add(-time.Minute)}}}, want: "healthy"},
		{name: "old receipt is not current provider health", state: OperationsState{CapabilityReceipts: []CapabilityReceipt{{Capability: CollaborationCapability, BindingID: id, Status: "delivered", At: now.Add(-time.Hour)}}}, want: "healthy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			health := collaborationSurfaceHealth(tc.state, bindings, now)[0]
			if health.State != tc.want || health.Queued != tc.queued || health.Retrying != tc.retry || health.Failed != tc.failed || health.PendingInbox != tc.inbox || health.PendingConflicts != tc.conflicts || health.UpdatedAt != surfaceTime(now) {
				t.Fatalf("local state discriminator changed: %+v", health)
			}
			assertHealthEvidence615(t, health)
		})
	}
}

func TestSurfaceHealthEvidenceSurvivesWatcherOverlay(t *testing.T) {
	store, clock, _, _ := newOperationsFixture(t, DirectionBoth)
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the existing overlay selection without importing a new watcher.
	state.CapabilityBindings[0].Provider = LocalMarkdownProvider
	state.CapabilityBindings[0].PullEnabled = true
	bindings := map[string]CapabilityBinding{state.CapabilityBindings[0].ID: state.CapabilityBindings[0]}
	snapshot := CollaborationContractSnapshot()
	snapshot.Health = collaborationSurfaceHealth(state, bindings, clock.Now())
	mergeLocalMarkdownWatchHealth(&snapshot, state, nil, true, clock.Now())
	health := snapshot.Health[0]
	if health.State != "degraded" || health.WatcherFailureCode != "watcher_health_unavailable" {
		t.Fatalf("watcher overlay behavior changed: %+v", health)
	}
	assertHealthEvidence615(t, health)
}
