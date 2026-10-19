package collabsync

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
	basestore "github.com/CommandemAI/commandem/internal/store"
)

const SavedLocalMarkdownCommentDeliverySchemaVersion = 1

// SavedLocalMarkdownCommentDeliveryMaxBytes bounds an extracted compact plan
// plus one trailing newline to the strict CLI input budget. It is a format
// budget, not a destination artifact limit or an ergonomics calibration.
const SavedLocalMarkdownCommentDeliveryMaxBytes = 2 << 20

const savedLocalMarkdownCommentDeliveryKind = "saved_local_markdown_comment_delivery"

// SavedLocalMarkdownCommentDeliveryPlan is a distinct outbound approval. Its
// opaque durable envelope retains the complete captured inspection, including
// the saved binding metadata that the ordinary mapping digest does not cover.
// An older adapter cannot interpret this envelope as a valid Preview.
type SavedLocalMarkdownCommentDeliveryPlan struct {
	SchemaVersion int                           `json:"schema_version"`
	Kind          string                        `json:"kind"`
	Inspection    SavedLocalMarkdownCommentPlan `json:"inspection"`
	Digest        string                        `json:"digest"`
	Disclosures   []string                      `json:"disclosures"`
}

// PrepareSavedLocalMarkdownCommentDelivery uses captured evidence only. It
// neither establishes current saved state nor accesses the destination.
func PrepareSavedLocalMarkdownCommentDelivery(binding CapabilityBinding, request SavedLocalMarkdownCommentRequest) (SavedLocalMarkdownCommentDeliveryPlan, error) {
	inspection, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		return SavedLocalMarkdownCommentDeliveryPlan{}, err
	}
	return savedLocalMarkdownCommentDeliveryPlan(inspection)
}

// InspectSavedLocalMarkdownCommentDelivery inherits the strict, non-migrating
// read-only inspector. Selecting this plan does not approve or enqueue it.
func InspectSavedLocalMarkdownCommentDelivery(store *OperationsStore, request SavedLocalMarkdownCommentRequest) (SavedLocalMarkdownCommentDeliveryPlan, error) {
	inspection, err := InspectSavedLocalMarkdownComment(store, request)
	if err != nil {
		return SavedLocalMarkdownCommentDeliveryPlan{}, err
	}
	return savedLocalMarkdownCommentDeliveryPlan(inspection)
}

func savedLocalMarkdownCommentDeliveryPlan(inspection SavedLocalMarkdownCommentPlan) (SavedLocalMarkdownCommentDeliveryPlan, error) {
	plan := SavedLocalMarkdownCommentDeliveryPlan{
		SchemaVersion: SavedLocalMarkdownCommentDeliverySchemaVersion,
		Kind:          savedLocalMarkdownCommentDeliveryKind,
		Inspection:    inspection,
		Disclosures: []string{
			"Delivery requires explicit approval of this complete delivery digest, not the inspection or privacy-review digest.",
			"The exact saved push-only destination is checked before enqueue and at claim; configuration and native Comments are not created or changed.",
			"The complete reviewed payload is retained locally in mode-0600 operations state; receipts contain identities and digests, not Comment content.",
			"Authorization is captured at claim, not continuously revoked afterward; filesystem access and crash durability are not established by this plan.",
		},
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return SavedLocalMarkdownCommentDeliveryPlan{}, errors.New("saved Local Markdown Comment delivery cannot encode its approval")
	}
	plan.Digest = rawDigest(raw)
	if !validProofDigest(plan.Digest) {
		return SavedLocalMarkdownCommentDeliveryPlan{}, errors.New("saved Local Markdown Comment delivery cannot digest its approval")
	}
	raw, err = json.Marshal(plan)
	if err != nil {
		return SavedLocalMarkdownCommentDeliveryPlan{}, errors.New("saved Local Markdown Comment delivery cannot encode its approval")
	}
	if len(raw)+1 > SavedLocalMarkdownCommentDeliveryMaxBytes {
		return SavedLocalMarkdownCommentDeliveryPlan{}, errors.New("saved Local Markdown Comment delivery plan exceeds its 2 MiB canonical JSON limit")
	}
	return plan, nil
}

// ValidateSavedLocalMarkdownCommentDeliveryApproval checks the captured plan
// and approval prefix only. It does not establish current saved state, grant
// delivery authority, or access the operations store or destination.
func ValidateSavedLocalMarkdownCommentDeliveryApproval(plan SavedLocalMarkdownCommentDeliveryPlan, approvedDigest string) error {
	if !validProofDigest(approvedDigest) {
		return errors.New("saved Local Markdown Comment delivery requires an explicit delivery approval digest")
	}
	if err := validateSavedLocalMarkdownCommentDeliveryPlan(plan); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(plan.Digest), []byte(approvedDigest)) != 1 {
		return errors.New("saved Local Markdown Comment delivery approval does not match the complete delivery plan")
	}
	return nil
}

