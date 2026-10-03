package collabsync

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func twoReviewedCapabilityOperations(t *testing.T) (*OperationsStore, *fakeClock, CapabilityOperation, CapabilityOperation) {
	t.Helper()
	store, clock, _, review := newCapabilityFixture(t, true, true)
	queue := func(review CapabilityReview) CapabilityOperation {
		t.Helper()
		saved, _, err := store.SaveCapabilityReview(review)
		if err != nil {
			t.Fatal(err)
		}
		op, _, err := store.ConsumeCapabilityReview(review.Capability, saved.ID, saved.ApprovalDigest)
		if err != nil {
			t.Fatal(err)
		}
		return op
	}
	first := queue(review)
	review.PreviewDigest = "sha256:" + strings.Repeat("c", 64)
	review.ApprovalDigest = "sha256:" + strings.Repeat("d", 64)
	review.Payload = json.RawMessage(`{"preview":{"private":true,"revision":"second"},"review":{"allowed":true}}`)
	return store, clock, first, queue(review)
}

func operationByID(t *testing.T, state OperationsState, id string) CapabilityOperation {
	t.Helper()
	for _, op := range state.CapabilityOutbox {
		if op.ID == id {
			return op
		}
	}
	t.Fatalf("operation %s not found", id)
	return CapabilityOperation{}
}

func TestExactCapabilityPushDoesNotFallBackToOtherDueWork(t *testing.T) {
	for _, target := range []string{"unknown-operation", "wrong-capability", "blank-operation"} {
		t.Run(target, func(t *testing.T) {
			store, _, _, second := twoReviewedCapabilityOperations(t)
			capability, id := "planning", target
			if target == "wrong-capability" {
				capability, id = CollaborationCapability, second.ID
			}
			if target == "blank-operation" {
				id = ""
			}
			adapter := &fakeCapabilityAdapter{result: CapabilityPushResult{RemoteID: "remote"}}
			_, found, err := store.RunCapabilityPush(context.Background(), capability, id, adapter, RetryPolicy{})
			if found || len(adapter.pushes) != 0 || (target == "blank-operation") != (err != nil) {
				t.Fatalf("selection: found=%v calls=%d err=%v", found, len(adapter.pushes), err)
			}
			state, _, err := store.Load()
			if err != nil {
				t.Fatal(err)
			}
			for _, op := range state.CapabilityOutbox {
				if op.State != DeliveryQueued || op.Attempts != 0 {
					t.Fatalf("unrelated operation changed: %+v", op)
				}
			}
		})
	}
}

