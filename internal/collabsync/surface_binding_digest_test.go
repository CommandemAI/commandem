package collabsync

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSurfaceBindingDigestIsActualStoredProofAndOptional(t *testing.T) {
	store, request := bindingRemovalFixture(t)
	state := capabilityBindingCreateRead(t, store)
	snapshot, err := CollaborationSurfaceFromState(state, time.Now())
	if err != nil || len(snapshot.Bindings) != 1 || snapshot.Bindings[0].ContractDigest != request.ContractDigest {
		t.Fatalf("surface proof: err=%v snapshot=%+v", err, snapshot)
	}
	raw, err := json.Marshal(snapshot.Bindings[0])
	if err != nil {
		t.Fatal(err)
	}
	var legacy struct {
		Binding Binding `json:"binding"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil || legacy.Binding.ID != request.BindingID {
		t.Fatal("additive proof broke legacy consumer")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields["contract_digest"] == nil {
		t.Fatal("stored digest not emitted")
	}
	raw, _ = json.Marshal(SurfaceBindingRecord{})
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	// Decode into a fresh map: absent JSON members do not clear old map keys.
	fields = nil
	if err := json.Unmarshal(raw, &fields); err != nil || fields["contract_digest"] != nil {
		t.Fatal("unknown/legacy proof was invented")
	}
	state.CapabilityBindings[0].ContractDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	if _, err := CollaborationSurfaceFromState(state, time.Now()); err == nil {
		t.Fatal("surface emitted an unvalidated fabricated stored proof")
	}
}
