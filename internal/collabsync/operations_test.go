package collabsync

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newOperationsFixture(t *testing.T, direction Direction) (*OperationsStore, *fakeClock, Binding, Capabilities) {
	t.Helper()
	clock := &fakeClock{now: time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)}
	store := NewOperationsStore(filepath.Join(t.TempDir(), "collaboration-operations.json"), clock)
	binding := testBinding(ArtifactComment)
	binding.Direction = direction
	caps := testCapabilities()
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile, Reference: "COLLAB_TEST_KEY"}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	return store, clock, binding, caps
}

func previewFixture(t *testing.T, store *OperationsStore, binding Binding, caps Capabilities, operation Operation) Preview {
	t.Helper()
	source := testCommentSource()
	if operation == OperationDelete {
		source.Tombstone = true
	}
	preview, err := store.Preview(source, binding.ID, caps, operation)
	if err != nil {
		t.Fatal(err)
	}
	return preview
}

func TestOperationsBindingStoresReferenceOnlyAndDryRunDoesNotWrite(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "ops.json")
	store := NewOperationsStore(path, clock)
	binding := testBinding(ArtifactComment)
	caps := testCapabilities()

	if err := store.SaveBinding(binding, CredentialReference{Profile: "other", Reference: "COLLAB_TEST_KEY"}, caps.EvidenceRevision); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("cross-Profile credential error = %v", err)
	}
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile, Reference: "secret=value"}, caps.EvidenceRevision); err == nil || strings.Contains(err.Error(), "secret=value") {
		t.Fatalf("literal credential rejection leaked or passed: %v", err)
	}
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile, Reference: "keychain:Collaboration Work"}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	preview := previewFixture(t, store, binding, caps, OperationCreate)
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || preview.Digest == "" {
		t.Fatal("dry-run preview mutated durable state")
	}
	if strings.Contains(string(after), "secret=value") {
		t.Fatal("credential value entered operations state")
	}
	mode, err := store.StateFileMode()
	if err != nil || mode != 0o600 {
		t.Fatalf("mode = %o, err = %v", mode, err)
	}
	stale := caps
	stale.EvidenceRevision = "stale"
	if _, err := store.Preview(testCommentSource(), binding.ID, stale, OperationCreate); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("stale capability error = %v", err)
	}
}

func TestOutboxEnqueueIsIdempotentAndRejectsBindingDrift(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionBoth)
	preview := previewFixture(t, store, binding, caps, OperationCreate)
	first, created, err := store.Enqueue(preview, caps.EvidenceRevision)
	if err != nil || !created {
		t.Fatalf("first enqueue: created=%v err=%v", created, err)
	}
	second, created, err := store.Enqueue(preview, caps.EvidenceRevision)
	if err != nil || created || first.ID != second.ID || first.IdempotencyKey != second.IdempotencyKey {
		t.Fatalf("replay enqueue: first=%+v second=%+v created=%v err=%v", first, second, created, err)
	}

	drifted := binding
	drifted.RemoteContainer = "other"
	if err := store.SaveBinding(drifted, CredentialReference{Profile: binding.Connection.Profile, Reference: "COLLAB_TEST_KEY"}, caps.EvidenceRevision); err == nil || !strings.Contains(err.Error(), "pending outbox") {
		t.Fatalf("binding drift error = %v", err)
	}

	state, _, err := store.Load()
	if err != nil || len(state.Outbox) != 1 {
		t.Fatalf("outbox = %+v, err=%v", state.Outbox, err)
	}
}

func TestLeaseCrashReplayPreservesOperationAndRejectsStaleWorker(t *testing.T) {
	store, clock, binding, caps := newOperationsFixture(t, DirectionPush)
	preview := previewFixture(t, store, binding, caps, OperationCreate)
	enqueued, _, err := store.Enqueue(preview, caps.EvidenceRevision)
	if err != nil {
		t.Fatal(err)
	}
	policy := RetryPolicy{MaxAttempts: 4, BaseDelay: time.Second, MaxDelay: time.Minute, Lease: 30 * time.Second}
	first, found, err := store.ClaimDue(policy)
	if err != nil || !found || first.ID != enqueued.ID || first.Attempts != 1 {
		t.Fatalf("first claim = %+v found=%v err=%v", first, found, err)
	}
	clock.Advance(31 * time.Second)
	second, found, err := store.ClaimDue(policy)
	if err != nil || !found || second.ID != first.ID || second.IdempotencyKey != first.IdempotencyKey || second.Attempts != 2 || second.LeaseID == first.LeaseID {
		t.Fatalf("replay claim = %+v found=%v err=%v", second, found, err)
	}
	result := PushResult{RemoteID: "remote-1", NextCursor: "push-1"}
	if err := store.CompletePush(first.ID, first.LeaseID, result); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale completion error = %v", err)
	}
	if err := store.CompletePush(second.ID, second.LeaseID, result); err != nil {
		t.Fatal(err)
	}
	state, _, _ := store.Load()
	if state.Outbox[0].State != DeliveryDone || state.Outbox[0].Attempts != 2 || state.Checkpoints[0].PushCursor != "push-1" {
		t.Fatalf("completed state = %+v checkpoint=%+v", state.Outbox[0], state.Checkpoints[0])
	}
}

