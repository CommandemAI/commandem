package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

// The adapter barrier exposes the actual Run request before releasing a page;
// no sleeps or direct Apply calls stand in for an in-flight Pull.
type capabilityPullBarrier struct {
	request chan CapabilityPullRequest
	release chan struct{}
	page    CapabilityPullPage
	once    sync.Once
}

func newCapabilityPullBarrier(t *testing.T, page CapabilityPullPage) *capabilityPullBarrier {
	t.Helper()
	b := &capabilityPullBarrier{request: make(chan CapabilityPullRequest, 1), release: make(chan struct{}), page: page}
	t.Cleanup(b.resume)
	return b
}

func (b *capabilityPullBarrier) resume() { b.once.Do(func() { close(b.release) }) }

func (b *capabilityPullBarrier) PushCapability(context.Context, CapabilityPushRequest) (CapabilityPushResult, error) {
	return CapabilityPushResult{}, errors.New("Pull barrier cannot Push")
}

func (b *capabilityPullBarrier) PullCapability(ctx context.Context, request CapabilityPullRequest) (CapabilityPullPage, error) {
	b.request <- request
	select {
	case <-b.release:
		return b.page, nil
	case <-ctx.Done():
		return CapabilityPullPage{}, ctx.Err()
	}
}

type capabilityPullOutcome struct {
	events []CapabilityInboxEvent
	err    error
}

func startCapabilityPull(t *testing.T, store *OperationsStore, binding CapabilityBinding, barrier *capabilityPullBarrier) (CapabilityPullRequest, <-chan capabilityPullOutcome) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	outcome := make(chan capabilityPullOutcome, 1)
	go func() {
		events, err := store.RunCapabilityPullPage(ctx, binding.Capability, binding.ID, 10, barrier)
		outcome <- capabilityPullOutcome{events, err}
	}()
	select {
	case request := <-barrier.request:
		t.Logf("real Run reached adapter: binding=%s container=%s cursor=%q", request.Binding.ID, request.Binding.RemoteContainer, request.Cursor)
		return request, outcome
	case <-ctx.Done():
		t.Fatal("real Run never reached adapter barrier")
		return CapabilityPullRequest{}, outcome
	}
}

func awaitCapabilityPull(t *testing.T, outcome <-chan capabilityPullOutcome) capabilityPullOutcome {
	t.Helper()
	select {
	case result := <-outcome:
		return result
	case <-time.After(10 * time.Second):
		t.Fatal("Pull did not finish after barrier release")
		return capabilityPullOutcome{}
	}
}

func pullDeletionEvent(id string) CapabilityRemoteEvent {
	return CapabilityRemoteEvent{EventID: id, RemoteID: "remote-" + id, RemoteRevision: "revision-" + id, Payload: json.RawMessage(`{"deleted":true}`), Deletion: &CapabilityDeletion{ObjectKind: "note", ObjectID: id, Revision: "revision-" + id}}
}

