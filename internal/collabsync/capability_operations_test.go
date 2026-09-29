package collabsync

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newCapabilityFixture(t *testing.T, push, pull bool) (*OperationsStore, *fakeClock, CapabilityBinding, CapabilityReview) {
	t.Helper()
	clock := &fakeClock{now: time.Date(2026, 9, 27, 15, 0, 0, 0, time.UTC)}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), clock)
	binding := CapabilityBinding{ID: "planning-main", Capability: "planning", Provider: "fake", Account: "acct", Profile: "work", LocalProject: "Commandem", RemoteContainer: "private-board", Direction: "bidirectional", Authority: "local_primary", PushEnabled: push, PullEnabled: pull, MappingVersion: "map-v1", CapabilityRevision: "caps-v1", Credential: CredentialReference{Profile: "work", Reference: "PLANNING_TEST_KEY"}, Contract: json.RawMessage(`{"id":"planning-main","private":true}`)}
	if err := store.SaveCapabilityBinding(binding); err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	binding = state.CapabilityBindings[0]
	review := CapabilityReview{Capability: "planning", BindingID: binding.ID, BindingDigest: binding.ContractDigest, CapabilityRevision: binding.CapabilityRevision, PreviewDigest: "sha256:" + strings.Repeat("a", 64), ApprovalDigest: "sha256:" + strings.Repeat("b", 64), Payload: json.RawMessage(`{"preview":{"private":true},"review":{"allowed":true}}`)}
	return store, clock, binding, review
}

func TestCapabilityReviewConsumptionIsAtomicIdempotentAndStaleSafe(t *testing.T) {
	store, _, binding, review := newCapabilityFixture(t, true, true)
	saved, created, err := store.SaveCapabilityReview(review)
	if err != nil || !created {
		t.Fatalf("save review: created=%v err=%v", created, err)
	}
	if _, _, err := store.ConsumeCapabilityReview("planning", saved.ID, "sha256:wrong"); err == nil {
		t.Fatal("wrong approval consumed review")
	}
	state, _, _ := store.Load()
	if state.CapabilityReviews[0].State != CapabilityReviewPending || len(state.CapabilityOutbox) != 0 {
		t.Fatalf("failed consumption mutated state: %#v", state)
	}
	op, created, err := store.ConsumeCapabilityReview("planning", saved.ID, saved.ApprovalDigest)
	if err != nil || !created || op.IdempotencyKey == "" {
		t.Fatalf("consume: created=%v op=%#v err=%v", created, op, err)
	}
	replayed, created, err := store.ConsumeCapabilityReview("planning", saved.ID, saved.ApprovalDigest)
	if err != nil || created || replayed.ID != op.ID || replayed.IdempotencyKey != op.IdempotencyKey {
		t.Fatalf("replay: created=%v op=%#v err=%v", created, replayed, err)
	}
	drifted := binding
	drifted.Contract = json.RawMessage(`{"id":"planning-main","private":false}`)
	if err := store.SaveCapabilityBinding(drifted); err == nil || !strings.Contains(err.Error(), "pending outbox") {
		t.Fatalf("binding drift accepted: %v", err)
	}
}