func TestRetryBackoffRateLimitAndErrorRedactionAreDeterministic(t *testing.T) {
	store, clock, binding, caps := newOperationsFixture(t, DirectionPush)
	preview := previewFixture(t, store, binding, caps, OperationCreate)
	_, _, _ = store.Enqueue(preview, caps.EvidenceRevision)
	policy := RetryPolicy{MaxAttempts: 3, BaseDelay: 2 * time.Second, MaxDelay: 10 * time.Second, Lease: time.Minute}
	op, found, err := store.ClaimDue(policy)
	if err != nil || !found {
		t.Fatalf("claim: %v %v", found, err)
	}
	secret := "Bearer top-secret-value"
	failure := &DeliveryError{Kind: FailureRateLimit, Code: "provider_throttle", RetryAfter: 7 * time.Second, Cause: errors.New(secret)}
	if err := store.FailPush(op.ID, op.LeaseID, failure, policy); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(store.Path())
	if strings.Contains(string(b), secret) {
		t.Fatal("adapter error cause was persisted")
	}
	state, _, _ := store.Load()
	if state.Outbox[0].NextAttemptAt != clock.Now().Add(7*time.Second) || state.Checkpoints[0].RateLimitedUntil != clock.Now().Add(7*time.Second) || state.Outbox[0].LastFailureCode != "provider_throttle" {
		t.Fatalf("rate limit state: op=%+v checkpoint=%+v", state.Outbox[0], state.Checkpoints[0])
	}
	clock.Advance(6 * time.Second)
	if _, found, _ := store.ClaimDue(policy); found {
		t.Fatal("operation claimed before retry/rate-limit deadline")
	}
	clock.Advance(time.Second)
	second, found, err := store.ClaimDue(policy)
	if err != nil || !found || second.Attempts != 2 {
		t.Fatalf("second claim = %+v found=%v err=%v", second, found, err)
	}
	if err := store.FailPush(second.ID, second.LeaseID, &DeliveryError{Kind: FailureTransient, Code: "timeout"}, policy); err != nil {
		t.Fatal(err)
	}
	state, _, _ = store.Load()
	if state.Outbox[0].NextAttemptAt != clock.Now().Add(4*time.Second) {
		t.Fatalf("exponential deadline = %v", state.Outbox[0].NextAttemptAt)
	}
}

