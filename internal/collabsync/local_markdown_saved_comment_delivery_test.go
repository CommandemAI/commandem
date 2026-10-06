package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// These independent controls use only temporary saved configuration and native
// content. They do not imply that a captured Source is a current native revision.
func savedCommentDeliveryFixture615(t *testing.T) (string, *OperationsStore, *fakeClock, CapabilityBinding, SavedLocalMarkdownCommentRequest, SavedLocalMarkdownCommentDeliveryPlan) {
	t.Helper()
	root, store, binding, request := savedCommentStoredFixture615(t)
	clock := &fakeClock{now: binding.UpdatedAt}
	store = NewOperationsStore(store.Path(), clock)
	plan, err := InspectSavedLocalMarkdownCommentDelivery(store, request)
	if err != nil {
		t.Fatal(err)
	}
	return root, store, clock, binding, request, plan
}

func savedCommentDeliveryState615(t *testing.T, store *OperationsStore) OperationsState {
	t.Helper()
	state, _, err := InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func savedCommentDeliveryOperation615(t *testing.T, state OperationsState, id string) CapabilityOperation {
	t.Helper()
	for _, op := range state.CapabilityOutbox {
		if op.ID == id {
			return op
		}
	}
	t.Fatal("expected durable reviewed operation was not found")
	return CapabilityOperation{}
}

// The operations store indents nested RawMessages. Remove only insignificant
// JSON whitespace, retaining every member, value, order, and string spelling;
// typed decoding here could silently discard an unexpected retained field.
func savedCommentDeliveryJSONEqual615(t *testing.T, left, right []byte) bool {
	t.Helper()
	var l, r bytes.Buffer
	if err := json.Compact(&l, left); err != nil {
		t.Fatal("invalid retained JSON comparison input", err)
	}
	if err := json.Compact(&r, right); err != nil {
		t.Fatal("invalid expected JSON comparison input", err)
	}
	return bytes.Equal(l.Bytes(), r.Bytes())
}

// Retain a complete capability-owned envelope using the ordinary public store
// API. This fixture isolates the generic/selected claim and recovery consumers
// from the product Apply method, which normally enqueues and delivers at once.
func queueSavedCommentDelivery615(t *testing.T, store *OperationsStore, plan SavedLocalMarkdownCommentDeliveryPlan) CapabilityOperation {
	t.Helper()
	payload, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	inspection := plan.Inspection
	review, created, err := store.SaveCapabilityReview(CapabilityReview{
		Capability: CollaborationCapability, BindingID: inspection.Binding.ID,
		BindingDigest: inspection.Binding.ContractDigest, CapabilityRevision: inspection.Binding.CapabilityRevision,
		PreviewDigest: inspection.Preview.Digest, ApprovalDigest: plan.Digest,
		Payload: payload, Audit: cloneCapabilityAudit(&inspection.Review.Audit),
	})
	if err != nil || !created {
		t.Fatalf("retain delivery envelope: created=%v error=%v", created, err)
	}
	op, created, err := store.ConsumeCapabilityReview(CollaborationCapability, review.ID, plan.Digest)
	if err != nil || !created {
		t.Fatalf("consume delivery envelope: created=%v error=%v", created, err)
	}
	if !savedCommentDeliveryJSONEqual615(t, op.Payload, payload) || op.PayloadDigest != rawDigest(payload) || op.ReviewDigest != plan.Digest {
		t.Fatal("fixture did not deliver the complete approved plan into the outbox")
	}
	return op
}

type savedCommentDeliveryAdapter615 struct {
	requests []CapabilityPushRequest
	delegate CapabilityOperationsAdapter
	before   func(CapabilityPushRequest)
	failOnce bool
}

func (a *savedCommentDeliveryAdapter615) PushCapability(ctx context.Context, request CapabilityPushRequest) (CapabilityPushResult, error) {
	request.Binding = cloneCapabilityBinding(request.Binding)
	request.Payload = append(json.RawMessage(nil), request.Payload...)
	a.requests = append(a.requests, request)
	if a.before != nil {
		a.before(request)
	}
	if a.failOnce {
		a.failOnce = false
		return CapabilityPushResult{}, &DeliveryError{Kind: FailureTransient, Code: "fixture_offline", Cause: errors.New("synthetic transport failure")}
	}
	if a.delegate != nil {
		return a.delegate.PushCapability(ctx, request)
	}
	return CapabilityPushResult{RemoteID: "fixture-remote", RemoteRevision: "fixture-remote-revision"}, nil
}

func (*savedCommentDeliveryAdapter615) PullCapability(context.Context, CapabilityPullRequest) (CapabilityPullPage, error) {
	return CapabilityPullPage{}, errors.New("push-only delivery control must not pull")
}

func mutateSavedCommentDeliveryBinding615(t *testing.T, store *OperationsStore, id string, change func(*CapabilityBinding)) {
	t.Helper()
	if err := store.update(func(state *OperationsState, _ time.Time) error {
		for i := range state.CapabilityBindings {
			if state.CapabilityBindings[i].Capability == CollaborationCapability && state.CapabilityBindings[i].ID == id {
				change(&state.CapabilityBindings[i])
				return nil
			}
		}
		return errors.New("fixture binding not found")
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSavedLocalMarkdownCommentDeliveryReadOnlyPlanAndDistinctApproval(t *testing.T) {
	root, store, _, binding, request, plan := savedCommentDeliveryFixture615(t)
	before := savedCommentTree615(t, root)
	pure, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request)
	if err != nil || !reflect.DeepEqual(plan, pure) {
		t.Fatalf("pure and stored delivery plans differ: %v", err)
	}
	legacy, err := InspectSavedLocalMarkdownComment(store, request)
	if err != nil || legacy.ApplyAvailable || !reflect.DeepEqual(plan.Inspection, legacy) {
		t.Fatal("distinct delivery preview changed the legacy apply-unavailable contract", err)
	}
	if plan.SchemaVersion != SavedLocalMarkdownCommentDeliverySchemaVersion || plan.Kind != "saved_local_markdown_comment_delivery" || !validProofDigest(plan.Digest) || len(plan.Disclosures) == 0 {
		t.Fatal("delivery plan is missing its versioned identity or visible boundaries")
	}
	unsigned := plan
	unsigned.Digest = ""
	raw, err := json.Marshal(unsigned)
	if err != nil || rawDigest(raw) != plan.Digest || plan.Digest == legacy.Digest || plan.Digest == legacy.Review.Digest {
		t.Fatal("approval does not bind the entire distinct delivery plan", err)
	}
	savedCommentAssertTree615(t, root, before)
	for _, approval := range []string{"", legacy.Digest, legacy.Review.Digest, "sha256:" + strings.Repeat("0", 64)} {
		if _, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, approval); err == nil {
			t.Fatal("inspection or privacy proof was accepted as delivery approval")
		}
		savedCommentAssertTree615(t, root, before)
	}

	// Pure preparation must not touch even a nonexistent captured destination.
	pureRoot := t.TempDir()
	binding, request = savedCommentFixture615(t)
	savedCommentRewriteContract615(t, &binding, &request, func(contract *Binding) {
		contract.RemoteContainer = filepath.Join(pureRoot, "not-created")
	})
	before = savedCommentTree615(t, pureRoot)
	if _, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request); err != nil {
		t.Fatal(err)
	}
	savedCommentAssertTree615(t, pureRoot, before)
}

func TestSavedLocalMarkdownCommentDeliveryPreservesSavedBindingAndNativeContent(t *testing.T) {
	root, store, _, binding, _, plan := savedCommentDeliveryFixture615(t)
	nativePath := filepath.Join(root, "support", "native-comments.json")
	nativeBefore, err := os.ReadFile(nativePath)
	if err != nil {
		t.Fatal(err)
	}
	unrelatedBefore := savedCommentTree615(t, binding.RemoteContainer)["unrelated.md"]
	unrelatedRequest := plan.Inspection.Request
	unrelatedRequest.BindingID = "unrelated-saved-destination"
	unrelatedBinding, found := capabilityBinding(savedCommentDeliveryState615(t, store), CollaborationCapability, unrelatedRequest.BindingID)
	if !found {
		t.Fatal("independently saved unrelated destination fixture was not found")
	}
	unrelatedRequest.ContractDigest = unrelatedBinding.ContractDigest
	unrelatedRequest.Source.ID, unrelatedRequest.Source.Revision = "unrelated-comment", "unrelated-revision"
	unrelatedRequest.Source.Body = "Queued independently. Do not deliver with the selected Comment."
	unrelatedPlan, err := InspectSavedLocalMarkdownComment(store, unrelatedRequest)
	if err != nil {
		t.Fatal(err)
	}
	unrelated, created, err := store.EnqueueReviewed(unrelatedPlan.Preview, binding.CapabilityRevision, unrelatedPlan.Review, unrelatedPlan.Review.Digest)
	if err != nil || !created {
		t.Fatal("unrelated ordinary review setup", err)
	}
	before := savedCommentDeliveryState615(t, store)
	queuedBefore := savedCommentDeliveryOperation615(t, before, unrelated.ID)
	result, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, plan.Digest)
	if err != nil || result.State != DeliveryDone || !result.Created || result.OperationID == "" || result.BindingID != binding.ID || result.ReviewDigest != plan.Digest || result.PreviewDigest != plan.Inspection.Preview.Digest {
		t.Fatalf("actual push-only delivery: result=%+v error=%v", result, err)
	}
	after := savedCommentDeliveryState615(t, store)
	if !reflect.DeepEqual(before.CapabilityBindings, after.CapabilityBindings) {
		t.Fatal("delivery rewrote complete saved configuration or widened direction")
	}
	if !reflect.DeepEqual(queuedBefore, savedCommentDeliveryOperation615(t, after, unrelated.ID)) {
		t.Fatal("selected delivery consumed or changed unrelated outbox work")
	}
	if raw, err := os.ReadFile(nativePath); err != nil || !bytes.Equal(raw, nativeBefore) {
		t.Fatal("outbound delivery rewrote the existing native Comment", err)
	}
	if entry := savedCommentTree615(t, binding.RemoteContainer)["unrelated.md"]; !reflect.DeepEqual(entry, unrelatedBefore) {
		t.Fatal("outbound delivery changed unrelated destination bytes or metadata")
	}
	files, err := filepath.Glob(filepath.Join(binding.RemoteContainer, "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatal("actual reviewed destination must receive exactly one managed Comment", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil || !bytes.Contains(raw, []byte(plan.Inspection.Request.Source.Body)) || bytes.Contains(raw, []byte(unrelatedRequest.Source.Body)) {
		t.Fatal("destination did not receive only the approved captured body", err)
	}
	op := savedCommentDeliveryOperation615(t, after, result.OperationID)
	payload, err := json.Marshal(plan)
	if err != nil || !savedCommentDeliveryJSONEqual615(t, op.Payload, payload) || op.PayloadDigest != rawDigest(payload) || op.Attempts != 1 || op.State != DeliveryDone || op.ReviewDigest != plan.Digest {
		t.Fatal("durable operation lost the complete approved delivery envelope", err)
	}
	if len(after.CapabilityOutbox) != 2 || len(after.CapabilityReviews) != 2 || len(after.CapabilityReceipts) != 1 {
		t.Fatal("delivery duplicated evidence or consumed the unrelated operation")
	}
	resultRaw, err := json.Marshal(result)
	receiptsRaw, receiptErr := json.Marshal(after.CapabilityReceipts)
	if err != nil || receiptErr != nil || bytes.Contains(resultRaw, []byte(plan.Inspection.Request.Source.Body)) || bytes.Contains(receiptsRaw, []byte(plan.Inspection.Request.Source.Body)) {
		t.Fatal("captured Comment content entered the content-free result or receipt")
	}
}

func TestSavedLocalMarkdownCommentDeliveryTamperingRefusesBeforeMutation(t *testing.T) {
	for _, name := range []string{"schema", "kind", "digest", "disclosures", "body", "binding timestamp", "inspection digest", "apply available", "privacy verdict"} {
		t.Run(name, func(t *testing.T) {
			root, store, _, _, _, plan := savedCommentDeliveryFixture615(t)
			approval := plan.Digest
			switch name {
			case "schema":
				plan.SchemaVersion++
			case "kind":
				plan.Kind = "another_delivery"
			case "digest":
				plan.Digest = "sha256:" + strings.Repeat("1", 64)
			case "disclosures":
				plan.Disclosures[0] = "A substituted scope claim."
			case "body":
				plan.Inspection.Request.Source.Body = "A substituted captured Comment."
			case "binding timestamp":
				plan.Inspection.Binding.UpdatedAt = plan.Inspection.Binding.UpdatedAt.Add(time.Second)
			case "inspection digest":
				plan.Inspection.Digest = "sha256:" + strings.Repeat("1", 64)
			case "apply available":
				plan.Inspection.ApplyAvailable = true
			case "privacy verdict":
				plan.Inspection.Review.Allowed = false
			}
			before := savedCommentTree615(t, root)
			if _, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, approval); err == nil {
				t.Fatal("modified delivery envelope was accepted")
			}
			savedCommentAssertTree615(t, root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryPrivacyAndIncognitoRefuseWithoutStateAccess(t *testing.T) {
	for _, name := range []string{"private default", "acknowledgement required", "synthetic credential"} {
		t.Run(name, func(t *testing.T) {
			root, store, _, binding, request, _ := savedCommentDeliveryFixture615(t)
			switch name {
			case "private default":
				request.Source.Visibility = VisibilityPrivate
			case "acknowledgement required":
				request.Source.Body, request.Acknowledged = "Synthetic scan-shape control: 000-00-0000.", false
			case "synthetic credential":
				request.Source.Body = "Synthetic credential control: ghp_" + strings.Repeat("x", 36)
			}
			plan, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request)
			if err != nil || plan.Inspection.Review.Allowed {
				t.Fatal("denied privacy evidence was not exposed in the review", err)
			}
			before := savedCommentTree615(t, root)
			if _, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, plan.Digest); err == nil {
				t.Fatal("blocked privacy review became delivery approval")
			}
			savedCommentAssertTree615(t, root, before)
		})
	}
	root, store, _, binding, request, plan := savedCommentDeliveryFixture615(t)
	request.PrivacyMode = privacy.ModeIncognito
	if _, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request); err == nil || !strings.Contains(strings.ToLower(err.Error()), "incognito") {
		t.Fatal("pure Incognito refusal missing", err)
	}
	if _, err := InspectSavedLocalMarkdownCommentDelivery(nil, request); err == nil || !strings.Contains(strings.ToLower(err.Error()), "incognito") {
		t.Fatal("persistent lookup took priority over Incognito", err)
	}
	plan.Inspection.Request.PrivacyMode = privacy.ModeIncognito
	if err := os.WriteFile(store.Path(), []byte("{broken state must not be read or quarantined"), 0600); err != nil {
		t.Fatal(err)
	}
	before := savedCommentTree615(t, root)
	if _, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, plan.Digest); err == nil || !strings.Contains(strings.ToLower(err.Error()), "incognito") {
		t.Fatal("Apply read persistent state before its Incognito refusal", err)
	}
	savedCommentAssertTree615(t, root, before)
}

func TestSavedLocalMarkdownCommentDeliveryApplyDoesNotMigrateOrQuarantineInvalidState(t *testing.T) {
	for _, name := range []string{"missing", "corrupt", "future", "old", "duplicate", "unknown member", "symlink", "temporary artifact", "nonregular lock"} {
		t.Run(name, func(t *testing.T) {
			root, store, _, _, _, plan := savedCommentDeliveryFixture615(t)
			raw, err := os.ReadFile(store.Path())
			if err != nil {
				t.Fatal(err)
			}
			write := func(raw []byte) {
				t.Helper()
				if err := os.WriteFile(store.Path(), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			switch name {
			case "missing":
				if err := os.Remove(store.Path()); err != nil {
					t.Fatal(err)
				}
			case "corrupt":
				write([]byte("{incomplete"))
			case "future", "old":
				var value map[string]json.RawMessage
				if err := json.Unmarshal(raw, &value); err != nil {
					t.Fatal(err)
				}
				version := OperationsStoreSchemaVersion + 1
				if name == "old" {
					version = OperationsStoreSchemaVersion - 1
				}
				value["schema_version"], _ = json.Marshal(version)
				raw, err = json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				write(raw)
			case "duplicate", "unknown member":
				suffix := `,"schema_version":6}`
				if name == "unknown member" {
					suffix = `,"future_policy":true}`
				}
				write(append(append([]byte{}, bytes.TrimSpace(raw)[:len(bytes.TrimSpace(raw))-1]...), []byte(suffix)...))
			case "symlink":
				preserved := filepath.Join(root, "preserved-operations.json")
				if err := os.Rename(store.Path(), preserved); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(preserved, store.Path()); err != nil {
					t.Fatal(err)
				}
			case "temporary artifact":
				if err := os.WriteFile(store.Path()+".tmp", []byte("unconfirmed operations state"), 0600); err != nil {
					t.Fatal(err)
				}
			case "nonregular lock":
				if err := os.Remove(store.Path() + ".lck"); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				if err := os.Mkdir(store.Path()+".lck", 0700); err != nil {
					t.Fatal(err)
				}
			}
			before := savedCommentTree615(t, root)
			if _, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, plan.Digest); err == nil {
				t.Fatal("unsafe operations state became an approved delivery")
			}
			savedCommentAssertTree615(t, root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryFullSavedMetadataGuardBeforeEnqueue(t *testing.T) {
	for _, name := range []string{"updated timestamp", "created timestamp", "credential reference", "pull enabled", "push disabled"} {
		t.Run(name, func(t *testing.T) {
			root, store, _, binding, _, plan := savedCommentDeliveryFixture615(t)
			mutateSavedCommentDeliveryBinding615(t, store, binding.ID, func(current *CapabilityBinding) {
				switch name {
				case "updated timestamp":
					current.UpdatedAt = current.UpdatedAt.Add(time.Second)
				case "created timestamp":
					current.CreatedAt = current.CreatedAt.Add(-time.Second)
				case "credential reference":
					current.Credential.Reference = "SAVED_DELIVERY_FIXTURE_CREDENTIAL"
				case "pull enabled":
					current.PullEnabled = true
				case "push disabled":
					current.PushEnabled, current.PullEnabled = false, true
				}
			})
			state := savedCommentDeliveryState615(t, store)
			current, found := capabilityBinding(state, CollaborationCapability, binding.ID)
			if !found || current.ContractDigest != binding.ContractDigest || bytes.Equal(mustJSON(current), mustJSON(binding)) {
				t.Fatal("stale full-snapshot treatment did not preserve the narrower contract digest")
			}
			before := savedCommentTree615(t, root)
			if _, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, plan.Digest); err == nil {
				t.Fatal("same-contract changed saved metadata was accepted for enqueue")
			}
			savedCommentAssertTree615(t, root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryClaimsCheckEnvelopeAndFullSnapshot(t *testing.T) {
	for _, selected := range []bool{false, true} {
		for _, change := range []string{"none", "updated timestamp", "credential reference", "pull enabled", "tampered envelope"} {
			t.Run(map[bool]string{false: "generic", true: "selected"}[selected]+"/"+change, func(t *testing.T) {
				root, store, _, binding, _, plan := savedCommentDeliveryFixture615(t)
				op := queueSavedCommentDelivery615(t, store, plan)
				if change == "tampered envelope" {
					changed := plan
					changed.Disclosures = append([]string(nil), changed.Disclosures...)
					changed.Disclosures[0] = "Substituted scope after approval."
					payload, err := json.Marshal(changed)
					if err != nil {
						t.Fatal(err)
					}
					if err := store.update(func(state *OperationsState, _ time.Time) error {
						for i := range state.CapabilityReviews {
							if state.CapabilityReviews[i].ID == op.ReviewID {
								state.CapabilityReviews[i].Payload, state.CapabilityReviews[i].PayloadDigest = payload, rawDigest(payload)
							}
						}
						for i := range state.CapabilityOutbox {
							if state.CapabilityOutbox[i].ID == op.ID {
								state.CapabilityOutbox[i].Payload, state.CapabilityOutbox[i].PayloadDigest = payload, rawDigest(payload)
							}
						}
						return nil
					}); err != nil {
						t.Fatal(err)
					}
				} else if change != "none" {
					mutateSavedCommentDeliveryBinding615(t, store, binding.ID, func(current *CapabilityBinding) {
						switch change {
						case "updated timestamp":
							current.UpdatedAt = current.UpdatedAt.Add(time.Second)
						case "credential reference":
							current.Credential.Reference = "SAVED_DELIVERY_FIXTURE_CREDENTIAL"
						case "pull enabled":
							current.PullEnabled = true
						}
					})
				}
				before := savedCommentTree615(t, root)
				adapter := &savedCommentDeliveryAdapter615{}
				var found bool
				var err error
				if selected {
					_, found, err = store.RunCapabilityPush(context.Background(), CollaborationCapability, op.ID, adapter, RetryPolicy{})
				} else {
					_, found, err = store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{})
				}
				if change != "none" {
					if err == nil || found || len(adapter.requests) != 0 {
						t.Fatalf("stale or modified envelope reached adapter: found=%v calls=%d error=%v", found, len(adapter.requests), err)
					}
					savedCommentAssertTree615(t, root, before)
					return
				}
				if err != nil || !found || len(adapter.requests) != 1 || !reflect.DeepEqual(adapter.requests[0].Binding, binding) {
					t.Fatalf("same-snapshot claim control not delivered: found=%v error=%v", found, err)
				}
				var preview Preview
				if err := json.Unmarshal(adapter.requests[0].Payload, &preview); err != nil || !reflect.DeepEqual(preview, plan.Inspection.Preview) || adapter.requests[0].ReviewDigest != plan.Digest || adapter.requests[0].IdempotencyKey != op.IdempotencyKey {
					t.Fatal("adapter did not receive only the approved Preview and stable envelope identity", err)
				}
			})
		}
	}
}

func TestSavedLocalMarkdownCommentDeliveryUsesOwnedClaimedBindingAfterStateChange(t *testing.T) {
	_, store, _, binding, _, plan := savedCommentDeliveryFixture615(t)
	op := queueSavedCommentDelivery615(t, store, plan)
	claimed, found, err := store.ClaimCapabilityOperation(CollaborationCapability, op.ID, RetryPolicy{})
	if err != nil || !found {
		t.Fatal("original exact-snapshot claim", err)
	}
	// A controlled change after the claim distinguishes capture from the former
	// Load-after-claim implementation without a race or wall-clock sleep.
	mutateSavedCommentDeliveryBinding615(t, store, binding.ID, func(current *CapabilityBinding) {
		current.UpdatedAt = current.UpdatedAt.Add(time.Second)
		current.Credential.Reference = "SAVED_DELIVERY_FIXTURE_CREDENTIAL"
	})
	adapter, err := NewLocalMarkdownAdapter(binding.RemoteContainer)
	if err != nil {
		t.Fatal(err)
	}
	captured := &savedCommentDeliveryAdapter615{delegate: adapter}
	_, delivered, err := store.runClaimedCapabilityPush(context.Background(), CollaborationCapability, claimed, found, nil, captured, RetryPolicy{})
	if err != nil || !delivered || len(captured.requests) != 1 || !reflect.DeepEqual(captured.requests[0].Binding, binding) {
		t.Fatalf("post-claim reload substituted mutable saved metadata: delivered=%v calls=%d error=%v", delivered, len(captured.requests), err)
	}
	state := savedCommentDeliveryState615(t, store)
	current, ok := capabilityBinding(state, CollaborationCapability, binding.ID)
	if !ok || current.Credential.Reference != "SAVED_DELIVERY_FIXTURE_CREDENTIAL" || !current.UpdatedAt.Equal(binding.UpdatedAt.Add(time.Second)) {
		t.Fatal("delivery erased the later saved metadata change")
	}
	if pending := savedCommentDeliveryOperation615(t, state, op.ID); pending.State != DeliveryDone || pending.Attempts != 1 {
		t.Fatal("captured claim was not completed through the shared runtime")
	}
	files, err := filepath.Glob(filepath.Join(binding.RemoteContainer, "comments", "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatal("captured claim did not produce one real managed Comment", err)
	}
}

func TestSavedLocalMarkdownCommentDeliveryCompletedReplayIsHistoricalAndSideEffectFree(t *testing.T) {
	root, store, _, binding, request, plan := savedCommentDeliveryFixture615(t)
	first, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, plan.Digest)
	if err != nil || first.State != DeliveryDone {
		t.Fatal("initial exact delivery", err)
	}
	replacement := cloneCapabilityBinding(binding)
	savedCommentRewriteContract615(t, &replacement, &request, func(contract *Binding) {
		contract.RemoteContainer = filepath.Join(root, "new-destination-not-created")
	})
	mutateSavedCommentDeliveryBinding615(t, store, binding.ID, func(current *CapabilityBinding) {
		replacement.UpdatedAt = current.UpdatedAt.Add(time.Second)
		*current = replacement
	})
	before := savedCommentTree615(t, root)
	replay, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, plan.Digest)
	if err != nil || replay.Created || replay.OperationID != first.OperationID || replay.State != DeliveryDone || replay.RemoteID != first.RemoteID || replay.RemoteRevision != first.RemoteRevision {
		t.Fatalf("historical completed replay: result=%+v error=%v", replay, err)
	}
	savedCommentAssertTree615(t, root, before)
	state := savedCommentDeliveryState615(t, store)
	if len(state.CapabilityOutbox) != 1 || len(state.CapabilityReviews) != 1 || len(state.CapabilityReceipts) != 1 || savedCommentDeliveryOperation615(t, state, first.OperationID).Attempts != 1 {
		t.Fatal("completed replay queued or executed another delivery")
	}
	current, found := capabilityBinding(state, CollaborationCapability, binding.ID)
	if !found || !savedCommentDeliveryJSONEqual615(t, mustJSON(current), mustJSON(replacement)) {
		t.Fatal("historical replay retargeted current saved destination")
	}
}

func TestSavedLocalMarkdownCommentDeliveryTransientRecoveryPreservesWholeEnvelope(t *testing.T) {
	for _, route := range []string{"generic", "selected", "reviewed recovery"} {
		t.Run(route, func(t *testing.T) {
			_, store, clock, binding, _, plan := savedCommentDeliveryFixture615(t)
			op := queueSavedCommentDelivery615(t, store, plan)
			local, err := NewLocalMarkdownAdapter(binding.RemoteContainer)
			if err != nil {
				t.Fatal(err)
			}
			adapter := &savedCommentDeliveryAdapter615{delegate: local, failOnce: true}
			if _, found, err := store.RunCapabilityPush(context.Background(), CollaborationCapability, op.ID, adapter, RetryPolicy{}); err == nil || !found || len(adapter.requests) != 1 {
				t.Fatal("transient adapter treatment did not execute and fail once", err)
			}
			failed := savedCommentDeliveryOperation615(t, savedCommentDeliveryState615(t, store), op.ID)
			if failed.State != DeliveryRetry || failed.Attempts != 1 || failed.LastFailureCode != "fixture_offline" || failed.IdempotencyKey != op.IdempotencyKey || !bytes.Equal(failed.Payload, op.Payload) || failed.ReviewDigest != plan.Digest {
				t.Fatal("transient failure changed approval, retained payload or operation identity")
			}
			if files, err := filepath.Glob(filepath.Join(binding.RemoteContainer, "comments", "*.md")); err != nil || len(files) != 0 {
				t.Fatal("synthetic pre-delivery transport failure touched the destination", err)
			}
			clock.Advance(failed.NextAttemptAt.Sub(clock.Now()) + time.Second)
			if route == "reviewed recovery" {
				recovery, err := PrepareDeliveryRetry(store, DeliveryRetryRequest{SchemaVersion: 1, OperationID: op.ID})
				if err != nil || recovery.ReviewDigest != plan.Digest || recovery.PreviewDigest != plan.Inspection.Preview.Digest {
					t.Fatal("recovery did not reopen the original complete delivery envelope", err)
				}
				result, err := ApplyDeliveryRetry(context.Background(), store, recovery, recovery.Digest)
				if err != nil || result.Delivery.OperationID != op.ID || result.Delivery.State != DeliveryDone || result.Delivery.Created {
					t.Fatal("reviewed recovery did not deliver the original operation", err)
				}
			} else {
				var found bool
				if route == "generic" {
					_, found, err = store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{})
				} else {
					_, found, err = store.RunCapabilityPush(context.Background(), CollaborationCapability, op.ID, adapter, RetryPolicy{})
				}
				if err != nil || !found || len(adapter.requests) != 2 || !reflect.DeepEqual(adapter.requests[0], adapter.requests[1]) {
					t.Fatal("retry substituted adapter binding, payload or idempotency identity", err)
				}
			}
			state := savedCommentDeliveryState615(t, store)
			done := savedCommentDeliveryOperation615(t, state, op.ID)
			if len(state.CapabilityOutbox) != 1 || len(state.CapabilityReviews) != 1 || len(state.CapabilityReceipts) != 1 || done.State != DeliveryDone || done.Attempts != 2 || done.IdempotencyKey != op.IdempotencyKey || done.PayloadDigest != op.PayloadDigest || !bytes.Equal(done.Payload, op.Payload) {
				t.Fatal("recovery duplicated or weakened the original approval envelope")
			}
			if files, err := filepath.Glob(filepath.Join(binding.RemoteContainer, "comments", "*.md")); err != nil || len(files) != 1 {
				t.Fatal("recovery must produce exactly one managed Comment", err)
			}
			captured := &savedCommentDeliveryAdapter615{}
			if _, found, err := store.RunCapabilityPush(context.Background(), CollaborationCapability, op.ID, captured, RetryPolicy{}); err != nil || found || len(captured.requests) != 0 {
				t.Fatal("completed recovery executed the adapter again", err)
			}
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryScansUnmappedRetainedMetadataBeforePersistence(t *testing.T) {
	for _, field := range []string{"source id", "source revision", "provenance account"} {
		t.Run(field, func(t *testing.T) {
			root, store, _, binding, request, _ := savedCommentDeliveryFixture615(t)
			// Construct the detector shape at runtime. It is wholly synthetic and
			// never names a real credential or account.
			credential := "ghp_" + strings.Repeat("x", 36)
			switch field {
			case "source id":
				request.Source.ID = credential
			case "source revision":
				request.Source.Revision = credential
			case "provenance account":
				request.Source.Provenance.Account = credential
			}
			mappedOnly, err := PrepareSavedLocalMarkdownComment(binding, request)
			if err != nil || !mappedOnly.Review.Allowed || mappedOnly.Review.Audit.FindingCount != 0 {
				t.Fatal("mapped-write-only positive control did not retain allowed metadata evidence", err)
			}
			plan, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request)
			if err != nil || !reflect.DeepEqual(plan.Inspection, mappedOnly) {
				t.Fatal("read-only delivery preparation changed captured metadata or the legacy inspection", err)
			}
			before := savedCommentTree615(t, root)
			_, err = ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, plan, plan.Digest)
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), "credential") || strings.Contains(err.Error(), credential) || strings.Contains(err.Error(), request.Source.Body) {
				t.Fatal("unmapped synthetic credential was accepted or appeared in a failure message")
			}
			savedCommentAssertTree615(t, root, before)
			state := savedCommentDeliveryState615(t, store)
			if len(state.CapabilityReviews) != 0 || len(state.CapabilityOutbox) != 0 || len(state.CapabilityReceipts) != 0 {
				t.Fatal("refused metadata entered durable approval or receipt state")
			}
			// The same field with an ordinary stable value is a delivery control,
			// not a claim that the captured source is currently native content.
			switch field {
			case "source id":
				request.Source.ID = "ordinary-captured-comment"
			case "source revision":
				request.Source.Revision = "ordinary-captured-revision"
			case "provenance account":
				request.Source.Provenance.Account = "ordinary-origin-account"
			}
			healthy, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request)
			if err != nil {
				t.Fatal(err)
			}
			if result, err := ApplySavedLocalMarkdownCommentDelivery(context.Background(), store, healthy, healthy.Digest); err != nil || result.State != DeliveryDone {
				t.Fatal("ordinary metadata counterpart did not deliver", err)
			}
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryClaimRefusesRetainedCredentialMetadata(t *testing.T) {
	for _, selected := range []bool{false, true} {
		t.Run(map[bool]string{false: "generic", true: "selected"}[selected], func(t *testing.T) {
			root, store, _, binding, request, _ := savedCommentDeliveryFixture615(t)
			credential := "ghp_" + strings.Repeat("x", 36)
			request.Source.Provenance.Account = credential
			plan, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request)
			if err != nil || !plan.Inspection.Review.Allowed {
				t.Fatal("retained credential claim fixture is not independently allowed by the mapped-write review", err)
			}
			// The capability-neutral writer deliberately treats payloads as opaque.
			// Planting via it tests consumers of historical/imported envelopes; the
			// product Apply path above is proven not to persist this payload.
			op := queueSavedCommentDelivery615(t, store, plan)
			before := savedCommentTree615(t, root)
			adapter := &savedCommentDeliveryAdapter615{}
			var found bool
			if selected {
				_, found, err = store.RunCapabilityPush(context.Background(), CollaborationCapability, op.ID, adapter, RetryPolicy{})
			} else {
				_, found, err = store.RunNextCapabilityPush(context.Background(), CollaborationCapability, adapter, RetryPolicy{})
			}
			if err == nil || found || len(adapter.requests) != 0 || strings.Contains(err.Error(), credential) || strings.Contains(err.Error(), request.Source.Body) {
				t.Fatal("historical envelope metadata bypassed claim refusal or entered its failure message")
			}
			savedCommentAssertTree615(t, root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentDeliveryCanonicalByteBudgetIncludesFilledDigestAndNewline(t *testing.T) {
	binding, request := savedCommentFixture615(t)
	// A local provenance account is unmapped captured metadata and appears once
	// in the complete envelope. Growing it permits exact one-byte witnesses,
	// without depending on the number of projected Body copies or digest values.
	request.Source.Provenance.Account = "m"
	base, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	baseRaw, err := json.Marshal(base)
	if err != nil || !validProofDigest(base.Digest) {
		t.Fatal("baseline canonical filled-digest envelope is invalid", err)
	}
	room := SavedLocalMarkdownCommentDeliveryMaxBytes - (len(baseRaw) + 1)
	if room <= 0 {
		t.Fatal("ordinary small delivery fixture unexpectedly exhausts the declared byte budget")
	}
	request.Source.Provenance.Account = strings.Repeat("m", room+1)
	exact, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request)
	if err != nil {
		t.Fatal("exact inclusive byte maximum was refused", err)
	}
	raw, err := json.Marshal(exact)
	if err != nil || !validProofDigest(exact.Digest) || len(raw) != SavedLocalMarkdownCommentDeliveryMaxBytes-1 {
		t.Fatalf("exact boundary was not delivered: canonical bytes=%d maximum=%d error=%v", len(raw), SavedLocalMarkdownCommentDeliveryMaxBytes, err)
	}
	unsigned := exact
	unsigned.Digest = ""
	unsignedRaw, err := json.Marshal(unsigned)
	if err != nil || rawDigest(unsignedRaw) != exact.Digest || len(append(append([]byte(nil), raw...), '\n')) != SavedLocalMarkdownCommentDeliveryMaxBytes {
		t.Fatal("budget excluded the filled digest or emitted newline", err)
	}
	request.Source.Provenance.Account += "m"
	// The old inspector is intentionally still content-bearing and unchanged;
	// this control proves the new budget, rather than unrelated invalid input.
	old, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil || !old.Review.Allowed {
		t.Fatal("one-byte-over input was not accepted by the unchanged inspector", err)
	}
	oversize, err := PrepareSavedLocalMarkdownCommentDelivery(binding, request)
	if err == nil || err.Error() != "saved Local Markdown Comment delivery plan exceeds its 2 MiB canonical JSON limit" || oversize.Digest != "" {
		t.Fatal("one canonical byte beyond the inclusive maximum did not produce the fixed refusal")
	}
}
