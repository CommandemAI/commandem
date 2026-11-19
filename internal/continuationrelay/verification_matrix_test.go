package continuationrelay

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

// TestMission603DeterministicVerificationMatrix is the provider-independent
// release gate for the identity, refusal, persistence, and reverse-route
// claims in Mission 603. It deliberately uses synthetic identities and
// manifests; passing it never consumes a provider turn.
func TestMission603DeterministicVerificationMatrix(t *testing.T) {
	t.Run("reviewed identity routes", func(t *testing.T) {
		workspace := transitionplan.Workspace{Kind: "main", ID: "Commandem"}
		cases := []struct {
			name        string
			from, to    string
			fromProfile string
			toProfile   string
		}{
			{name: "same-provider Profile", from: "claude", fromProfile: "work", to: "claude", toProfile: "spare"},
			{name: "Claude-to-Codex", from: "claude", fromProfile: "work", to: "codex", toProfile: "backup"},
			{name: "Codex-to-Codex", from: "codex", fromProfile: "primary", to: "codex", toProfile: "backup"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				source := transitionplan.Identity{ProjectID: "Commandem", Provider: tc.from, Account: tc.fromProfile,
					Workspace: workspace, Session: transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: "matrix:source", NativeSessionID: "source-native"}}
				destination := transitionplan.Identity{ProjectID: "Commandem", Provider: tc.to, Account: tc.toProfile,
					Workspace: workspace, Session: transitionplan.SessionIdentity{Kind: "fresh"}}
				request := baseRequest()
				request.RelayID, request.Source, request.Destination = "relay:"+tc.name, source, destination
				request.ContextPolicy = PolicyReviewedMatrix
				bridge := reviewedBridgeFixture(t, source, destination)
				request.Bridge = &bridge

				planned := Resolve(request)
				if planned.Route.Status != "ready" || planned.Route.ContextState != StateReviewed || planned.Bridge == nil || planned.Bridge.Payload == "" {
					t.Fatalf("planned route = %+v bridge=%+v", planned.Route, planned.Bridge)
				}
				sealed := SealDelivery(planned.Route, *planned.Bridge, DeliveryAcceptance{
					SchemaVersion: SchemaVersion, RelayID: request.RelayID, TransitionID: planned.Route.TransitionID,
					PayloadRevision: planned.Route.PayloadRevision, RunID: "run:" + tc.name,
					DestinationSessionID: "fresh-destination", TurnSequence: 2,
					WrittenAt:  time.Date(2026, 9, 29, 9, 0, 0, 0, time.UTC),
					AcceptedAt: time.Date(2026, 9, 29, 9, 0, 1, 0, time.UTC), Accepted: true,
				})
				if sealed.Error != nil || sealed.Route.ContextState != StateDelivered || sealed.Manifest == nil ||
					sealed.Route.Destination.Provider != tc.to || sealed.Route.Destination.Account != tc.toProfile ||
					sealed.Route.DestinationSessionID == source.Session.NativeSessionID {
					t.Fatalf("sealed route = %+v error=%+v", sealed.Route, sealed.Error)
				}
			})
		}
	})

	t.Run("refusals preserve review boundary", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*BridgeEvidence)
			reason string
		}{
			{name: "privacy refusal", reason: "bridge_privacy_blocked", mutate: func(bridge *BridgeEvidence) {
				for id, proof := range bridge.Current.PrivacyProofs {
					proof.Decision = "block"
					bridge.Current.PrivacyProofs[id] = proof
				}
			}},
			{name: "stale source", reason: "bridge_evidence_changed", mutate: func(bridge *BridgeEvidence) {
				for id, candidate := range bridge.Current.Candidates {
					candidate.Revision = "sha256:changed-after-review"
					bridge.Current.Candidates[id] = candidate
				}
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				request := baseRequest()
				request.ContextPolicy = PolicyReviewedMatrix
				bridge := reviewedBridgeFixture(t, request.Source, request.Destination)
				tc.mutate(&bridge)
				request.Bridge = &bridge
				result := Resolve(request)
				if result.Route.Status != "needs_review" || result.Route.ContextState != StateAwaitingReview ||
					result.Route.ContextReason != tc.reason || result.Bridge == nil || result.Bridge.Payload != "" ||
					result.Route.ManifestID != "" || result.Route.DestinationSessionID != "" {
					t.Fatalf("refusal route = %+v bridge=%+v", result.Route, result.Bridge)
				}
			})
		}
	})

	t.Run("relaunch joins only sealed evidence", func(t *testing.T) {
		base := filepath.Join(t.TempDir(), "deliveries")
		sealed := sealedDeliveryFixture(t)
		written, err := writeDeliveryAt(base, sealed)
		if err != nil {
			t.Fatal(err)
		}
		reloaded, err := readDeliveryAt(base, sealed.Route.RelayID)
		if err != nil || !sameDeliveryRecord(written, reloaded) || reloaded.Route.ContextState != StateDelivered {
			t.Fatalf("relaunch delivery = %+v err=%v", reloaded, err)
		}
		prospective := sealed
		prospective.Route.ContextState, prospective.Route.ManifestID, prospective.Manifest = StateDeliveryUncertain, "", nil
		if _, err := writeDeliveryAt(filepath.Join(t.TempDir(), "uncertain"), prospective); err == nil {
			t.Fatal("delivery uncertainty was persisted as provider acceptance")
		}
	})

	t.Run("fresh reviewed reverse route", func(t *testing.T) {
		forward := deliveredHandbackFixture(t)
		source := forward.Route.Destination
		source.Session = transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: "matrix:fallback", NativeSessionID: forward.Route.DestinationSessionID}
		offer, err := NewHandbackOffer(forward, forward.Manifest.RunID, source, "sha256:fallback-full", "sha256:fallback-unseen", 3,
			limitpolicy.HandbackDecision{State: "offer", Identity: relayIdentity(forward.Route.Source), SignalRevision: "sha256:post-reset",
				Window: forward.Route.QuotaWindow, ObservedAt: time.Date(2026, 9, 29, 5, 1, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		reverseRequest := Request{SchemaVersion: SchemaVersion, RelayID: offer.RelayID, Trigger: "quota_exhausted", Declared: true,
			QuotaWindow: offer.QuotaWindow, ResetAt: offer.ResetAt.Format(time.RFC3339), LimitRuleRevision: forward.Route.LimitRuleRevision,
			Source: offer.Source, Destination: offer.Destination, ContextPolicy: PolicyReviewedMatrix, Unfinished: true}
		reverseBridge := reviewedBridgeFixture(t, offer.Source, offer.Destination)
		reverseRequest.Bridge = &reverseBridge
		reverse := Resolve(reverseRequest)
		if reverse.Route.Status != "ready" || reverse.Bridge == nil {
			t.Fatalf("reverse review = %+v", reverse)
		}
		sealed := SealDelivery(reverse.Route, *reverse.Bridge, DeliveryAcceptance{SchemaVersion: SchemaVersion,
			RelayID: offer.RelayID, TransitionID: reverse.Route.TransitionID, PayloadRevision: reverse.Route.PayloadRevision,
			RunID: offer.RunID, DestinationSessionID: "fresh-original-session", TurnSequence: 6,
			WrittenAt: time.Date(2026, 9, 29, 5, 2, 0, 0, time.UTC), AcceptedAt: time.Date(2026, 9, 29, 5, 2, 1, 0, time.UTC), Accepted: true})
		if sealed.Error != nil || sealed.Manifest == nil || sealed.Route.ContextState != StateDelivered ||
			sealed.Route.DestinationSessionID == forward.Route.Source.Session.NativeSessionID ||
			sealed.Route.ManifestID == forward.ManifestID || sealed.Route.Source.Session.NativeSessionID != forward.Route.DestinationSessionID {
			t.Fatalf("reverse delivery = %+v error=%+v", sealed.Route, sealed.Error)
		}
	})
}
