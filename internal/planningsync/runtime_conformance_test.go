package planningsync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

type conformanceClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *conformanceClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *conformanceClock) Advance(duration time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(duration)
	c.mu.Unlock()
}

func operationalConformanceFixture(t *testing.T) RuntimeConformanceFixture {
	t.Helper()
	clock := &conformanceClock{now: time.Date(2026, 9, 28, 4, 0, 0, 0, time.UTC)}
	binding := testBinding()
	capabilities := testCapabilities()
	missionCapabilities := capabilities.Kinds[KindMission]
	missionCapabilities.Operations = append(missionCapabilities.Operations, OperationDelete)
	capabilities.Kinds[KindMission] = missionCapabilities
	pure := ConformanceFixture{
		Name: "adversarial-runtime-fake-v1",
		Source: PlanningObject{
			Ref:       ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-runtime"},
			Parent:    &ObjectRef{Project: "Commandem", Kind: KindCampaign, ID: "c-runtime"},
			Revision:  "local:1",
			Fields:    map[Field]string{FieldTitle: "Runtime conformance", FieldDescription: "Exercise the shared operations substrate", FieldStatus: "now", FieldDue: "2026-10-02", FieldEstimate: "M"},
			Relations: []Relation{{Kind: RelationDependsOn, Target: ObjectRef{Project: "Commandem", Kind: KindMission, ID: "m-foundation"}}},
		},
		Binding: binding, Capabilities: capabilities, Operation: OperationCreate,
	}
	legacyPath := filepath.Join(t.TempDir(), "legacy-operations.json")
	legacy := collabsync.NewOperationsStore(legacyPath, clock)
	legacyRuntime := NewRuntime(legacy)
	if _, err := legacyRuntime.SaveBinding(BindingSetup{Binding: binding, Capabilities: capabilities, Credential: collabsync.CredentialReference{Profile: binding.Connection.Profile, Reference: "PLANNING_TEST_KEY"}, SyncPosture: SyncPostureBound}); err != nil {
		t.Fatal(err)
	}
	legacyBytes, err := os.ReadFile(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	legacyBytes = []byte(strings.Replace(string(legacyBytes), `"schema_version": 4`, `"schema_version": 3`, 1))
	if err := os.WriteFile(legacyPath, legacyBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	return RuntimeConformanceFixture{
		Pure:        pure,
		Store:       collabsync.NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), clock),
		LegacyStore: legacy,
		Clock:       clock,
		Adapter:     NewAdversarialFakeProvider(capabilities),
		Credential:  collabsync.CredentialReference{Profile: binding.Connection.Profile, Reference: "PLANNING_TEST_KEY"},
	}
}

func TestAdversarialFakePassesReusableRuntimeConformance(t *testing.T) {
	report := RunRuntimeConformance(context.Background(), operationalConformanceFixture(t))
	if !report.Passed() {
		for _, check := range report.Pure.Checks {
			if !check.Passed {
				t.Errorf("pure %s: %s", check.Name, check.Detail)
			}
		}
		for _, check := range report.Checks {
			if !check.Passed {
				t.Errorf("runtime %s: %s", check.Name, check.Detail)
			}
		}
	}
	want := []string{
		"capability_discovery_matches_behavioral_fixture",
		"privacy_account_profile_negatives_write_nothing",
		"durable_binding_preserves_account_and_profile",
		"reviewed_push_records_causal_receipt",
		"partial_failure_retries_only_failed_operation",
		"deletion_uses_acknowledged_shared_tombstone",
		"duplicate_event_replay_is_durable_and_conflicts_fail_atomic",
		"concurrent_edit_reparent_delete_conflicts_are_durable",
		"legacy_operations_migrate_to_shared_schema",
	}
	if len(report.Checks) != len(want) {
		t.Fatalf("runtime checks=%d, want %d: %#v", len(report.Checks), len(want), report.Checks)
	}
	for i, name := range want {
		if report.Checks[i].Name != name || !report.Checks[i].Passed {
			t.Fatalf("check[%d]=%#v, want passing %q", i, report.Checks[i], name)
		}
	}
	if len(report.Open) != 1 || report.Open[0].Name != "live_provider_round_trip" || report.Open[0].Reason == "" {
		t.Fatalf("open boundary = %#v", report.Open)
	}
}

func TestRuntimeConformanceRefusesUntruthfulCapabilityDiscovery(t *testing.T) {
	fixture := operationalConformanceFixture(t)
	fake := fixture.Adapter.(*AdversarialFakeProvider)
	fake.Capabilities.EvidenceRevision = "different-evidence"
	report := RunRuntimeConformance(context.Background(), fixture)
	if report.Passed() || len(report.Checks) != 1 || report.Checks[0].Name != "capability_discovery_matches_behavioral_fixture" || report.Checks[0].Passed {
		t.Fatalf("untruthful discovery report = %#v", report)
	}
	state, loadReport, err := fixture.Store.Load()
	if err != nil || !loadReport.Missing || len(state.CapabilityBindings) != 0 {
		t.Fatalf("failed discovery wrote runtime state: state=%#v report=%#v err=%v", state, loadReport, err)
	}
}