// ApplySavedLocalMarkdownCommentDelivery persists one exact proof atomically,
// then routes only its selected operation through the shared delivery worker.
// A completed replay returns historical evidence without opening a destination.
func ApplySavedLocalMarkdownCommentDelivery(ctx context.Context, store *OperationsStore, plan SavedLocalMarkdownCommentDeliveryPlan, approvedDigest string) (LocalMarkdownWriteResult, error) {
	if err := ValidateSavedLocalMarkdownCommentDeliveryApproval(plan, approvedDigest); err != nil {
		return LocalMarkdownWriteResult{}, err
	}
	op, created, err := enqueueSavedLocalMarkdownCommentDelivery(store, plan)
	if err != nil {
		return LocalMarkdownWriteResult{}, err
	}
	if op.State == DeliveryDone {
		return savedLocalMarkdownCommentDeliveryResult(op, false), nil
	}
	adapter, err := NewConfiguredMarkdownAdapter(plan.Inspection.Binding)
	if err != nil {
		return LocalMarkdownWriteResult{}, errors.New("saved Local Markdown Comment delivery cannot construct its local adapter")
	}
	if _, found, err := store.RunCapabilityPush(ctx, CollaborationCapability, op.ID, adapter, RetryPolicy{}); err != nil {
		return LocalMarkdownWriteResult{}, errors.New("saved Local Markdown Comment delivery failed; inspect the durable operation state before retrying")
	} else if !found {
		return LocalMarkdownWriteResult{}, errors.New("saved Local Markdown Comment delivery is not currently due or is already claimed")
	}
	state, _, err := store.readBindingRemovalState()
	if err != nil {
		return LocalMarkdownWriteResult{}, errors.New("saved Local Markdown Comment delivery cannot inspect its durable result")
	}
	for _, current := range state.CapabilityOutbox {
		if current.ID == op.ID {
			return savedLocalMarkdownCommentDeliveryResult(current, created), nil
		}
	}
	return LocalMarkdownWriteResult{}, errors.New("saved Local Markdown Comment delivery operation is missing from durable state")
}

func savedLocalMarkdownCommentDeliveryResult(op CapabilityOperation, created bool) LocalMarkdownWriteResult {
	result := LocalMarkdownWriteResult{SchemaVersion: LocalMarkdownWriteSchemaVersion, OperationID: op.ID, BindingID: op.BindingID, State: op.State, PreviewDigest: op.PreviewDigest, ReviewDigest: op.ReviewDigest, Created: created}
	if op.Result != nil {
		result.RemoteID, result.RemoteRevision = op.Result.RemoteID, op.Result.RemoteRevision
	}
	return result
}

func validateSavedLocalMarkdownCommentDeliveryPlan(plan SavedLocalMarkdownCommentDeliveryPlan) error {
	if plan.SchemaVersion != SavedLocalMarkdownCommentDeliverySchemaVersion || plan.Kind != savedLocalMarkdownCommentDeliveryKind {
		return errors.New("unsupported saved Local Markdown Comment delivery plan")
	}
	recomputed, err := PrepareSavedLocalMarkdownCommentDelivery(plan.Inspection.Binding, plan.Inspection.Request)
	if err != nil {
		return err
	}
	got, ge := json.Marshal(plan)
	want, we := json.Marshal(recomputed)
	if ge == nil && len(got)+1 > SavedLocalMarkdownCommentDeliveryMaxBytes {
		return errors.New("saved Local Markdown Comment delivery plan exceeds its 2 MiB canonical JSON limit")
	}
	if ge != nil || we != nil || !validProofDigest(plan.Digest) || rawDigest(got) != rawDigest(want) {
		return errors.New("saved Local Markdown Comment delivery plan no longer matches its captured evidence")
	}
	if err := VerifyOutboundApproval(plan.Inspection.Review, plan.Inspection.Preview, plan.Inspection.Review.Digest); err != nil {
		return errors.New("saved Local Markdown Comment delivery privacy review is denied or invalid")
	}
	// The envelope retains more than mapped writes. Inspect all exported strings
	// before persistence, without replacing approved bytes with sanitized ones.
	if savedLocalMarkdownCommentDeliveryHasCredentials(reflect.ValueOf(plan), 0) {
		return errors.New("saved Local Markdown Comment delivery refuses credential-like material in its retained evidence")
	}
	return nil
}

