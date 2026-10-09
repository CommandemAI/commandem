package collabsync

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

func pendingRecoverySelection(t *testing.T) (*OperationsStore, *fakeClock, RecoveryRetrySelection, LocalMarkdownWritePlan) {
	t.Helper()
	store, clock, op, original := queuedRecovery(t)
	claimed, found, err := store.ClaimCapabilityOperation(CollaborationCapability, op.ID, RetryPolicy{})
	if err != nil || !found {
		t.Fatal("deliver initial lease", err)
	}
	if err := store.FailCapabilityPush(op.ID, claimed.LeaseID, &DeliveryError{Kind: FailureTransient, Code: "offline"}, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}
	state, _, err := InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	current := mustRecoveryOperation(t, state, op.ID)
	return store, clock, recoverySelection(t, current), original
}

func mustRecoveryOperation(t *testing.T, state OperationsState, id string) CapabilityOperation {
	t.Helper()
	for _, op := range state.CapabilityOutbox {
		if op.ID == id && op.Capability == CollaborationCapability {
			return op
		}
	}
	t.Fatal("operation fixture missing")
	return CapabilityOperation{}
}

func recoverySelection(t *testing.T, op CapabilityOperation) RecoveryRetrySelection {
	t.Helper()
	retained, err := outboxOperationFromCapability(op)
	if err != nil {
		t.Fatal(err)
	}
	return RecoveryRetrySelection{OperationID: op.ID, BindingID: op.BindingID, LocalRevision: retained.Preview.SourceRevision,
		PreviewDigest: op.PreviewDigest, ReviewDigest: op.ReviewDigest, PayloadDigest: op.PayloadDigest}
}

func selectedRetryRequest(selection RecoveryRetrySelection) RecoveryRetryPreviewRequest {
	return RecoveryRetryPreviewRequest{SchemaVersion: 1, Selections: []RecoveryRetrySelection{selection}}
}

