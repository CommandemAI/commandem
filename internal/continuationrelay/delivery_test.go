package continuationrelay

import (
	"testing"
	"time"
)

func TestSealDeliveryPromotesOnlySelectedEntriesAfterAcceptance(t *testing.T) {
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	bridgeEvidence := reviewedBridgeFixture(t, request.Source, request.Destination)
	request.Bridge = &bridgeEvidence
	planned := Resolve(request)
	acceptance := DeliveryAcceptance{SchemaVersion: SchemaVersion, RelayID: planned.Route.RelayID,
		TransitionID: planned.Route.TransitionID, PayloadRevision: planned.Route.PayloadRevision,
		RunID: "run:fallback", DestinationSessionID: "codex-session-2", TurnSequence: 3,
		WrittenAt:  time.Date(2026, 9, 29, 2, 29, 59, 0, time.UTC),
		AcceptedAt: time.Date(2026, 9, 29, 2, 30, 0, 0, time.UTC), Accepted: true}

	sealed := SealDelivery(planned.Route, *planned.Bridge, acceptance)
	if sealed.Error != nil || sealed.Manifest == nil || sealed.Route.ContextState != StateDelivered ||
		sealed.Route.DestinationSessionID != acceptance.DestinationSessionID || sealed.Route.ManifestID == "" {
		t.Fatalf("sealed = %+v", sealed)
	}
	if sealed.Manifest.RunID != acceptance.RunID || sealed.Manifest.SessionID != acceptance.DestinationSessionID ||
		sealed.Manifest.TurnSeq != acceptance.TurnSequence || !sealed.Manifest.CapturedAt.Equal(acceptance.AcceptedAt) {
		t.Fatalf("manifest runtime evidence = %+v", sealed.Manifest)
	}
	for _, entry := range sealed.Manifest.Entries {
		if entry.State == "selected" {
			t.Fatalf("selected entry was not promoted: %+v", entry)
		}
		if entry.State != "delivered" && entry.State != "considered" && entry.State != "excluded" {
			t.Fatalf("unexpected delivered manifest state: %+v", entry)
		}
	}
	if planned.Bridge.ManifestDraft.Entries[0].State != "selected" || !planned.Bridge.ManifestDraft.CapturedAt.IsZero() {
		t.Fatalf("prospective evidence was mutated: %+v", planned.Bridge.ManifestDraft)
	}
}

func TestSealDeliveryLeavesRejectedOrFailedSpawnProspective(t *testing.T) {
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	bridgeEvidence := reviewedBridgeFixture(t, request.Source, request.Destination)
	request.Bridge = &bridgeEvidence
	planned := Resolve(request)
	acceptance := DeliveryAcceptance{SchemaVersion: SchemaVersion, RelayID: planned.Route.RelayID,
		TransitionID: planned.Route.TransitionID, PayloadRevision: planned.Route.PayloadRevision,
		RunID: "run:fallback", DestinationSessionID: "codex-session-2", TurnSequence: 3,
		WrittenAt:  time.Date(2026, 9, 29, 2, 29, 59, 0, time.UTC),
		AcceptedAt: time.Date(2026, 9, 29, 2, 30, 0, 0, time.UTC)}

	failed := SealDelivery(planned.Route, *planned.Bridge, acceptance)
	if failed.Error == nil || failed.Error.Code != "relay_delivery_not_accepted" || failed.Manifest != nil ||
		failed.Route.ContextState != StateReviewed || failed.Route.ManifestID != "" {
		t.Fatalf("failed spawn fabricated delivery: %+v", failed)
	}
}