func savedLocalMarkdownCommentDeliveryHasCredentials(value reflect.Value, depth int) bool {
	if depth > 64 {
		return true
	}
	if !value.IsValid() {
		return false
	}
	if value.Type() == reflect.TypeOf(json.RawMessage{}) {
		var decoded any
		if json.Unmarshal(value.Bytes(), &decoded) != nil {
			return true
		}
		return savedLocalMarkdownCommentDeliveryHasCredentials(reflect.ValueOf(decoded), depth+1)
	}
	switch value.Kind() {
	case reflect.String:
		return len(secrets.Scan(value.String())) > 0
	case reflect.Pointer, reflect.Interface:
		return !value.IsNil() && savedLocalMarkdownCommentDeliveryHasCredentials(value.Elem(), depth+1)
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			field := value.Type().Field(i)
			if field.PkgPath == "" && strings.Split(field.Tag.Get("json"), ",")[0] != "-" && savedLocalMarkdownCommentDeliveryHasCredentials(value.Field(i), depth+1) {
				return true
			}
		}
	case reflect.Array, reflect.Slice:
		for i := 0; i < value.Len(); i++ {
			if savedLocalMarkdownCommentDeliveryHasCredentials(value.Index(i), depth+1) {
				return true
			}
		}
	case reflect.Map:
		entries := value.MapRange()
		for entries.Next() {
			if savedLocalMarkdownCommentDeliveryHasCredentials(entries.Key(), depth+1) || savedLocalMarkdownCommentDeliveryHasCredentials(entries.Value(), depth+1) {
				return true
			}
		}
	}
	return false
}

func enqueueSavedLocalMarkdownCommentDelivery(store *OperationsStore, plan SavedLocalMarkdownCommentDeliveryPlan) (CapabilityOperation, bool, error) {
	if store == nil || strings.TrimSpace(store.path) == "" || !utf8.ValidString(store.path) {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery requires an operations store path")
	}
	if err := store.checkCapabilityBindingCreateArtifacts(false); err != nil {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery refuses ambiguous operations artifacts")
	}
	if _, _, err := store.readBindingRemovalState(); err != nil {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery requires strict current operations state")
	}
	release, err := basestore.Lock(store.path)
	if err != nil {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery cannot acquire its operations lock")
	}
	defer release()
	if err := store.checkCapabilityBindingCreateArtifacts(true); err != nil {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery refuses ambiguous operations artifacts")
	}
	state, _, err := store.readBindingRemovalState()
	if err != nil {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery requires strict current operations state")
	}
	payload, err := json.Marshal(plan)
	if err != nil {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery cannot encode its durable proof")
	}
	inspection := plan.Inspection
	review := CapabilityReview{
		Capability: CollaborationCapability, BindingID: inspection.Binding.ID,
		BindingDigest: inspection.Binding.ContractDigest, CapabilityRevision: inspection.Binding.CapabilityRevision,
		PreviewDigest: inspection.Preview.Digest, ApprovalDigest: plan.Digest,
		Payload: payload, PayloadDigest: rawDigest(payload), Audit: cloneCapabilityAudit(&inspection.Review.Audit),
	}
	review.ID = stableID("capability-review", review.Capability+"\x00"+review.BindingID+"\x00"+review.ApprovalDigest)
	id := capabilityOperationIdentity(review)
	for _, current := range state.CapabilityOutbox {
		if current.ID != id {
			continue
		}
		if current.Capability != review.Capability || current.BindingID != review.BindingID || current.BindingDigest != review.BindingDigest || current.CapabilityRevision != review.CapabilityRevision || current.ReviewID != review.ID || current.ReviewDigest != plan.Digest || current.PreviewDigest != review.PreviewDigest || current.PayloadDigest != review.PayloadDigest || rawDigest(current.Payload) != review.PayloadDigest || canonicalJSON(current.Audit) != canonicalJSON(review.Audit) {
			return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery operation proof collides with retained state")
		}
		if current.State != DeliveryDone {
			if _, err := savedLocalMarkdownCommentDeliveryCurrentBinding(state, plan); err != nil {
				return CapabilityOperation{}, false, err
			}
			if inspection.Binding.Provider == ObsidianVaultFilesProvider {
				if _, err := NewConfiguredMarkdownAdapter(inspection.Binding); err != nil {
					return CapabilityOperation{}, false, err
				}
			}
		}
		return current, false, nil
	}
	if _, err := savedLocalMarkdownCommentDeliveryCurrentBinding(state, plan); err != nil {
		return CapabilityOperation{}, false, err
	}
	if inspection.Binding.Provider == ObsidianVaultFilesProvider {
		if _, err := NewConfiguredMarkdownAdapter(inspection.Binding); err != nil {
			return CapabilityOperation{}, false, err
		}
	}
	for _, current := range state.CapabilityReviews {
		if current.ID == review.ID {
			return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery review exists without its atomic operation")
		}
	}
	if store.clock == nil {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery requires a valid operations clock")
	}
	now := store.clock.Now().UTC()
	if now.IsZero() {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery requires a valid operations clock")
	}
	review.State, review.CreatedAt, review.ConsumedBy, review.ConsumedAt = CapabilityReviewConsumed, now, id, now
	op := CapabilityOperation{
		ID: id, Capability: review.Capability, BindingID: review.BindingID, BindingDigest: review.BindingDigest,
		CapabilityRevision: review.CapabilityRevision, ReviewID: review.ID, ReviewDigest: plan.Digest,
		PreviewDigest: review.PreviewDigest, Payload: append(json.RawMessage(nil), payload...), PayloadDigest: review.PayloadDigest,
		Audit: cloneCapabilityAudit(review.Audit), IdempotencyKey: stableID("idem", id), State: DeliveryQueued,
		CreatedAt: now, UpdatedAt: now,
	}
	state.CapabilityReviews = append(state.CapabilityReviews, review)
	state.CapabilityOutbox = append(state.CapabilityOutbox, op)
	canonicalizeOperationsState(&state)
	if ValidateOperationsState(state) != nil {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery would invalidate retained operations state")
	}
	if store.checkCapabilityBindingCreateArtifacts(true) != nil || store.writeUnlocked(state) != nil {
		return CapabilityOperation{}, false, errors.New("saved Local Markdown Comment delivery cannot persist its atomic operation")
	}
	return op, true, nil
}