func TestExactCapabilityPushSelectsReviewedPayloadWithinOneBinding(t *testing.T) {
	store, _, first, second := twoReviewedCapabilityOperations(t)
	adapter := &fakeCapabilityAdapter{result: CapabilityPushResult{RemoteID: "second-remote"}}
	op, found, err := store.RunCapabilityPush(context.Background(), "planning", second.ID, adapter, RetryPolicy{})
	if err != nil || !found || op.ID != second.ID || len(adapter.pushes) != 1 || string(adapter.pushes[0].Payload) != string(second.Payload) {
		t.Fatalf("exact push: op=%+v found=%v calls=%+v err=%v", op, found, adapter.pushes, err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := operationByID(t, state, first.ID); got.State != DeliveryQueued || got.Attempts != 0 {
		t.Fatalf("earlier operation changed: %+v", got)
	}
	if len(state.CapabilityReceipts) != 1 || state.CapabilityReceipts[0].OperationID != second.ID {
		t.Fatalf("receipts do not identify reviewed operation: %+v", state.CapabilityReceipts)
	}
	_, found, err = store.RunCapabilityPush(context.Background(), "planning", second.ID, adapter, RetryPolicy{})
	if err != nil || found || len(adapter.pushes) != 1 {
		t.Fatalf("terminal replay delivered unrelated work: found=%v calls=%d err=%v", found, len(adapter.pushes), err)
	}
}

func TestExactCapabilityClaimRespectsLeaseBackoffAndRateLimit(t *testing.T) {
	for _, failure := range []FailureKind{FailureTransient, FailureRateLimit} {
		t.Run(string(failure), func(t *testing.T) {
			store, clock, _, second := twoReviewedCapabilityOperations(t)
			policy := RetryPolicy{Lease: time.Minute, BaseDelay: time.Second, MaxAttempts: 3}
			claim, found, err := store.ClaimCapabilityOperation("planning", second.ID, policy)
			if err != nil || !found {
				t.Fatalf("initial claim: found=%v err=%v", found, err)
			}
			if _, found, err := store.ClaimCapabilityOperation("planning", second.ID, policy); err != nil || found {
				t.Fatalf("active lease was stolen: found=%v err=%v", found, err)
			}
			if err := store.FailCapabilityPush(second.ID, claim.LeaseID, &DeliveryError{Kind: failure, Code: "temporarily_unavailable", RetryAfter: 5 * time.Second, Cause: errors.New("unavailable")}, policy); err != nil {
				t.Fatal(err)
			}
			adapter := &fakeCapabilityAdapter{result: CapabilityPushResult{RemoteID: "second-remote"}}
			if _, found, err := store.RunCapabilityPush(context.Background(), "planning", second.ID, adapter, policy); err != nil || found || len(adapter.pushes) != 0 {
				t.Fatalf("backoff was bypassed: found=%v err=%v", found, err)
			}
			clock.Advance(5 * time.Second)
			retry, found, err := store.RunCapabilityPush(context.Background(), "planning", second.ID, adapter, policy)
			if err != nil || !found || retry.IdempotencyKey != claim.IdempotencyKey || retry.Attempts != 2 {
				t.Fatalf("retry identity: op=%+v found=%v err=%v", retry, found, err)
			}
		})
	}
}

func TestExactCapabilityClaimExpiresOnlyItsOwnLease(t *testing.T) {
	store, clock, first, second := twoReviewedCapabilityOperations(t)
	policy := RetryPolicy{Lease: time.Second}
	firstClaim, _, err := store.ClaimCapabilityOperation("planning", first.ID, policy)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(2 * time.Second)
	if _, found, err := store.ClaimCapabilityOperation("planning", second.ID, policy); err != nil || !found {
		t.Fatalf("second claim: found=%v err=%v", found, err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := operationByID(t, state, first.ID); got.State != DeliveryExecuting || got.LeaseID != firstClaim.LeaseID || got.LastFailureCode != "" {
		t.Fatalf("targeted claim expired unrelated lease: %+v", got)
	}
	reattempt, found, err := store.ClaimCapabilityOperation("planning", first.ID, policy)
	if err != nil || !found || reattempt.LeaseID == firstClaim.LeaseID || reattempt.IdempotencyKey != firstClaim.IdempotencyKey {
		t.Fatalf("targeted crash recovery: op=%+v found=%v err=%v", reattempt, found, err)
	}
}

func TestExactCapabilityClaimIsSingleFlightAcrossStoreInstances(t *testing.T) {
	store, clock, _, second := twoReviewedCapabilityOperations(t)
	other := NewOperationsStore(store.Path(), clock)
	var workers sync.WaitGroup
	claims := make(chan bool, 2)
	errors := make(chan error, 2)
	for _, candidate := range []*OperationsStore{store, other} {
		workers.Add(1)
		go func(s *OperationsStore) {
			defer workers.Done()
			_, found, err := s.ClaimCapabilityOperation("planning", second.ID, RetryPolicy{})
			claims <- found
			errors <- err
		}(candidate)
	}
	workers.Wait()
	close(claims)
	close(errors)
	winners := 0
	for found := range claims {
		if found {
			winners++
		}
	}
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("expected one lease winner, got %d", winners)
	}
}