func TestRecoveryRetryPreviewUsesExactEngineAndEffectiveDeadlineWithoutWrites(t *testing.T) {
	store, clock, selection, original := pendingRecoverySelection(t)
	throttle := clock.Now().Add(time.Hour)
	if err := store.update(func(state *OperationsState, now time.Time) error {
		i := checkpointIndex(state, capabilityCheckpointID(CollaborationCapability, selection.BindingID), now)
		state.Checkpoints[i].RateLimitedUntil = throttle
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(store.Path())
	beforeInfo, _ := os.Stat(store.Path())
	entries, _ := os.ReadDir(filepath.Dir(store.Path()))
	request := selectedRetryRequest(selection)
	preview, err := PreviewRecoveryRetries(NewOperationsStore(store.Path(), nil), request, clock.Now())
	if err != nil || preview.SchemaVersion != 1 || preview.Selected != 1 || preview.Inspected != 1 || preview.Omitted != 0 || len(preview.Entries) != 1 {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
	entry := preview.Entries[0]
	if entry.Selection != selection || entry.Disposition != "review_available" || entry.Deadline != "waiting" || entry.NotBefore == nil || !entry.NotBefore.Equal(throttle) || entry.Attempts == nil || *entry.Attempts != 1 {
		t.Fatalf("real review/throttle not delivered: %+v", entry)
	}
	individual, err := PrepareDeliveryRetry(store, retryRequest(selection.OperationID))
	if err != nil || !individual.NotBefore.Equal(*entry.NotBefore) {
		t.Fatal("batch drifted from existing engine", err)
	}
	clock.Advance(time.Hour)
	preview, err = PreviewRecoveryRetries(store, request, clock.Now())
	if err != nil || preview.Entries[0].Deadline != "elapsed" || !preview.ObservedAt.Equal(clock.Now()) {
		t.Fatal("deadline equality not observed", err)
	}
	after, _ := os.ReadFile(store.Path())
	afterInfo, _ := os.Stat(store.Path())
	afterEntries, _ := os.ReadDir(filepath.Dir(store.Path()))
	if !bytes.Equal(before, after) || !beforeInfo.ModTime().Equal(afterInfo.ModTime()) || beforeInfo.Mode() != afterInfo.Mode() || !reflect.DeepEqual(entries, afterEntries) {
		t.Fatal("preview changed stored bytes, metadata or inventory")
	}
	if _, err := os.Stat(original.Request.Directory); !os.IsNotExist(err) {
		t.Fatal("preview created or touched destination")
	}
	raw, _ := json.Marshal(preview)
	for _, forbidden := range []string{original.Request.Source.Body, original.Request.Directory, "evidence_digest", "audience_digest", "credential", "\"destination\"", "idempotency_key", "text\"", "contract\""} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("preview leaked private content or apply evidence %q", forbidden)
		}
	}
}

func TestRecoveryRetryPreviewDiscriminatesStalePendingAndUnavailableEvidence(t *testing.T) {
	for _, control := range []string{"binding", "revision", "preview", "review", "payload", "missing", "queued", "terminal", "exhausted", "audit"} {
		t.Run(control, func(t *testing.T) {
			store, clock, selection, _ := pendingRecoverySelection(t)
			want := "stale_evidence"
			switch control {
			case "binding":
				selection.BindingID = "other-binding"
			case "revision":
				selection.LocalRevision = "other-revision"
			case "preview":
				selection.PreviewDigest = strings.Repeat("a", 64)
			case "review":
				selection.ReviewDigest = strings.Repeat("b", 64)
			case "payload":
				selection.PayloadDigest = strings.Repeat("c", 64)
			case "missing":
				selection.OperationID = "missing-operation"
				want = "not_found"
			case "queued", "terminal", "exhausted", "audit":
				want = "review_unavailable"
				if control == "queued" || control == "terminal" {
					want = "no_longer_pending"
				}
				if err := store.update(func(state *OperationsState, _ time.Time) error {
					for i := range state.CapabilityOutbox {
						op := &state.CapabilityOutbox[i]
						if op.ID == selection.OperationID {
							switch control {
							case "queued":
								op.State, op.NextAttemptAt = DeliveryQueued, time.Time{}
							case "terminal":
								op.State, op.NextAttemptAt = DeliveryFailed, time.Time{}
							case "exhausted":
								op.Attempts = (RetryPolicy{}).normalized().MaxAttempts
							case "audit":
								op.Audit = nil
								for j := range state.CapabilityReviews {
									if state.CapabilityReviews[j].ID == op.ReviewID {
										state.CapabilityReviews[j].Audit = nil
									}
								}
							}
						}
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(store.Path())
			preview, err := PreviewRecoveryRetries(store, selectedRetryRequest(selection), clock.Now())
			if err != nil || len(preview.Entries) != 1 || preview.Entries[0].Disposition != want || preview.Entries[0].Deadline != "unknown" || preview.Entries[0].NotBefore != nil {
				t.Fatalf("%s control did not discriminate: %+v err=%v", control, preview, err)
			}
			after, _ := os.ReadFile(store.Path())
			if !bytes.Equal(before, after) {
				t.Fatal("refused selection rewrote evidence")
			}
		})
	}
}

func TestRecoveryRetryPreviewBoundsFullRequestBeforePersistentRead(t *testing.T) {
	store, clock, selection, _ := pendingRecoverySelection(t)
	request := selectedRetryRequest(selection)
	for i := 1; i < 23; i++ {
		other := selection
		other.OperationID = fmt.Sprintf("missing-%d", i)
		request.Selections = append(request.Selections, other)
	}
	preview, err := PreviewRecoveryRetries(store, request, clock.Now())
	if err != nil || preview.Selected != 23 || preview.Inspected != 20 || preview.Omitted != 3 || len(preview.Entries) != 20 || preview.Entries[0].Selection != selection || preview.Entries[19].Selection != request.Selections[19] {
		t.Fatal("default bounded prefix incorrect", preview, err)
	}
	request.Limit = 1
	preview, err = PreviewRecoveryRetries(store, request, clock.Now())
	if err != nil || preview.Inspected != 1 || preview.Omitted != 22 {
		t.Fatal("explicit bounded prefix incorrect", err)
	}
	// A nil store discriminates invalid-request validation from any state read.
	for _, name := range []string{"schema", "empty", "oversized", "limit", "negative", "duplicate_tail", "proof_tail", "identity", "incognito", "privacy", "zero_time"} {
		t.Run(name, func(t *testing.T) {
			bad := request
			bad.Selections = append([]RecoveryRetrySelection(nil), request.Selections...)
			at := clock.Now()
			switch name {
			case "schema":
				bad.SchemaVersion = 2
			case "empty":
				bad.Selections = nil
			case "oversized":
				bad.Selections = make([]RecoveryRetrySelection, 1001)
			case "limit":
				bad.Limit = 101
			case "negative":
				bad.Limit = -1
			case "duplicate_tail":
				bad.Selections[22].OperationID = selection.OperationID
			case "proof_tail":
				bad.Selections[22].PayloadDigest = "bad"
			case "identity":
				bad.Selections[0].BindingID = "private\nidentity"
			case "incognito":
				bad.PrivacyMode = privacy.ModeIncognito
			case "privacy":
				bad.PrivacyMode = "unrecognized"
			case "zero_time":
				at = time.Time{}
			}
			_, err := PreviewRecoveryRetries(nil, bad, at)
			if err == nil || strings.Contains(err.Error(), "state is unreadable") || strings.Contains(err.Error(), "private") {
				t.Fatal("invalid request reached persistent inspection or leaked input", err)
			}
		})
	}
}

func TestRecoveryRetryPreviewMissingCorruptFutureAndLegacyNeverWrite(t *testing.T) {
	_, clock, selection, _ := pendingRecoverySelection(t)
	for _, raw := range []string{"", "private corrupt evidence", `{"schema_version":999}`} {
		t.Run(raw, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "operations.json")
			if raw != "" {
				if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadDir(root)
			preview, err := PreviewRecoveryRetries(NewOperationsStore(path, nil), selectedRetryRequest(selection), clock.Now())
			if raw == "" {
				if err != nil || preview.Entries[0].Disposition != "not_found" {
					t.Fatal("missing store semantics incorrect", err)
				}
			} else {
				if err == nil || strings.Contains(err.Error(), "private") {
					t.Fatal("corrupt/future store accepted or leaked", err)
				}
				after, _ := os.ReadFile(path)
				if string(after) != raw {
					t.Fatal("invalid bytes rewritten")
				}
			}
			after, _ := os.ReadDir(root)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("preview created a lock or quarantine")
			}
		})
	}
	legacy, _, _ := legacyOperationsFixture(t)
	legacy.Outbox[0].State = DeliveryRetry
	legacy.Outbox[0].Attempts = 1
	legacy.Outbox[0].NextAttemptAt = clock.Now().Add(time.Hour)
	path := filepath.Join(t.TempDir(), "operations.json")
	before := writeOperationsFixture(t, path, legacy)
	store := NewOperationsStore(path, nil)
	state, _, err := InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	selection = recoverySelection(t, state.CapabilityOutbox[0])
	preview, err := PreviewRecoveryRetries(store, selectedRetryRequest(selection), clock.Now())
	if err != nil || preview.Entries[0].Disposition != "review_unavailable" {
		t.Fatal("legacy operation lacked privacy evidence but was approved", preview, err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("legacy preview persisted migration")
	}
}