func operationsBytes(t *testing.T, store *OperationsStore) []byte {
	t.Helper()
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func requireStalePullPreserved(t *testing.T, store *OperationsStore, before []byte, result capabilityPullOutcome) {
	t.Helper()
	if !bytes.Equal(before, operationsBytes(t, store)) {
		state, _, err := store.Load()
		t.Fatalf("stale Pull mutated shared state: inbox=%d tombstones=%d checkpoints=%+v load=%v refusal=%v", len(state.CapabilityInbox), len(state.CapabilityTombstones), state.Checkpoints, err, result.err)
	}
	if result.err == nil || len(result.events) != 0 {
		t.Fatalf("stale Pull did not refuse: events=%d err=%v", len(result.events), result.err)
	}
	t.Logf("stale delivery refused; exact shared state preserved: %v", result.err)
}

func seedPullPreservation(t *testing.T, store *OperationsStore, binding CapabilityBinding) {
	t.Helper()
	other := binding
	other.ID = "unrelated-binding"
	if err := store.SaveCapabilityBinding(other); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{binding.ID, other.ID} {
		if _, err := store.ApplyCapabilityPullPage(binding.Capability, id, CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("existing-" + id)}, NextCursor: "initial", Complete: true}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCapabilityPullRefusesChangedCapturedBinding(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*CapabilityBinding)
	}{
		{"contract retarget", func(b *CapabilityBinding) {
			b.RemoteContainer = "other-container"
			b.Contract = json.RawMessage(`{"retarget":true}`)
		}},
		{"container only", func(b *CapabilityBinding) { b.RemoteContainer = "other-container" }},
		{"provider", func(b *CapabilityBinding) { b.Provider = "other-provider" }},
		{"account", func(b *CapabilityBinding) { b.Account = "other-account" }},
		{"Profile", func(b *CapabilityBinding) { b.Profile = "other-profile"; b.Credential.Profile = b.Profile }},
		{"credential", func(b *CapabilityBinding) { b.Credential.Reference = "OTHER_TEST_KEY" }},
		{"project", func(b *CapabilityBinding) { b.LocalProject = "other-project" }},
		{"authority", func(b *CapabilityBinding) { b.Authority = "remote_primary" }},
		{"mapping", func(b *CapabilityBinding) { b.MappingVersion = "map-v2" }},
		{"capability revision", func(b *CapabilityBinding) { b.CapabilityRevision = "caps-v2" }},
		{"direction", func(b *CapabilityBinding) { b.Direction = "pull"; b.PushEnabled = false }},
		{"pull disabled", func(b *CapabilityBinding) { b.Direction = "push"; b.PullEnabled = false }},
	} {
		t.Run(test.name, func(t *testing.T) {
			store, _, binding, _ := newCapabilityFixture(t, true, true)
			seedPullPreservation(t, store, binding)
			barrier := newCapabilityPullBarrier(t, CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("stale")}, NextCursor: "stale-cursor", Complete: true})
			request, outcome := startCapabilityPull(t, store, binding, barrier)
			if request.Cursor != "initial" || !sameImportedCapabilityBinding(request.Binding, binding) {
				t.Fatal("barrier did not capture the original binding and cursor")
			}
			test.edit(&binding)
			if err := store.SaveCapabilityBinding(binding); err != nil {
				t.Fatal(err)
			}
			before := operationsBytes(t, store)
			t.Logf("saved %s while original Pull is paused", test.name)
			barrier.resume()
			requireStalePullPreserved(t, store, before, awaitCapabilityPull(t, outcome))
		})
	}
}

func TestCapabilityPullRefusesAdvancedCapturedCursor(t *testing.T) {
	store, _, binding, _ := newCapabilityFixture(t, true, true)
	seedPullPreservation(t, store, binding)
	barrier := newCapabilityPullBarrier(t, CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("stale")}, NextCursor: "old-page", Complete: true})
	request, outcome := startCapabilityPull(t, store, binding, barrier)
	winner := &fakeCapabilityAdapter{page: CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("winner")}, NextCursor: "winning-page", Complete: true}}
	added, err := store.RunCapabilityPullPage(context.Background(), binding.Capability, binding.ID, 10, winner)
	if err != nil || len(added) != 1 || winner.pulls[0].Cursor != request.Cursor {
		t.Fatalf("second real Pull did not advance same cursor: added=%d err=%v", len(added), err)
	}
	before := operationsBytes(t, store)
	t.Log("second real Pull committed winner inbox/tombstone and winning-page cursor")
	barrier.resume()
	requireStalePullPreserved(t, store, before, awaitCapabilityPull(t, outcome))
}