func TestPullPageIsAtomicIdempotentAndBindsProvenance(t *testing.T) {
	store, _, binding, _ := newOperationsFixture(t, DirectionPull)
	change := remoteChangeFixture(binding, "event-1", "remote-1", "rev-1", false)
	added, err := store.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{change}, NextCursor: "cursor-1"})
	if err != nil || len(added) != 1 {
		t.Fatalf("apply page: added=%d err=%v", len(added), err)
	}
	added, err = store.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{change}, NextCursor: "cursor-2"})
	if err != nil || len(added) != 0 {
		t.Fatalf("duplicate page: added=%d err=%v", len(added), err)
	}
	state, _, _ := store.Load()
	if len(state.Inbox) != 1 || state.Checkpoints[0].PullCursor != "cursor-2" {
		t.Fatalf("dedup state: inbox=%+v checkpoint=%+v", state.Inbox, state.Checkpoints[0])
	}

	conflict := change
	conflict.Source.Body = "different"
	if _, err := store.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{conflict}, NextCursor: "must-not-advance"}); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("conflict error = %v", err)
	}
	wrongAccount := remoteChangeFixture(binding, "event-2", "remote-2", "rev-2", false)
	wrongAccount.Source.Provenance.Account = "other"
	if _, err := store.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{wrongAccount}, NextCursor: "must-not-advance"}); err == nil || !strings.Contains(err.Error(), "provenance") {
		t.Fatalf("provenance error = %v", err)
	}
	state, _, _ = store.Load()
	if state.Checkpoints[0].PullCursor != "cursor-2" || len(state.Inbox) != 1 {
		t.Fatalf("invalid page partially committed: %+v", state)
	}
	if err := store.MarkInboxApplied(state.Inbox[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestDeletionTombstonesSurviveOutboundAckAndInboundReplay(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionBoth)
	preview := previewFixture(t, store, binding, caps, OperationDelete)
	op, _, err := store.Enqueue(preview, caps.EvidenceRevision)
	if err != nil {
		t.Fatal(err)
	}
	claimed, _, _ := store.ClaimDue(RetryPolicy{})
	if err := store.CompletePush(claimed.ID, claimed.LeaseID, PushResult{RemoteID: "deleted-remote"}); err != nil {
		t.Fatal(err)
	}
	state, _, _ := store.Load()
	if len(state.Tombstones) != 1 || state.Tombstones[0].State != TombstoneAcknowledged || state.Tombstones[0].OperationID != op.ID {
		t.Fatalf("outbound tombstone = %+v", state.Tombstones)
	}

	change := remoteChangeFixture(binding, "event-delete", "deleted-remote-2", "rev-delete", true)
	if _, err := store.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{change}, NextCursor: "delete-cursor"}); err != nil {
		t.Fatal(err)
	}
	// Exact replay does not append another tombstone.
	if _, err := store.ApplyPullPage(binding.ID, PullPage{Changes: []RemoteChange{change}, NextCursor: "delete-cursor"}); err != nil {
		t.Fatal(err)
	}
	state, _, _ = store.Load()
	if len(state.Tombstones) != 2 {
		t.Fatalf("tombstones after replay = %+v", state.Tombstones)
	}
}

func TestFutureSchemaRefusesMutationAndCorruptionIsQuarantined(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ops.json")
	clock := &fakeClock{now: time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)}
	store := NewOperationsStore(path, clock)
	if err := os.WriteFile(path, []byte(`{"schema_version":99,"future":"preserve"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	state, report, err := store.Load()
	if err != nil || state.SchemaVersion != 99 || report.QuarantinedPath != "" {
		t.Fatalf("future load = %+v report=%+v err=%v", state, report, err)
	}
	binding := testBinding(ArtifactComment)
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, "caps"); err == nil || !strings.Contains(err.Error(), "newer commandem") {
		t.Fatalf("future mutation error = %v", err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"future":"preserve"`) {
		t.Fatal("future field was rewritten")
	}

	if err := os.WriteFile(path, []byte(`{"schema_version":1,"bindings":`), 0o600); err != nil {
		t.Fatal(err)
	}
	state, report, err = store.Load()
	if err != nil || report.QuarantinedPath == "" || state.SchemaVersion != OperationsStoreSchemaVersion {
		t.Fatalf("corrupt load = %+v report=%+v err=%v", state, report, err)
	}
	if _, err := os.Stat(report.QuarantinedPath); err != nil {
		t.Fatalf("quarantine missing: %v", err)
	}
}

func TestConcurrentEnqueueDoesNotLoseOperations(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionPush)
	const count = 24
	errCh := make(chan error, count)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			source := testCommentSource()
			source.ID = "comment-" + string(rune('a'+i))
			source.Revision = "revision-" + string(rune('a'+i))
			preview, err := store.Preview(source, binding.ID, caps, OperationCreate)
			if err == nil {
				_, _, err = store.Enqueue(preview, caps.EvidenceRevision)
			}
			errCh <- err
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	state, _, err := store.Load()
	if err != nil || len(state.Outbox) != count {
		t.Fatalf("outbox count = %d err=%v", len(state.Outbox), err)
	}
}

func remoteChangeFixture(binding Binding, eventID, remoteID, revision string, tombstone bool) RemoteChange {
	source := testCommentSource()
	source.ID = "source-" + eventID
	source.Revision = revision
	source.Tombstone = tombstone
	source.Provenance = Provenance{Origin: OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: remoteID}
	return RemoteChange{EventID: eventID, RemoteID: remoteID, RemoteRevision: revision, Source: source}
}

