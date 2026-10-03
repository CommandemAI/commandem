package collabsync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

func queuedRecovery(t *testing.T) (*OperationsStore, *fakeClock, OutboxOperation, LocalMarkdownWritePlan) {
	t.Helper()
	clock := &fakeClock{now: time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)}
	root := t.TempDir()
	store := NewOperationsStore(filepath.Join(root, "operations.json"), clock)
	plan, err := PrepareLocalMarkdownWrite(localMarkdownWriteRequest(filepath.Join(root, "folder")))
	if err != nil {
		t.Fatal(err)
	}
	binding := Binding{ID: plan.Request.BindingID, Connection: plan.Preview.Connection, LocalProjectID: plan.Request.Source.Target.ProjectID, RemoteContainer: plan.Request.Directory, Direction: DirectionBoth, Authority: AuthorityLocalPrimary, Mapping: LocalMarkdownMapping()}
	if err := store.SaveBinding(binding, CredentialReference{Profile: binding.Connection.Profile}, LocalMarkdownEvidenceRevision); err != nil {
		t.Fatal(err)
	}
	op, _, err := store.EnqueueReviewed(plan.Preview, LocalMarkdownEvidenceRevision, plan.Review, plan.Review.Digest)
	if err != nil {
		t.Fatal(err)
	}
	return store, clock, op, plan
}

func retryRequest(id string) DeliveryRetryRequest {
	return DeliveryRetryRequest{SchemaVersion: 1, OperationID: id}
}