// This is the full-snapshot seam: mapping proof alone does not bind runtime
// enablement, credentials or store-owned timestamps. Both enqueue and claim
// use it on their authoritative locked snapshot.
func savedLocalMarkdownCommentDeliveryCurrentBinding(state OperationsState, plan SavedLocalMarkdownCommentDeliveryPlan) (CapabilityBinding, error) {
	binding, found := capabilityBinding(state, CollaborationCapability, plan.Inspection.Binding.ID)
	raw, err := json.Marshal(binding)
	if !found || err != nil || rawDigest(raw) != plan.Inspection.BindingSnapshotDigest {
		return CapabilityBinding{}, errors.New("saved Local Markdown Comment delivery binding snapshot is stale")
	}
	return cloneCapabilityBinding(binding), nil
}

// The ordinary Preview has neither kind nor inspection fields. Detect even a
// damaged saved envelope, then decode strictly rather than falling back to an
// adapter's older Preview interpretation or stripping unknown proof members.
func savedLocalMarkdownCommentDeliveryPayload(payload json.RawMessage) (SavedLocalMarkdownCommentDeliveryPlan, bool, error) {
	var members map[string]json.RawMessage
	if json.Unmarshal(payload, &members) != nil {
		return SavedLocalMarkdownCommentDeliveryPlan{}, false, nil
	}
	_, hasKind := members["kind"]
	_, hasInspection := members["inspection"]
	if !hasKind && !hasInspection {
		return SavedLocalMarkdownCommentDeliveryPlan{}, false, nil
	}
	var plan SavedLocalMarkdownCommentDeliveryPlan
	if decodeBindingRemovalJSON(payload, &plan) != nil {
		return SavedLocalMarkdownCommentDeliveryPlan{}, true, errors.New("saved Local Markdown Comment delivery retained envelope is invalid")
	}
	if err := validateSavedLocalMarkdownCommentDeliveryPlan(plan); err != nil {
		return SavedLocalMarkdownCommentDeliveryPlan{}, true, err
	}
	return plan, true, nil
}

func savedLocalMarkdownCommentDeliveryClaimBinding(state OperationsState, op CapabilityOperation) (*CapabilityBinding, error) {
	if op.Capability != CollaborationCapability {
		return nil, nil
	}
	plan, saved, err := savedLocalMarkdownCommentDeliveryPayload(op.Payload)
	if err != nil || !saved {
		return nil, err
	}
	inspection := plan.Inspection
	if op.BindingID != inspection.Binding.ID || op.BindingDigest != inspection.Binding.ContractDigest || op.CapabilityRevision != inspection.Binding.CapabilityRevision || op.PreviewDigest != inspection.Preview.Digest || op.ReviewDigest != plan.Digest || op.PayloadDigest != rawDigest(op.Payload) || canonicalJSON(op.Audit) != canonicalJSON(inspection.Review.Audit) {
		return nil, errors.New("saved Local Markdown Comment delivery operation does not match its retained approval")
	}
	binding, err := savedLocalMarkdownCommentDeliveryCurrentBinding(state, plan)
	if err != nil {
		return nil, err
	}
	return &binding, nil
}