func TestCapabilityBindingCanDriftAfterTerminalDeliveryWithoutRewritingHistory(t *testing.T) {
	store, _, binding, review := newCapabilityFixture(t, true, true)
	saved, _, err := store.SaveCapabilityReview(review)
	if err != nil {
		t.Fatal(err)
	}
	op, _, err := store.ConsumeCapabilityReview("planning", saved.ID, saved.ApprovalDigest)
	if err != nil {
		t.Fatal(err)
	}
	adapter := &fakeCapabilityAdapter{result: CapabilityPushResult{RemoteID: "remote-old", RemoteRevision: "r1", NextCursor: "push-old"}}
	if _, found, err := store.RunNextCapabilityPush(context.Background(), "planning", adapter, RetryPolicy{}); err != nil || !found {
		t.Fatalf("complete old delivery: found=%v err=%v", found, err)
	}
	adapter.page = CapabilityPullPage{NextCursor: "pull-old", Complete: true}
	if _, err := store.RunCapabilityPullPage(context.Background(), "planning", binding.ID, 10, adapter); err != nil {
		t.Fatal(err)
	}

	drifted := binding
	drifted.RemoteContainer = "private-board-new"
	drifted.Contract = json.RawMessage(`{"id":"planning-main","private":true,"container":"new"}`)
	if err := store.SaveCapabilityBinding(drifted); err != nil {
		t.Fatalf("terminal history blocked binding drift: %v", err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatalf("drifted state no longer validates: %v", err)
	}
	current := state.CapabilityBindings[0]
	if current.ContractDigest == binding.ContractDigest || current.RemoteContainer != drifted.RemoteContainer {
		t.Fatalf("current binding was not replaced: %+v", current)
	}
	if len(state.CapabilityReviews) != 1 || state.CapabilityReviews[0].BindingDigest != binding.ContractDigest || state.CapabilityReviews[0].State != CapabilityReviewConsumed {
		t.Fatalf("historical review was rewritten: %+v", state.CapabilityReviews)
	}
	if len(state.CapabilityOutbox) != 1 || state.CapabilityOutbox[0].ID != op.ID || state.CapabilityOutbox[0].BindingDigest != binding.ContractDigest || state.CapabilityOutbox[0].State != DeliveryDone {
		t.Fatalf("historical operation was rewritten: %+v", state.CapabilityOutbox)
	}
	checkpoint := checkpointFor(state, capabilityCheckpointID("planning", binding.ID))
	if checkpoint.PullCursor != "" || checkpoint.PushCursor != "" || !checkpoint.RateLimitedUntil.IsZero() {
		t.Fatalf("drift retained provider-specific checkpoint: %+v", checkpoint)
	}
}

func TestCapabilityBindingDriftRefusesPendingReviewBeforeMutation(t *testing.T) {
	store, _, binding, review := newCapabilityFixture(t, true, true)
	if _, _, err := store.SaveCapabilityReview(review); err != nil {
		t.Fatal(err)
	}
	drifted := binding
	drifted.Contract = json.RawMessage(`{"id":"planning-main","private":false}`)
	if err := store.SaveCapabilityBinding(drifted); err == nil || !strings.Contains(err.Error(), "pending capability review") {
		t.Fatalf("binding drift with pending review error=%v", err)
	}
	state, _, err := store.Load()
	if err != nil || state.CapabilityBindings[0].ContractDigest != binding.ContractDigest || state.CapabilityReviews[0].State != CapabilityReviewPending {
		t.Fatalf("refused drift mutated state: state=%+v err=%v", state, err)
	}
}

func TestCapabilityCrashReplayRateLimitAndReceiptsUseSharedEngine(t *testing.T) {
	store, clock, _, review := newCapabilityFixture(t, true, false)
	saved, _, _ := store.SaveCapabilityReview(review)
	op, _, _ := store.ConsumeCapabilityReview("planning", saved.ID, saved.ApprovalDigest)
	policy := RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Minute, Lease: 10 * time.Second}
	first, found, err := store.ClaimCapabilityDue("planning", policy)
	if err != nil || !found || first.ID != op.ID {
		t.Fatalf("first claim: %#v %v %v", first, found, err)
	}
	clock.Advance(11 * time.Second)
	second, found, err := store.ClaimCapabilityDue("planning", policy)
	if err != nil || !found || second.ID != first.ID || second.IdempotencyKey != first.IdempotencyKey || second.LeaseID == first.LeaseID {
		t.Fatalf("crash replay: %#v %v %v", second, found, err)
	}
	if err := store.FailCapabilityPush(second.ID, second.LeaseID, &DeliveryError{Kind: FailureRateLimit, Code: "provider_throttle", RetryAfter: 5 * time.Second, Cause: errors.New("Bearer secret")}, policy); err != nil {
		t.Fatal(err)
	}
	state, _, _ := store.Load()
	if state.CapabilityOutbox[0].LastFailureCode != "provider_throttle" || len(state.CapabilityReceipts) != 0 {
		t.Fatalf("retry state = %#v", state)
	}
	clock.Advance(5 * time.Second)
	third, found, err := store.ClaimCapabilityDue("planning", policy)
	if err != nil || !found {
		t.Fatalf("claim after throttle: %#v %v %v", third, found, err)
	}
	if err := store.CompleteCapabilityPush(third.ID, third.LeaseID, CapabilityPushResult{RemoteID: "remote-1", RemoteRevision: "r2", NextCursor: "push-2"}); err != nil {
		t.Fatal(err)
	}
	state, _, _ = store.Load()
	if len(state.CapabilityReceipts) != 1 || state.CapabilityReceipts[0].ReviewDigest != review.ApprovalDigest || state.Checkpoints[0].PushCursor != "push-2" {
		t.Fatalf("completion evidence = %#v", state)
	}
}

type fakeCapabilityAdapter struct {
	pushes []CapabilityPushRequest
	pulls  []CapabilityPullRequest
	result CapabilityPushResult
	page   CapabilityPullPage
}

