package continuationrelay

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

const (
	HandbackOffered   = "offered"
	HandbackCancelled = "cancelled"
)

// HandbackOffer is the content-free, relaunch-safe authority for showing one
// reverse transition. The reviewed payload remains in TransitionPlan's private
// review artifact; this record only proves why the offer exists and where its
// unseen-work boundary came from.
type HandbackOffer struct {
	SchemaVersion     int                     `json:"schema_version"`
	RunID             string                  `json:"run_id"`
	ForwardRelayID    string                  `json:"forward_relay_id"`
	ForwardManifestID string                  `json:"forward_manifest_id"`
	RelayID           string                  `json:"relay_id"`
	State             string                  `json:"state"`
	ResetAt           time.Time               `json:"reset_at"`
	ObservedAt        time.Time               `json:"observed_at"`
	ResetIdentity     string                  `json:"reset_identity"`
	ResetRevision     string                  `json:"reset_revision"`
	QuotaWindow       string                  `json:"quota_window"`
	Source            transitionplan.Identity `json:"source"`
	Destination       transitionplan.Identity `json:"destination"`
	SourceRevision    string                  `json:"source_revision"`
	WorkRevision      string                  `json:"work_revision"`
	WorkTurns         int                     `json:"work_turns"`
	Boundary          string                  `json:"boundary"`
	TransitionID      string                  `json:"transition_id"`
	PlanRevision      string                  `json:"plan_revision"`
	PreviewRevision   string                  `json:"preview_revision"`
}

// NewHandbackOffer derives one reverse offer from a sealed forward delivery.
// Callers must supply a revision and count for the transcript slice after the
// fresh fallback session's initial request. No content is retained here.
func NewHandbackOffer(delivery DeliveryRecord, runID string, source transitionplan.Identity,
	sourceRevision, workRevision string, workTurns int, reset limitpolicy.HandbackDecision,
) (HandbackOffer, error) {
	if err := validateDeliveryRecord(delivery); err != nil {
		return HandbackOffer{}, errors.New("handback forward delivery is invalid")
	}
	resetAt, err := time.Parse(time.RFC3339, delivery.Route.Handback.EligibleAt)
	if err != nil || resetAt.IsZero() || delivery.Route.Handback.State != "eligible_after_reset" {
		return HandbackOffer{}, errors.New("handback has no valid reset eligibility")
	}
	if reset.State != "offer" || reset.ObservedAt.IsZero() || reset.ObservedAt.Before(resetAt) ||
		reset.Identity != relayIdentity(delivery.Route.Source) || reset.SignalRevision == "" || reset.Window == "" ||
		reset.Window != delivery.Route.QuotaWindow {
		return HandbackOffer{}, errors.New("handback reset evidence is incomplete")
	}
	if runID == "" || runID != delivery.Manifest.RunID || sourceRevision == "" || workRevision == "" || workTurns < 1 {
		return HandbackOffer{}, errors.New("handback unseen-work evidence is incomplete")
	}
	wantSource := delivery.Route.Destination
	wantSource.Session = transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: source.Session.MatrixNodeID,
		NativeSessionID: delivery.Route.DestinationSessionID}
	if !sameRelayIdentity(source, wantSource) || source.Session.MatrixNodeID == "" {
		return HandbackOffer{}, errors.New("handback source is not the delivered fallback session")
	}
	destination := delivery.Route.Handback.Destination
	if !freshDestinationComplete(destination) || destination.ProjectID != source.ProjectID || destination.Workspace != source.Workspace {
		return HandbackOffer{}, errors.New("handback destination is not the fresh original identity")
	}
	sum := sha256.Sum256([]byte(delivery.RelayID + "\x00" + delivery.ManifestID + "\x00" + sourceRevision + "\x00" + workRevision))
	return HandbackOffer{SchemaVersion: SchemaVersion, RunID: runID, ForwardRelayID: delivery.RelayID,
		ForwardManifestID: delivery.ManifestID, RelayID: "handback:" + hex.EncodeToString(sum[:]),
		State: HandbackOffered, ResetAt: resetAt.UTC(), ObservedAt: reset.ObservedAt.UTC(),
		ResetIdentity: reset.Identity, ResetRevision: reset.SignalRevision, QuotaWindow: reset.Window, Source: source,
		Destination: destination, SourceRevision: sourceRevision, WorkRevision: workRevision,
		WorkTurns: workTurns, Boundary: "after_fallback_initial_request"}, nil
}

func relayIdentity(identity transitionplan.Identity) string {
	value := identity.Provider
	model := identity.RequestedModel
	if model == "" {
		model = identity.ResolvedModel
	}
	if model != "" {
		value += "/" + model
	}
	if identity.Account != "" {
		value += "@" + identity.Account
	}
	return value
}

// BindHandbackPreview makes the durable offer name the exact reverse review
// artifact shown to the owner. Regenerating a preview produces a new binding;
// an old saved review therefore cannot silently authorize newer fallback work.
func BindHandbackPreview(offer HandbackOffer, plan transitionplan.Plan, preview transitionplan.BridgePreview) (HandbackOffer, error) {
	if plan.Source == nil || !sameRelayIdentity(*plan.Source, offer.Source) ||
		!sameRelayIdentity(plan.Destination, offer.Destination) || plan.TransitionID == "" || plan.PlanRevision == "" ||
		preview.TransitionID != plan.TransitionID || preview.PlanRevision != plan.PlanRevision || preview.PreviewRevision == "" {
		return HandbackOffer{}, errors.New("handback preview does not bind the exact reverse transition")
	}
	offer.TransitionID, offer.PlanRevision, offer.PreviewRevision = plan.TransitionID, plan.PlanRevision, preview.PreviewRevision
	return offer, nil
}

func validateHandbackOffer(offer HandbackOffer) error {
	if offer.SchemaVersion != SchemaVersion || offer.RunID == "" || offer.ForwardRelayID == "" ||
		offer.ForwardManifestID == "" || offer.RelayID == "" || offer.State != HandbackOffered && offer.State != HandbackCancelled ||
		offer.ResetAt.IsZero() || offer.ObservedAt.Before(offer.ResetAt) || offer.SourceRevision == "" ||
		offer.ResetIdentity == "" || offer.ResetRevision == "" || offer.QuotaWindow == "" ||
		offer.WorkRevision == "" || offer.WorkTurns < 1 || offer.Boundary != "after_fallback_initial_request" ||
		offer.TransitionID == "" || offer.PlanRevision == "" || offer.PreviewRevision == "" ||
		!sourceIdentityComplete(offer.Source) || !freshDestinationComplete(offer.Destination) ||
		offer.ResetIdentity != relayIdentity(offer.Destination) {
		return errors.New("handback offer is incomplete")
	}
	return nil
}
