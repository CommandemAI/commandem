package collabsync

import (
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// RecoveryRetrySelection is the exact evidence copied from a retained inbox
// entry. An operation identity alone cannot silently select a changed review.
type RecoveryRetrySelection struct {
	OperationID   string `json:"operation_id"`
	BindingID     string `json:"binding_id"`
	LocalRevision string `json:"local_revision"`
	PreviewDigest string `json:"preview_digest"`
	ReviewDigest  string `json:"review_digest"`
	PayloadDigest string `json:"payload_digest"`
}

type RecoveryRetryPreviewRequest struct {
	SchemaVersion int                      `json:"schema_version"`
	Selections    []RecoveryRetrySelection `json:"selections"`
	Limit         int                      `json:"limit,omitempty"`
	PrivacyMode   privacy.Mode             `json:"privacy_mode,omitempty"`
}

// This is neither an apply artifact nor approval. The existing individual
// review owns delivery authorization and its fresh, locked evidence checks.
type RecoveryRetryPreview struct {
	SchemaVersion int                         `json:"schema_version"`
	ObservedAt    time.Time                   `json:"observed_at"`
	Selected      int                         `json:"selected"`
	Inspected     int                         `json:"inspected"`
	Omitted       int                         `json:"omitted"`
	Entries       []RecoveryRetryPreviewEntry `json:"entries"`
	Effect        string                      `json:"effect"`
}

type RecoveryRetryPreviewEntry struct {
	Selection   RecoveryRetrySelection `json:"selection"`
	Disposition string                 `json:"disposition"`
	Mechanism   string                 `json:"mechanism"`
	Attempts    *int                   `json:"attempts,omitempty"`
	NotBefore   *time.Time             `json:"not_before,omitempty"`
	Deadline    string                 `json:"deadline"`
}

func validateRecoveryRetryPreviewRequest(request RecoveryRetryPreviewRequest) (int, error) {
	if request.PrivacyMode == privacy.ModeIncognito {
		return 0, errors.New("Incognito cannot inspect a persistent retry selection")
	}
	if request.PrivacyMode != "" && request.PrivacyMode != privacy.ModeStandard && request.PrivacyMode != privacy.ModeStrict {
		return 0, errors.New("retry selection requires standard or strict privacy mode")
	}
	if request.SchemaVersion != 1 || len(request.Selections) == 0 || len(request.Selections) > 1000 || request.Limit < 0 || request.Limit > 100 {
		return 0, errors.New("retry selection requires schema 1, 1..1000 entries and a limit of 1..100 or omitted")
	}
	seen := make(map[string]bool, len(request.Selections))
	for _, selection := range request.Selections {
		for _, identity := range []string{selection.OperationID, selection.BindingID, selection.LocalRevision} {
			if identity == "" || len(identity) > 512 || !utf8.ValidString(identity) || strings.TrimSpace(identity) != identity || strings.ContainsFunc(identity, unicode.IsControl) {
				return 0, errors.New("retry selection requires bounded exact identities and revisions")
			}
		}
		for _, proof := range []string{selection.PreviewDigest, selection.ReviewDigest, selection.PayloadDigest} {
			hexProof := strings.TrimPrefix(proof, "sha256:")
			if len(hexProof) != 64 || strings.ToLower(proof) != proof {
				return 0, errors.New("retry selection requires canonical SHA-256 proof digests")
			}
			if _, err := hex.DecodeString(hexProof); err != nil {
				return 0, errors.New("retry selection requires canonical SHA-256 proof digests")
			}
		}
		if seen[selection.OperationID] {
			return 0, errors.New("retry selection contains duplicate operation identities")
		}
		seen[selection.OperationID] = true
	}
	limit := request.Limit
	if limit == 0 {
		limit = 20
	}
	if limit > len(request.Selections) {
		limit = len(request.Selections)
	}
	return limit, nil
}

// PreviewRecoveryRetries validates the full request before persistent reads,
// then inspects one atomic store snapshot without locks, quarantine, migration
// writes, adapter creation, directory probes or provider transport.
func PreviewRecoveryRetries(store *OperationsStore, request RecoveryRetryPreviewRequest, observedAt time.Time) (RecoveryRetryPreview, error) {
	limit, err := validateRecoveryRetryPreviewRequest(request)
	if err != nil {
		return RecoveryRetryPreview{}, err
	}
	if observedAt.IsZero() {
		return RecoveryRetryPreview{}, errors.New("retry preview requires an observation time")
	}
	state, _, err := InspectOperationsState(store)
	if err != nil || state.SchemaVersion != OperationsStoreSchemaVersion {
		return RecoveryRetryPreview{}, errors.New("retry preview: operations state is unreadable or incompatible")
	}
	return previewRecoveryRetries(state, request, limit, observedAt.UTC()), nil
}

func previewRecoveryRetries(state OperationsState, request RecoveryRetryPreviewRequest, limit int, observedAt time.Time) RecoveryRetryPreview {
	preview := RecoveryRetryPreview{SchemaVersion: 1, ObservedAt: observedAt, Selected: len(request.Selections), Inspected: limit,
		Omitted: len(request.Selections) - limit, Entries: []RecoveryRetryPreviewEntry{},
		Effect: "Read only. No retry was started. Deadline elapsed does not authorize delivery or verify destination health; open a fresh individual original-delivery review before applying."}
	ops := make(map[string]CapabilityOperation)
	for _, op := range state.CapabilityOutbox {
		if op.Capability == CollaborationCapability {
			ops[op.ID] = op
		}
	}
	for _, selection := range request.Selections[:limit] {
		entry := RecoveryRetryPreviewEntry{Selection: selection, Disposition: "not_found", Mechanism: "selected_operation_not_retained", Deadline: "unknown"}
		op, ok := ops[selection.OperationID]
		if !ok {
			preview.Entries = append(preview.Entries, entry)
			continue
		}
		entry.Attempts = &op.Attempts
		if op.State != DeliveryRetry {
			entry.Disposition, entry.Mechanism = "no_longer_pending", "selected_operation_not_in_retry_inbox"
		} else {
			retained, err := outboxOperationFromCapability(op)
			if err != nil || selection.BindingID != op.BindingID || selection.LocalRevision != retained.Preview.SourceRevision ||
				selection.PreviewDigest != op.PreviewDigest || selection.ReviewDigest != op.ReviewDigest || selection.PayloadDigest != op.PayloadDigest {
				entry.Disposition, entry.Mechanism = "stale_evidence", "selected_proof_disagrees_with_retained_operation"
			} else {
				plan, err := prepareDeliveryRetry(state, DeliveryRetryRequest{SchemaVersion: 1, OperationID: op.ID, PrivacyMode: request.PrivacyMode})
				entry.Disposition, entry.Mechanism = "review_unavailable", "existing_delivery_review_engine_refused"
				if err == nil {
					entry.Disposition, entry.Mechanism = "review_available", "existing_delivery_review_reconstructed"
					deadline := plan.NotBefore.UTC()
					entry.NotBefore = &deadline
					entry.Deadline = "elapsed"
					if deadline.After(observedAt) {
						entry.Deadline = "waiting"
					}
				}
			}
		}
		preview.Entries = append(preview.Entries, entry)
	}
	return preview
}