func (a *fakeCapabilityAdapter) PushCapability(_ context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	a.pushes = append(a.pushes, request)
	return a.result, nil
}

func (a *fakeCapabilityAdapter) PullCapability(_ context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	a.pulls = append(a.pulls, request)
	return a.page, nil
}

func TestCapabilityAdapterEnvelopePullDedupConflictAndHealth(t *testing.T) {
	store, _, binding, review := newCapabilityFixture(t, true, true)
	saved, _, _ := store.SaveCapabilityReview(review)
	_, _, _ = store.ConsumeCapabilityReview("planning", saved.ID, saved.ApprovalDigest)
	adapter := &fakeCapabilityAdapter{result: CapabilityPushResult{RemoteID: "remote", RemoteRevision: "r1"}}
	if _, found, err := store.RunNextCapabilityPush(context.Background(), "planning", adapter, RetryPolicy{}); err != nil || !found {
		t.Fatalf("push: found=%v err=%v", found, err)
	}
	if len(adapter.pushes) != 1 || adapter.pushes[0].Binding.Credential.Reference != "PLANNING_TEST_KEY" || adapter.pushes[0].ReviewDigest != review.ApprovalDigest || adapter.pushes[0].IdempotencyKey == "" {
		t.Fatalf("push envelope = %#v", adapter.pushes)
	}
	event := CapabilityRemoteEvent{EventID: "evt-1", RemoteID: "remote", RemoteRevision: "r2", Payload: json.RawMessage(`{"object":"m-1","revision":"r2"}`)}
	adapter.page = CapabilityPullPage{Events: []CapabilityRemoteEvent{event}, NextCursor: "pull-1"}
	added, err := store.RunCapabilityPullPage(context.Background(), "planning", binding.ID, 10, adapter)
	if err != nil || len(added) != 1 || len(adapter.pulls) != 1 || adapter.pulls[0].Cursor != "" {
		t.Fatalf("pull: added=%#v pulls=%#v err=%v", added, adapter.pulls, err)
	}
	adapter.page.NextCursor = "pull-2"
	added, err = store.RunCapabilityPullPage(context.Background(), "planning", binding.ID, 10, adapter)
	if err != nil || len(added) != 0 || adapter.pulls[1].Cursor != "pull-1" {
		t.Fatalf("pull replay: added=%#v pulls=%#v err=%v", added, adapter.pulls, err)
	}
	conflict, created, err := store.RecordCapabilityConflict(CapabilityConflict{Capability: "planning", BindingID: binding.ID, InboxEventID: addedEventID(t, store), ObjectID: "m-1", Field: "status", BaseRevision: "r0", LocalRevision: "local-2", RemoteRevision: "r2"})
	if err != nil || !created || conflict.State != "pending" {
		t.Fatalf("conflict: %#v %v %v", conflict, created, err)
	}
	if err := store.MarkCapabilityInboxApplied("planning", conflict.InboxEventID); err != nil {
		t.Fatal(err)
	}
	health, err := store.CapabilityHealth("planning")
	if err != nil || len(health) != 1 || health[0].PendingConflicts != 1 || health[0].State != "attention" {
		t.Fatalf("health = %#v err=%v", health, err)
	}
	state, _, _ := store.Load()
	if len(state.CapabilityReceipts) != 2 || state.Checkpoints[0].PullCursor != "pull-2" {
		t.Fatalf("inbound receipt/cursor = %#v", state)
	}
}

func addedEventID(t *testing.T, store *OperationsStore) string {
	t.Helper()
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityInbox) != 1 {
		t.Fatalf("inbox state: %#v err=%v", state.CapabilityInbox, err)
	}
	return state.CapabilityInbox[0].ID
}

func TestCapabilityPullValidationIsAtomic(t *testing.T) {
	store, _, binding, _ := newCapabilityFixture(t, false, true)
	good := CapabilityRemoteEvent{EventID: "same", RemoteID: "r1", RemoteRevision: "v1", Payload: json.RawMessage(`{"v":1}`)}
	bad := good
	bad.Payload = json.RawMessage(`{"v":2}`)
	if _, err := store.ApplyCapabilityPullPage("planning", binding.ID, CapabilityPullPage{Events: []CapabilityRemoteEvent{good, bad}, NextCursor: "must-not-advance"}); err == nil {
		t.Fatal("conflicting page accepted")
	}
	state, _, _ := store.Load()
	if len(state.CapabilityInbox) != 0 || state.Checkpoints[0].PullCursor != "" {
		t.Fatalf("invalid page partially committed: %#v", state)
	}
}
