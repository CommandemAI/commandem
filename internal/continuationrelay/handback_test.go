package continuationrelay

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

func deliveredHandbackFixture(t *testing.T) DeliveryRecord {
	t.Helper()
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	request.ResetAt = "2026-09-29T05:00:00Z"
	bridgeEvidence := reviewedBridgeFixture(t, request.Source, request.Destination)
	request.Bridge = &bridgeEvidence
	planned := Resolve(request)
	sealed := SealDelivery(planned.Route, *planned.Bridge, DeliveryAcceptance{
		SchemaVersion: SchemaVersion, RelayID: planned.Route.RelayID, TransitionID: planned.Route.TransitionID,
		PayloadRevision: planned.Route.PayloadRevision, RunID: "run:fallback", DestinationSessionID: "fallback-session",
		TurnSequence: 2, WrittenAt: time.Date(2026, 9, 29, 4, 0, 0, 0, time.UTC),
		AcceptedAt: time.Date(2026, 9, 29, 4, 0, 1, 0, time.UTC), Accepted: true,
	})
	if sealed.Error != nil {
		t.Fatalf("seal: %+v", sealed.Error)
	}
	record, err := deliveryRecord(sealed)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestNewHandbackOfferRequiresResetAndExactDeliveredFallback(t *testing.T) {
	delivery := deliveredHandbackFixture(t)
	source := delivery.Route.Destination
	source.Session = transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: "matrix:fallback", NativeSessionID: "fallback-session"}
	before := time.Date(2026, 9, 29, 4, 59, 59, 0, time.UTC)
	reset := limitpolicy.HandbackDecision{State: "offer", Identity: "claude@work", SignalRevision: "sha256:reset",
		Window: "five_hour", ObservedAt: before}
	if _, err := NewHandbackOffer(delivery, "run:fallback", source, "sha256:source", "sha256:work", 2, reset); err == nil {
		t.Fatal("offer was created before reset")
	}
	after := time.Date(2026, 9, 29, 5, 0, 1, 0, time.UTC)
	reset.ObservedAt = after
	offer, err := NewHandbackOffer(delivery, "run:fallback", source, "sha256:source", "sha256:work", 2, reset)
	if err != nil {
		t.Fatal(err)
	}
	if offer.State != HandbackOffered || offer.Boundary != "after_fallback_initial_request" ||
		offer.Destination.Provider != delivery.Route.Source.Provider || offer.Destination.Session.Kind != "fresh" {
		t.Fatalf("offer = %+v", offer)
	}
	changed := source
	changed.Session.NativeSessionID = "another-session"
	if _, err := NewHandbackOffer(delivery, "run:fallback", changed, "sha256:source", "sha256:work", 2, reset); err == nil {
		t.Fatal("offer accepted a different fallback session")
	}
}

func TestHandbackOfferPersistsContentFreeAndRefusesCancelledReplacement(t *testing.T) {
	delivery := deliveredHandbackFixture(t)
	source := delivery.Route.Destination
	source.Session = transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: "matrix:fallback", NativeSessionID: "fallback-session"}
	offer, err := NewHandbackOffer(delivery, "run:fallback", source, "sha256:source", "sha256:work", 2,
		limitpolicy.HandbackDecision{State: "offer", Identity: "claude@work", SignalRevision: "sha256:reset",
			Window: "five_hour", ObservedAt: time.Date(2026, 9, 29, 5, 0, 1, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	offer.TransitionID, offer.PlanRevision, offer.PreviewRevision = "transition:return", "sha256:plan", "sha256:preview"
	base := t.TempDir()
	got, err := writeHandbackOfferAt(base, offer)
	if err != nil || got != offer {
		t.Fatalf("write = %+v err=%v", got, err)
	}
	info, err := os.Stat(handbackOfferPath(base, offer.RunID))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%v err=%v", info, err)
	}
	reloaded, err := readHandbackOfferAt(base, offer.RunID)
	if err != nil || reloaded != offer {
		t.Fatalf("read = %+v err=%v", reloaded, err)
	}
	offer.State = HandbackCancelled
	if _, err := writeHandbackOfferAt(base, offer); err != nil {
		t.Fatal(err)
	}
	offer.State = HandbackOffered
	offer.WorkRevision = "sha256:new-work"
	if _, err := writeHandbackOfferAt(base, offer); err == nil {
		t.Fatal("cancelled offer was replaced")
	}
	data, err := os.ReadFile(filepath.Clean(handbackOfferPath(base, offer.RunID)))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" {
		t.Fatal("empty durable record")
	}
}

func TestBindHandbackPreviewPinsExactReverseReview(t *testing.T) {
	delivery := deliveredHandbackFixture(t)
	source := delivery.Route.Destination
	source.Session = transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: "matrix:fallback", NativeSessionID: "fallback-session"}
	offer, err := NewHandbackOffer(delivery, "run:fallback", source, "sha256:source", "sha256:work", 2,
		limitpolicy.HandbackDecision{State: "offer", Identity: "claude@work", SignalRevision: "sha256:reset",
			Window: "five_hour", ObservedAt: time.Date(2026, 9, 29, 5, 0, 1, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	plan := transitionplan.Plan{TransitionID: "transition:return", PlanRevision: "sha256:plan", Source: &source,
		Destination: offer.Destination}
	preview := transitionplan.BridgePreview{TransitionID: plan.TransitionID, PlanRevision: plan.PlanRevision,
		PreviewRevision: "sha256:preview"}
	bound, err := BindHandbackPreview(offer, plan, preview)
	if err != nil || bound.TransitionID != plan.TransitionID || bound.PreviewRevision != preview.PreviewRevision {
		t.Fatalf("bound=%+v err=%v", bound, err)
	}
	changed := plan
	changed.Destination.Account = "another"
	if _, err := BindHandbackPreview(offer, changed, preview); err == nil {
		t.Fatal("changed reverse destination was accepted")
	}
}