func TestCapabilityPullUnchangedScopeAndDirectApplyControls(t *testing.T) {
	store, clock, binding, review := newCapabilityFixture(t, true, true)
	barrier := newCapabilityPullBarrier(t, CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("healthy")}, NextCursor: "healthy-page", Complete: true})
	_, outcome := startCapabilityPull(t, store, binding, barrier)
	// Saving identical configuration and completing a Push may update binding
	// timestamps, PushCursor and checkpoint timestamps, but not Pull scope.
	clock.Advance(time.Second)
	if err := store.SaveCapabilityBinding(binding); err != nil {
		t.Fatal(err)
	}
	saved, _, err := store.SaveCapabilityReview(review)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ConsumeCapabilityReview(binding.Capability, saved.ID, saved.ApprovalDigest); err != nil {
		t.Fatal(err)
	}
	push := &fakeCapabilityAdapter{result: CapabilityPushResult{RemoteID: "pushed", RemoteRevision: "p1", NextCursor: "push-only"}}
	if _, found, err := store.RunNextCapabilityPush(context.Background(), binding.Capability, push, RetryPolicy{}); err != nil || !found {
		t.Fatalf("healthy Push control failed: %v", err)
	}
	barrier.resume()
	result := awaitCapabilityPull(t, outcome)
	if result.err != nil || len(result.events) != 1 {
		t.Fatalf("unchanged Pull refused: %+v", result)
	}
	for _, run := range []bool{true, false} {
		var events []CapabilityInboxEvent
		if run {
			events, err = store.RunCapabilityPullPage(context.Background(), binding.Capability, binding.ID, 10, &fakeCapabilityAdapter{page: barrier.page})
		} else {
			events, err = store.ApplyCapabilityPullPage(binding.Capability, binding.ID, barrier.page)
		}
		if err != nil || len(events) != 0 {
			t.Fatalf("ordinary dedup/direct Apply failed: run=%v added=%d err=%v", run, len(events), err)
		}
	}
	state, _, err := store.Load()
	checkpoint := checkpointFor(state, capabilityCheckpointID(binding.Capability, binding.ID))
	if err != nil || checkpoint.PushCursor != "push-only" || checkpoint.PullCursor != "healthy-page" || len(state.CapabilityInbox) != 1 || len(state.CapabilityTombstones) != 1 {
		t.Fatalf("healthy state=%+v err=%v", state, err)
	}
}

func TestCapabilityPullEqualCursorIsNotAnOrderingToken(t *testing.T) {
	for _, cursor := range []string{"", "reused"} {
		t.Run("cursor="+cursor, func(t *testing.T) {
			store, _, binding, _ := newCapabilityFixture(t, true, true)
			if _, err := store.ApplyCapabilityPullPage(binding.Capability, binding.ID, CapabilityPullPage{NextCursor: cursor, Complete: true}); err != nil {
				t.Fatal(err)
			}
			barrier := newCapabilityPullBarrier(t, CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("first")}, NextCursor: cursor, Complete: true})
			request, outcome := startCapabilityPull(t, store, binding, barrier)
			winner := &fakeCapabilityAdapter{page: CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("second")}, NextCursor: cursor, Complete: true}}
			if added, err := store.RunCapabilityPullPage(context.Background(), binding.Capability, binding.ID, 10, winner); err != nil || len(added) != 1 {
				t.Fatalf("equal-cursor control failed: %v", err)
			}
			if request.Cursor != cursor || winner.pulls[0].Cursor != cursor {
				t.Fatal("control requires equal cursors")
			}
			barrier.resume()
			result := awaitCapabilityPull(t, outcome)
			if result.err != nil || len(result.events) != 1 {
				t.Fatalf("equal-cursor page unexpectedly rejected: %+v", result)
			}
			t.Log("both complete equal-cursor pages accepted: cursor equality does not establish order or ABA protection")
		})
	}
}

func TestCapabilityPullCapturedContractDoesNotAliasAdapterRequest(t *testing.T) {
	store, _, binding, _ := newCapabilityFixture(t, true, true)
	barrier := newCapabilityPullBarrier(t, CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("healthy")}, Complete: true})
	request, outcome := startCapabilityPull(t, store, binding, barrier)
	// The value-type request still contains a reference-type RawMessage. An
	// adapter changing its own request must not change the expected contract.
	request.Binding.Contract[0] = '['
	barrier.resume()
	result := awaitCapabilityPull(t, outcome)
	if result.err != nil || len(result.events) != 1 {
		t.Fatalf("adapter request changed the captured contract: %+v", result)
	}
}

func TestCapabilityPullRefusesRemovedBinding(t *testing.T) {
	store, removal := bindingRemovalFixture(t)
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	binding, _ := capabilityBinding(state, CollaborationCapability, removal.BindingID)
	plan := bindingRemovalPlan(t, store, removal)
	barrier := newCapabilityPullBarrier(t, CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("stale")}, NextCursor: "stale", Complete: true})
	_, outcome := startCapabilityPull(t, store, binding, barrier)
	if _, err := ApplyCapabilityBindingRemoval(store, plan, plan.Digest); err != nil {
		t.Fatal(err)
	}
	before := operationsBytes(t, store)
	barrier.resume()
	requireStalePullPreserved(t, store, before, awaitCapabilityPull(t, outcome))
}
