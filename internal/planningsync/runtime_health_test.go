package planningsync

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/collabsync"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestContractSnapshotConnectionHealthNonNull(t *testing.T) {
	runtime := NewRuntime(collabsync.NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), runtimeClock{now: time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)}))
	live, err := runtime.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, snapshot := range []SurfaceSnapshot{ContractSnapshot(), runtimeContractSnapshot(), live} {
		data, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if value := fields["connection_health"]; string(value) != "[]" {
			t.Fatalf("connection_health missing or null: %s", data)
		}
	}
}

func TestRuntimeSnapshotConnectionHealthByProfile(t *testing.T) {
	for _, code := range []string{"authentication_failed", "login_mismatch"} {
		t.Run(code, func(t *testing.T) {
			runtime, binding, caps, preview, review := planningRuntimeFixture(t)
			other := binding
			other.ID += "-other"
			other.Connection.Profile += "-other"
			if _, err := runtime.SaveBinding(BindingSetup{Binding: other, Capabilities: caps, Credential: collabsync.CredentialReference{Profile: other.Connection.Profile, Reference: "PLANNING_TEST_KEY"}, SyncPosture: SyncPostureBound}); err != nil {
				t.Fatal(err)
			}
			saved, _, err := runtime.SaveOutboundReview(SaveReviewRequest{SchemaVersion: SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest})
			if err != nil {
				t.Fatal(err)
			}
			op, _, err := runtime.EnqueueOutbound(EnqueueReviewRequest{SchemaVersion: SurfaceSchemaVersion, ReviewID: saved.ID, ApprovedDigest: saved.ApprovalDigest})
			if err != nil {
				t.Fatal(err)
			}
			claimed, found, err := runtime.Operations.ClaimCapabilityOperation(RuntimeCapability, op.ID, collabsync.RetryPolicy{})
			if err != nil || !found {
				t.Fatalf("claim found=%v err=%v", found, err)
			}
			if err := runtime.Operations.FailCapabilityPush(op.ID, claimed.LeaseID, &collabsync.DeliveryError{Kind: collabsync.FailurePermanent, Code: code}, collabsync.RetryPolicy{}); err != nil {
				t.Fatal(err)
			}
			snapshot, err := runtime.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.ConnectionHealth) != 2 {
				t.Fatalf("groups: %#v", snapshot.ConnectionHealth)
			}
			for _, group := range snapshot.ConnectionHealth {
				if group.Provider != binding.Connection.Provider || group.Account != binding.Connection.Account || group.Bindings != 1 {
					t.Fatalf("identity: %#v", group)
				}
				if group.Profile == binding.Connection.Profile {
					if group.State != "auth_failed" || !reflect.DeepEqual(group.FailureCodes, []string{code}) {
						t.Fatalf("revoked Profile: %#v", group)
					}
				} else if group.Profile != other.Connection.Profile || group.State != "healthy" || len(group.FailureCodes) != 0 {
					t.Fatalf("other Profile: %#v", group)
				}
			}
			for _, item := range snapshot.Health {
				if item.Account != binding.Connection.Account || (item.Profile != binding.Connection.Profile && item.Profile != other.Connection.Profile) {
					t.Fatalf("binding health identity: %#v", item)
				}
			}
		})
	}
}

func TestHealthConnectionsWorstStateAndSafeCodes(t *testing.T) {
	deadline := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	bindings := []collabsync.CapabilityBinding{
		{ID: "one", Capability: RuntimeCapability, Provider: "github", Account: "account", Profile: "work"},
		{ID: "two", Capability: RuntimeCapability, Provider: "github", Account: "account", Profile: "work"},
		{ID: "foreign", Capability: "other", Provider: "github", Account: "account", Profile: "work"},
	}
	health := []collabsync.CapabilityHealth{
		{Capability: RuntimeCapability, BindingID: "one", State: "degraded", RateLimitedUntil: deadline},
		{Capability: RuntimeCapability, BindingID: "two", State: "attention", RateLimitedUntil: deadline.Add(time.Hour)},
	}
	ops := []collabsync.CapabilityOperation{
		{Capability: RuntimeCapability, BindingID: "one", State: collabsync.DeliveryRetry, LastFailureCode: "authentication_failed"},
		{Capability: RuntimeCapability, BindingID: "one", LastFailureCode: "server_error"},
		{Capability: RuntimeCapability, BindingID: "two", LastFailureCode: "server_error"},
		{Capability: RuntimeCapability, BindingID: "two", LastFailureCode: "private_arbitrary_text"},
		{Capability: "other", BindingID: "two", State: collabsync.DeliveryFailed, LastFailureCode: "login_mismatch"},
		{Capability: RuntimeCapability, BindingID: "foreign", State: collabsync.DeliveryFailed, LastFailureCode: "login_mismatch"},
	}
	got := healthConnections(bindings, health, ops)
	if len(got) != 1 || got[0].Bindings != 2 || got[0].State != "attention" || got[0].RateLimitedUntil != deadline.Add(time.Hour).Format(timeLayout) || !reflect.DeepEqual(got[0].FailureCodes, []string{"authentication_failed", "server_error"}) {
		t.Fatalf("aggregate: %#v", got)
	}
	for _, state := range []string{"healthy", "degraded", "attention", "auth_failed"} {
		health[0].State, health[1].State = "healthy", state
		if got := healthConnections(bindings, health, nil); got[0].State != state {
			t.Fatalf("worst state %s: %#v", state, got)
		}
	}
}
