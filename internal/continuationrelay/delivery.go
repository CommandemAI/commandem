package continuationrelay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

// DeliveryAcceptance is evidence supplied by the provider request boundary
// after a fresh destination session accepted the exact reviewed payload. It is
// deliberately narrower than a provider result: relay delivery does not imply
// that the turn completed or that the task succeeded.
type DeliveryAcceptance struct {
	SchemaVersion        int       `json:"schema_version"`
	RelayID              string    `json:"relay_id"`
	TransitionID         string    `json:"transition_id"`
	PayloadRevision      string    `json:"payload_revision"`
	RunID                string    `json:"run_id"`
	DestinationSessionID string    `json:"destination_session_id"`
	TurnSequence         int       `json:"turn_sequence"`
	WrittenAt            time.Time `json:"written_at"`
	AcceptedAt           time.Time `json:"accepted_at"`
	Accepted             bool      `json:"accepted"`
}

type DeliveryResolution struct {
	Route    Route                           `json:"route"`
	Manifest *contextmanifest.Manifest       `json:"manifest,omitempty"`
	Error    *transitionplan.StructuredError `json:"error,omitempty"`
}

// SealDelivery promotes a prospective reviewed bridge into delivered evidence
// only after the provider request boundary supplies an acceptance. Failed
// spawns and rejected writes retain the original reviewed route and draft, so
// lifecycle code can retry without fabricating delivery.
func SealDelivery(route Route, bridge transitionplan.ReviewedBridge, acceptance DeliveryAcceptance) DeliveryResolution {
	blocked := func(code, detail string) DeliveryResolution {
		return DeliveryResolution{Route: route, Error: &transitionplan.StructuredError{
			Code: code, Detail: detail, Recoverable: true,
		}}
	}
	if acceptance.SchemaVersion != SchemaVersion || route.SchemaVersion != SchemaVersion ||
		acceptance.RelayID == "" || acceptance.RelayID != route.RelayID {
		return blocked("relay_delivery_identity_changed", "delivery acceptance does not bind the exact relay")
	}
	if route.Status != "ready" || route.ContextPolicy != PolicyReviewedMatrix || route.ContextState != StateReviewed ||
		route.Error != nil || route.TransitionID == "" || route.PayloadRevision == "" {
		return blocked("relay_delivery_not_ready", "relay does not contain a ready reviewed Matrix bridge")
	}
	if !acceptance.Accepted {
		return blocked("relay_delivery_not_accepted", "destination provider request was not accepted")
	}
	if acceptance.WrittenAt.IsZero() || acceptance.WrittenAt.After(acceptance.AcceptedAt) {
		return blocked("relay_delivery_write_unproven", "provider request write evidence is missing or after acceptance")
	}
	if acceptance.TransitionID != route.TransitionID || acceptance.PayloadRevision != route.PayloadRevision ||
		acceptance.RunID == "" || acceptance.DestinationSessionID == "" || acceptance.TurnSequence < 1 || acceptance.AcceptedAt.IsZero() {
		return blocked("relay_delivery_evidence_invalid", "provider acceptance evidence is incomplete or changed")
	}
	if acceptance.DestinationSessionID == route.Source.Session.NativeSessionID {
		return blocked("relay_delivery_session_reused", "destination must be a fresh native session")
	}
	if bridge.Status != "ready" || bridge.Payload == "" || bridge.PayloadRevision != route.PayloadRevision ||
		payloadDigest(bridge.Payload) != route.PayloadRevision || bridge.ManifestDraft == nil {
		return blocked("relay_delivery_payload_changed", "reviewed payload or prospective manifest changed before delivery")
	}
	draft := cloneManifest(*bridge.ManifestDraft)
	if !prospectiveManifestBinds(draft, route, bridge) {
		return blocked("relay_delivery_manifest_changed", "prospective manifest does not bind the exact relay evidence")
	}
	delivered := 0
	for i := range draft.Entries {
		if draft.Entries[i].State == "delivered" {
			return blocked("relay_delivery_manifest_changed", "prospective manifest already claims delivery")
		}
		if draft.Entries[i].State == "selected" {
			draft.Entries[i].State = "delivered"
			delivered++
		}
	}
	if delivered == 0 {
		return blocked("relay_delivery_manifest_changed", "prospective manifest has no selected context")
	}
	draft.CapturedAt = acceptance.AcceptedAt.UTC()
	draft.RunID = acceptance.RunID
	draft.SessionID = acceptance.DestinationSessionID
	draft.TurnSeq = acceptance.TurnSequence
	manifestID, err := manifestDigest(draft)
	if err != nil {
		return blocked("relay_delivery_manifest_invalid", "delivered manifest could not be sealed")
	}
	route.ContextState = StateDelivered
	route.ContextReason = "reviewed_matrix_bridge_accepted"
	route.RequestWrittenAt = acceptance.WrittenAt.UTC().Format(time.RFC3339Nano)
	route.DestinationSessionID = acceptance.DestinationSessionID
	route.ManifestID = manifestID
	return DeliveryResolution{Route: route, Manifest: &draft}
}

func prospectiveManifestBinds(manifest contextmanifest.Manifest, route Route, bridge transitionplan.ReviewedBridge) bool {
	if !manifest.CapturedAt.IsZero() || manifest.RunID != "" || manifest.SessionID != "" || manifest.TurnSeq != 0 ||
		manifest.Agent != route.Destination.Provider || manifest.Account != route.Destination.Account ||
		manifest.Project != route.Destination.ProjectID || manifest.Model != route.Destination.RequestedModel ||
		manifest.Effort != route.Destination.RequestedEffort || manifest.RequestBytes != len([]byte(bridge.Payload)) ||
		manifest.Transition == nil {
		return false
	}
	transition := manifest.Transition
	return transition.TransitionID == route.TransitionID && transition.PlanRevision == route.PlanRevision &&
		transition.PreviewRevision == route.PreviewRevision && transition.PayloadRevision == route.PayloadRevision
}

func cloneManifest(manifest contextmanifest.Manifest) contextmanifest.Manifest {
	manifest.Entries = append([]contextmanifest.Entry(nil), manifest.Entries...)
	manifest.Unknown = append([]string(nil), manifest.Unknown...)
	manifest.Limits = append([]contextmanifest.Limit(nil), manifest.Limits...)
	manifest.Continuity = append([]contextmanifest.ContinuityEvidence(nil), manifest.Continuity...)
	if manifest.Transition != nil {
		transition := *manifest.Transition
		manifest.Transition = &transition
	}
	return manifest
}

func payloadDigest(payload string) string {
	sum := sha256.Sum256([]byte(payload))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func manifestDigest(manifest contextmanifest.Manifest) (string, error) {
	data, err := json.Marshal(manifest)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "manifest:" + hex.EncodeToString(sum[:]), nil
}