func TestSealDeliveryRejectsChangedEvidenceAndNativeSessionReuse(t *testing.T) {
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	bridgeEvidence := reviewedBridgeFixture(t, request.Source, request.Destination)
	request.Bridge = &bridgeEvidence
	planned := Resolve(request)
	base := DeliveryAcceptance{SchemaVersion: SchemaVersion, RelayID: planned.Route.RelayID,
		TransitionID: planned.Route.TransitionID, PayloadRevision: planned.Route.PayloadRevision,
		RunID: "run:fallback", DestinationSessionID: "codex-session-2", TurnSequence: 3,
		WrittenAt:  time.Date(2026, 9, 29, 2, 29, 59, 0, time.UTC),
		AcceptedAt: time.Date(2026, 9, 29, 2, 30, 0, 0, time.UTC), Accepted: true}

	tests := []struct {
		name   string
		mutate func(*DeliveryAcceptance)
		code   string
	}{
		{"relay", func(a *DeliveryAcceptance) { a.RelayID = "relay:other" }, "relay_delivery_identity_changed"},
		{"write missing", func(a *DeliveryAcceptance) { a.WrittenAt = time.Time{} }, "relay_delivery_write_unproven"},
		{"write after acceptance", func(a *DeliveryAcceptance) { a.WrittenAt = a.AcceptedAt.Add(time.Second) }, "relay_delivery_write_unproven"},
		{"payload", func(a *DeliveryAcceptance) { a.PayloadRevision = "sha256:other" }, "relay_delivery_evidence_invalid"},
		{"session", func(a *DeliveryAcceptance) { a.DestinationSessionID = planned.Route.Source.Session.NativeSessionID }, "relay_delivery_session_reused"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			acceptance := base
			test.mutate(&acceptance)
			got := SealDelivery(planned.Route, *planned.Bridge, acceptance)
			if got.Error == nil || got.Error.Code != test.code || got.Manifest != nil || got.Route.ContextState != StateReviewed {
				t.Fatalf("delivery = %+v", got)
			}
		})
	}
}

func TestSealDeliveryRejectsChangedPayloadAndManifestDestination(t *testing.T) {
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	bridgeEvidence := reviewedBridgeFixture(t, request.Source, request.Destination)
	request.Bridge = &bridgeEvidence
	planned := Resolve(request)
	acceptance := DeliveryAcceptance{SchemaVersion: SchemaVersion, RelayID: planned.Route.RelayID,
		TransitionID: planned.Route.TransitionID, PayloadRevision: planned.Route.PayloadRevision,
		RunID: "run:fallback", DestinationSessionID: "codex-session-2", TurnSequence: 3,
		WrittenAt:  time.Date(2026, 9, 29, 2, 29, 59, 0, time.UTC),
		AcceptedAt: time.Date(2026, 9, 29, 2, 30, 0, 0, time.UTC), Accepted: true}

	changedPayload := *planned.Bridge
	changedPayload.Payload += "tampered"
	if got := SealDelivery(planned.Route, changedPayload, acceptance); got.Error == nil ||
		got.Error.Code != "relay_delivery_payload_changed" || got.Manifest != nil {
		t.Fatalf("changed payload = %+v", got)
	}
	changedManifest := *planned.Bridge
	manifest := cloneManifest(*changedManifest.ManifestDraft)
	manifest.Account = "other-profile"
	changedManifest.ManifestDraft = &manifest
	if got := SealDelivery(planned.Route, changedManifest, acceptance); got.Error == nil ||
		got.Error.Code != "relay_delivery_manifest_changed" || got.Manifest != nil {
		t.Fatalf("changed manifest destination = %+v", got)
	}
}

func TestSealDeliveryIsDeterministicForSameAcceptance(t *testing.T) {
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	bridgeEvidence := reviewedBridgeFixture(t, request.Source, request.Destination)
	request.Bridge = &bridgeEvidence
	planned := Resolve(request)
	acceptance := DeliveryAcceptance{SchemaVersion: SchemaVersion, RelayID: planned.Route.RelayID,
		TransitionID: planned.Route.TransitionID, PayloadRevision: planned.Route.PayloadRevision,
		RunID: "run:fallback", DestinationSessionID: "codex-session-2", TurnSequence: 3,
		WrittenAt:  time.Date(2026, 9, 29, 2, 29, 59, 0, time.UTC),
		AcceptedAt: time.Date(2026, 9, 29, 2, 30, 0, 0, time.UTC), Accepted: true}
	first := SealDelivery(planned.Route, *planned.Bridge, acceptance)
	second := SealDelivery(planned.Route, *planned.Bridge, acceptance)
	if first.Error != nil || second.Error != nil || first.Route.ManifestID != second.Route.ManifestID {
		t.Fatalf("non-deterministic seal: first=%+v second=%+v", first, second)
	}
}
