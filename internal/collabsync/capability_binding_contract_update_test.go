package collabsync

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestExactContractUpdatePreservesCheckpointAndRefusesDriftAndPendingProofs(t *testing.T) {
	for _, mode := range []string{"accepted", "drift", "review", "delivery"} {
		t.Run(mode, func(t *testing.T) {
			store, _, binding, review := newCapabilityFixture(t, true, true)
			if mode == "review" || mode == "delivery" {
				saved, _, err := store.SaveCapabilityReview(review)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "delivery" {
					if _, _, err := store.ConsumeCapabilityReview(binding.Capability, saved.ID, saved.ApprovalDigest); err != nil {
						t.Fatal(err)
					}
				}
			}
			if mode == "drift" {
				changed := binding
				changed.Contract, changed.ContractDigest = json.RawMessage(`{"id":"planning-main","changed":true}`), ""
				if err := store.SaveCapabilityBinding(changed); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(store.Path())
			state, _, _ := InspectOperationsState(store)
			err := store.UpdateCapabilityBindingContractExact(binding, json.RawMessage(`{"id":"planning-main","private":true,"accepted_stamp":1}`))
			after, _ := os.ReadFile(store.Path())
			if mode == "accepted" {
				updated, _, loadErr := InspectOperationsState(store)
				if err != nil || loadErr != nil || bytes.Equal(before, after) || !reflect.DeepEqual(state.Checkpoints, updated.Checkpoints) {
					t.Fatalf("accepted update failed or reset checkpoints: %v %v", err, loadErr)
				}
			} else if err == nil || !bytes.Equal(before, after) {
				t.Fatalf("%s overwrote contract or pending proof: %v", mode, err)
			}
		})
	}
}