type fakeOperationsAdapter struct {
	result  PushResult
	err     error
	seen    []PushOperationRequest
	pull    PullPage
	pullErr error
	pulls   []PullOperationRequest
}

func (a *fakeOperationsAdapter) PushOperation(_ context.Context, request PushOperationRequest) (PushResult, error) {
	a.seen = append(a.seen, request)
	return a.result, a.err
}

func (a *fakeOperationsAdapter) PullOperation(_ context.Context, request PullOperationRequest) (PullPage, error) {
	a.pulls = append(a.pulls, request)
	return a.pull, a.pullErr
}

func TestRunNextPushUsesExactStoredPreview(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionPush)
	preview := previewFixture(t, store, binding, caps, OperationCreate)
	_, _, _ = store.Enqueue(preview, caps.EvidenceRevision)
	adapter := &fakeOperationsAdapter{result: PushResult{RemoteID: "remote", RemoteRevision: "r1"}}
	_, found, err := store.RunNextPush(context.Background(), adapter, RetryPolicy{})
	if err != nil || !found || len(adapter.seen) != 1 || adapter.seen[0].Preview.Digest != preview.Digest || adapter.seen[0].IdempotencyKey == "" {
		t.Fatalf("run push: found=%v err=%v seen=%+v", found, err, adapter.seen)
	}
	b, _ := json.Marshal(adapter.seen[0])
	if !strings.Contains(string(b), "COLLAB_TEST_KEY") || strings.Contains(string(b), "top-secret") {
		t.Fatal("operation request did not carry a reference-only credential")
	}
}

func TestRunNextPushPermanentlyFailsInvalidProviderResult(t *testing.T) {
	store, _, binding, caps := newOperationsFixture(t, DirectionPush)
	preview := previewFixture(t, store, binding, caps, OperationCreate)
	_, _, _ = store.Enqueue(preview, caps.EvidenceRevision)
	adapter := &fakeOperationsAdapter{result: PushResult{RemoteRevision: "missing-identity"}}
	if _, found, err := store.RunNextPush(context.Background(), adapter, RetryPolicy{}); err == nil || !found || !strings.Contains(err.Error(), "invalid push result") {
		t.Fatalf("invalid result: found=%v err=%v", found, err)
	}
	state, _, _ := store.Load()
	if state.Outbox[0].State != DeliveryFailed || state.Outbox[0].LastFailureCode != "invalid_push_result" || state.Outbox[0].LeaseID != "" {
		t.Fatalf("invalid result state = %+v", state.Outbox[0])
	}
}

func TestRunPullPageUsesDurableCursorAndRefusesOversizedPage(t *testing.T) {
	store, _, binding, _ := newOperationsFixture(t, DirectionPull)
	first := remoteChangeFixture(binding, "event-1", "remote-1", "rev-1", false)
	adapter := &fakeOperationsAdapter{pull: PullPage{Changes: []RemoteChange{first}, NextCursor: "cursor-1"}}
	added, err := store.RunPullPage(context.Background(), adapter, binding.ID, 1)
	if err != nil || len(added) != 1 || len(adapter.pulls) != 1 || adapter.pulls[0].Cursor != "" || adapter.pulls[0].Binding.Credential.Reference != "COLLAB_TEST_KEY" {
		t.Fatalf("first pull: added=%+v pulls=%+v err=%v", added, adapter.pulls, err)
	}
	adapter.pull = PullPage{Changes: []RemoteChange{
		remoteChangeFixture(binding, "event-2", "remote-2", "rev-2", false),
		remoteChangeFixture(binding, "event-3", "remote-3", "rev-3", false),
	}, NextCursor: "must-not-advance"}
	if _, err := store.RunPullPage(context.Background(), adapter, binding.ID, 1); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("oversized page error = %v", err)
	}
	state, _, _ := store.Load()
	if state.Checkpoints[0].PullCursor != "cursor-1" || len(state.Inbox) != 1 || adapter.pulls[1].Cursor != "cursor-1" {
		t.Fatalf("oversized page committed or cursor not supplied: state=%+v pulls=%+v", state, adapter.pulls)
	}
	adapter.pull = PullPage{Changes: nil, Complete: false}
	if _, err := store.RunPullPage(context.Background(), adapter, binding.ID, 1); err == nil || !strings.Contains(err.Error(), "next cursor") {
		t.Fatalf("unbounded incomplete page error = %v", err)
	}
}