func TestDeliveryRetryReopensDurableReviewWithoutAnotherQueueOrPayload(t *testing.T) {
	store, clock, op, original := queuedRecovery(t)
	claimed, found, err := store.ClaimCapabilityOperation(CollaborationCapability, op.ID, RetryPolicy{})
	if err != nil || !found {
		t.Fatal("initial lease", err)
	}
	if err := store.FailCapabilityPush(op.ID, claimed.LeaseID, &DeliveryError{Kind: FailureTransient, Code: "offline"}, RetryPolicy{}); err != nil {
		t.Fatal(err)
	}
	// A fresh store object models a different CLI after the sheet/app is gone.
	reopened := NewOperationsStore(store.Path(), clock)
	before, _ := os.ReadFile(store.Path())
	plan, err := PrepareDeliveryRetry(reopened, retryRequest(op.ID))
	if err != nil || plan.State != DeliveryRetry || plan.Attempts != 1 || plan.ReviewDigest != original.Review.Digest || !strings.Contains(plan.Text, original.Request.Source.Body) {
		t.Fatalf("review=%+v err=%v", plan, err)
	}
	if after, _ := os.ReadFile(store.Path()); string(after) != string(before) {
		t.Fatal("preview wrote state")
	}
	if _, err := ApplyDeliveryRetry(context.Background(), reopened, plan, plan.Digest); err == nil || !strings.Contains(err.Error(), "not due") {
		t.Fatal("deadline was bypassed", err)
	}
	if after, _ := os.ReadFile(store.Path()); string(after) != string(before) {
		t.Fatal("not-due retry changed state")
	}
	clock.Advance(time.Second)
	result, err := ApplyDeliveryRetry(context.Background(), reopened, plan, plan.Digest)
	if err != nil || result.Delivery.State != DeliveryDone || result.Delivery.Created || result.Delivery.OperationID != op.ID || result.RetryDigest != plan.Digest {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	state, _, err := InspectOperationsState(store)
	if err != nil || len(state.CapabilityOutbox) != 1 || len(state.CapabilityReviews) != 1 || len(state.CapabilityReceipts) != 1 || state.CapabilityOutbox[0].Attempts != 2 || state.CapabilityOutbox[0].IdempotencyKey != op.IdempotencyKey {
		t.Fatalf("retry duplicated or replaced evidence: %+v %v", state, err)
	}
	if _, err := ApplyDeliveryRetry(context.Background(), reopened, plan, plan.Digest); err == nil {
		t.Fatal("terminal retry accepted")
	}
	files, _ := filepath.Glob(filepath.Join(original.Request.Directory, "comments", "*.md"))
	if len(files) != 1 {
		t.Fatal("expected exactly one artifact", files)
	}
}

func TestDeliveryRetryRejectsSubstitutionAndTamperingBeforeMutation(t *testing.T) {
	for _, name := range []string{"approval", "text", "destination", "request", "schema", "attempt_changed", "lease_changed", "checkpoint_changed"} {
		t.Run(name, func(t *testing.T) {
			store, _, op, _ := queuedRecovery(t)
			plan, err := PrepareDeliveryRetry(store, retryRequest(op.ID))
			if err != nil {
				t.Fatal(err)
			}
			approval := plan.Digest
			switch name {
			case "approval":
				approval = "wrong"
			case "text":
				plan.Text = "different"
			case "destination":
				plan.Destination = t.TempDir()
			case "request":
				plan.Request.OperationID = "other"
			case "schema":
				plan.SchemaVersion = 2
			case "attempt_changed", "lease_changed":
				_, _, err = store.ClaimCapabilityOperation(CollaborationCapability, op.ID, RetryPolicy{})
				if err != nil {
					t.Fatal(err)
				}
			case "checkpoint_changed":
				err = store.update(func(state *OperationsState, now time.Time) error {
					i := checkpointIndex(state, capabilityCheckpointID(CollaborationCapability, op.BindingID), now)
					state.Checkpoints[i].RateLimitedUntil = now.Add(time.Hour)
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(store.Path())
			if _, err := ApplyDeliveryRetry(context.Background(), store, plan, approval); err == nil {
				t.Fatal("changed review accepted")
			}
			if after, _ := os.ReadFile(store.Path()); string(after) != string(before) {
				t.Fatal("rejected apply rewrote state")
			}
		})
	}
}

func TestDeliveryRetryRespectsLiveLeaseThenRecoversOnlySelectedExpiredLease(t *testing.T) {
	store, clock, op, original := queuedRecovery(t)
	claimed, found, err := store.ClaimCapabilityOperation(CollaborationCapability, op.ID, RetryPolicy{})
	if err != nil || !found {
		t.Fatal(err)
	}
	plan, err := PrepareDeliveryRetry(store, retryRequest(op.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyDeliveryRetry(context.Background(), store, plan, plan.Digest); err == nil {
		t.Fatal("live lease bypass")
	}
	clock.Advance(2 * time.Minute)
	result, err := ApplyDeliveryRetry(context.Background(), store, plan, plan.Digest)
	if err != nil || result.Delivery.OperationID != claimed.ID || result.Delivery.ReviewDigest != original.Review.Digest {
		t.Fatalf("expired lease result=%+v %v", result, err)
	}
}

func TestDeliveryRetryDoesNotQuarantineOrMigratePreviewFailures(t *testing.T) {
	for _, name := range []string{"missing", "corrupt", "future", "incognito"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			store := NewOperationsStore(filepath.Join(root, "state.json"), nil)
			raw := []byte("not json")
			if name == "future" {
				raw = []byte(`{"schema_version":999}`)
			}
			if name != "missing" {
				if err := os.WriteFile(store.Path(), raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			request := retryRequest("absent")
			if name == "incognito" {
				request.PrivacyMode = privacy.ModeIncognito
			}
			if _, err := PrepareDeliveryRetry(store, request); err == nil {
				t.Fatal("invalid recovery accepted")
			}
			entries, _ := os.ReadDir(root)
			want := 1
			if name == "missing" {
				want = 0
			}
			if len(entries) != want {
				t.Fatal("preview created or quarantined files")
			}
			if name != "missing" {
				after, _ := os.ReadFile(store.Path())
				if string(after) != string(raw) {
					t.Fatal("preview changed bytes")
				}
			}
		})
	}
}

func TestDeliveryRetryRequiresOriginalCompatiblePrivacyEvidence(t *testing.T) {
	for _, name := range []string{"legacy_audit", "blocked", "wrong_audience", "unknown_mode", "foreign_provider", "terminal", "attempt_limit", "mapping_changed"} {
		t.Run(name, func(t *testing.T) {
			store, _, op, _ := queuedRecovery(t)
			state, _, _ := InspectOperationsState(store)
			request := retryRequest(op.ID)
			switch name {
			case "legacy_audit":
				state.CapabilityOutbox[0].Audit = nil
			case "blocked":
				state.CapabilityOutbox[0].Audit.Decision = privacy.DecisionBlock
				state.CapabilityOutbox[0].Audit.Digest, _ = capabilityAuditDigest(*state.CapabilityOutbox[0].Audit)
			case "wrong_audience":
				state.CapabilityOutbox[0].Audit.AudienceDigest = "sha256:" + strings.Repeat("0", 64)
				state.CapabilityOutbox[0].Audit.Digest, _ = capabilityAuditDigest(*state.CapabilityOutbox[0].Audit)
			case "unknown_mode":
				request.PrivacyMode = "unknown"
			case "foreign_provider":
				state.CapabilityBindings[0].Provider = "github"
			case "terminal":
				state.CapabilityOutbox[0].State = DeliveryFailed
			case "attempt_limit":
				state.CapabilityOutbox[0].Attempts = 8
			case "mapping_changed":
				state.CapabilityBindings[0].CapabilityRevision = "future"
			}
			if _, err := prepareDeliveryRetry(state, request); err == nil {
				t.Fatal("incompatible recovery accepted")
			}
		})
	}
}

func TestDeliveryRetryClaimChecksEvidenceUnderLock(t *testing.T) {
	store, _, op, _ := queuedRecovery(t)
	plan, err := PrepareDeliveryRetry(store, retryRequest(op.ID))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = store.ClaimCapabilityOperation(CollaborationCapability, op.ID, RetryPolicy{})
	before, _ := os.ReadFile(store.Path())
	_, found, err := store.claimCapabilityDueChecked(CollaborationCapability, op.ID, RetryPolicy{}, func(state OperationsState, _ time.Time) error {
		current, err := prepareDeliveryRetry(state, plan.Request)
		if err != nil {
			return err
		}
		if digestValue(current) != digestValue(plan) {
			return context.Canceled
		}
		return nil
	})
	if err == nil || found {
		t.Fatal("claim ignored stale locked evidence")
	}
	if after, _ := os.ReadFile(store.Path()); string(after) != string(before) {
		t.Fatal("rejected CAS mutated lease")
	}
}

func TestDeliveryRetryFailureStaysVisibleAndNeverConsumesUnrelatedQueue(t *testing.T) {
	store, _, op, original := queuedRecovery(t)
	otherRequest := localMarkdownWriteRequest(filepath.Join(t.TempDir(), "other-folder"))
	otherRequest.BindingID = "unrelated-binding"
	other, err := PrepareLocalMarkdownWrite(otherRequest)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveBinding(Binding{ID: otherRequest.BindingID, Connection: other.Preview.Connection, LocalProjectID: otherRequest.Source.Target.ProjectID, RemoteContainer: other.Request.Directory, Direction: DirectionBoth, Authority: AuthorityLocalPrimary, Mapping: LocalMarkdownMapping()}, CredentialReference{Profile: otherRequest.Profile}, LocalMarkdownEvidenceRevision); err != nil {
		t.Fatal(err)
	}
	unrelated, _, err := store.EnqueueReviewed(other.Preview, LocalMarkdownEvidenceRevision, other.Review, other.Review.Digest)
	if err != nil {
		t.Fatal(err)
	}
	// A real filesystem failure, not a rewritten state fixture.
	if err := os.WriteFile(original.Request.Directory, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := PrepareDeliveryRetry(store, retryRequest(op.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyDeliveryRetry(context.Background(), store, plan, plan.Digest); err == nil {
		t.Fatal("failed folder was reported delivered")
	}
	state, _, err := InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, pending := range state.CapabilityOutbox {
		if pending.ID == op.ID && (pending.State != DeliveryFailed || pending.Attempts != 1 || pending.LastFailureCode == "") {
			t.Fatal("failure evidence not retained")
		}
		if pending.ID == unrelated.ID && (pending.State != DeliveryQueued || pending.Attempts != 0) {
			t.Fatal("unrelated queue consumed")
		}
	}
	if _, err := os.Stat(other.Request.Directory); !os.IsNotExist(err) {
		t.Fatal("unrelated destination touched")
	}
}

func TestDeliveryRetryRedactsReviewButBindsFullEvidence(t *testing.T) {
	store, _, op, _ := queuedRecovery(t)
	state, _, _ := InspectOperationsState(store)
	var preview Preview
	if err := json.Unmarshal(state.CapabilityOutbox[0].Payload, &preview); err != nil {
		t.Fatal(err)
	}
	credentialFixture := "sk-ant-api03-" + strings.Repeat("x", 100)
	for i := range preview.Writes {
		if preview.Writes[i].LocalField == FieldBody {
			preview.Writes[i].Value = credentialFixture
		}
	}
	preview.Digest, _ = previewDigest(preview)
	state.CapabilityOutbox[0].Payload, _ = json.Marshal(preview)
	state.CapabilityOutbox[0].PreviewDigest = preview.Digest
	state.CapabilityOutbox[0].PayloadDigest = rawDigest(state.CapabilityOutbox[0].Payload)
	plan, err := prepareDeliveryRetry(state, retryRequest(op.ID))
	if err != nil || strings.Contains(plan.Text, credentialFixture) || !strings.Contains(plan.Text, "[redacted:") {
		t.Fatal("review display did not redact credential fixture", err)
	}
	// Change hidden content which renders to the same redaction marker. A
	// display-only digest would miss this substitution.
	for i := range preview.Writes {
		if preview.Writes[i].LocalField == FieldBody {
			preview.Writes[i].Value = "sk-ant-api03-" + strings.Repeat("y", 100)
		}
	}
	preview.Digest, _ = previewDigest(preview)
	state.CapabilityOutbox[0].Payload, _ = json.Marshal(preview)
	state.CapabilityOutbox[0].PreviewDigest = preview.Digest
	state.CapabilityOutbox[0].PayloadDigest = rawDigest(state.CapabilityOutbox[0].Payload)
	changed, err := prepareDeliveryRetry(state, retryRequest(op.ID))
	if err != nil || changed.Text != plan.Text || changed.EvidenceDigest == plan.EvidenceDigest {
		t.Fatal("evidence did not bind original complete values", err)
	}
}

func TestDeliveryRetryBoundsDisplay(t *testing.T) {
	store, _, op, _ := queuedRecovery(t)
	state, _, _ := InspectOperationsState(store)
	var preview Preview
	if err := json.Unmarshal(state.CapabilityOutbox[0].Payload, &preview); err != nil {
		t.Fatal(err)
	}
	for i := range preview.Writes {
		if preview.Writes[i].LocalField == FieldBody {
			preview.Writes[i].Value = strings.Repeat("界", 17000)
		}
	}
	preview.Digest, _ = previewDigest(preview)
	state.CapabilityOutbox[0].Payload, _ = json.Marshal(preview)
	state.CapabilityOutbox[0].PreviewDigest = preview.Digest
	state.CapabilityOutbox[0].PayloadDigest = rawDigest(state.CapabilityOutbox[0].Payload)
	plan, err := prepareDeliveryRetry(state, retryRequest(op.ID))
	if err != nil || !plan.DisplayTruncated || len([]rune(plan.Text)) != 16000 {
		t.Fatalf("bounded plan=%+v err=%v", plan, err)
	}
}
