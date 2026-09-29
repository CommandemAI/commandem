package transitionplan

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func bridgeDeliveryFixture(t *testing.T) (Plan, BridgePreview, BridgeReview, CurrentBridgeEvidence, ReviewedBridge, BridgeDeliveryAcceptance) {
	t.Helper()
	plan, preview, _, current := bridgeFixture(t)
	review := BridgeReview{SchemaVersion: BridgeSchemaVersion, TransitionID: plan.TransitionID,
		PlanRevision: plan.PlanRevision, PreviewRevision: preview.PreviewRevision,
		SelectedIDs: []string{"candidate:a"}}
	reviewed := RenderReviewedBridge(plan, preview, review, current)
	if reviewed.Status != "ready" || reviewed.Payload == "" {
		t.Fatalf("reviewed fixture = %+v", reviewed)
	}
	acceptance := BridgeDeliveryAcceptance{SchemaVersion: BridgeSchemaVersion,
		ProjectID: plan.Destination.ProjectID, Provider: plan.Destination.Provider,
		Account: plan.Destination.Account, Model: plan.Destination.RequestedModel,
		Effort: plan.Destination.RequestedEffort, OwnerID: "conversation:destination",
		SessionID: "provider-session:new", TurnID: "turn:local-1", TurnSequence: 1,
		RequestText: "Please continue.\n\n" + reviewed.Payload,
		WrittenAt:   time.Date(2026, 9, 29, 15, 0, 0, 0, time.UTC)}
	return plan, preview, review, current, reviewed, acceptance
}

func TestSealBridgeDeliveryRequiresExactReviewedBytesAndFreshRuntimeIdentity(t *testing.T) {
	plan, preview, review, current, reviewed, acceptance := bridgeDeliveryFixture(t)
	sealed, err := SealBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
	if err != nil {
		t.Fatal(err)
	}
	if sealed.RunID != acceptance.OwnerID || sealed.SessionID != acceptance.SessionID ||
		sealed.TurnID != acceptance.TurnID || sealed.TurnSeq != 1 || sealed.Transition == nil ||
		sealed.Transition.TransitionID != plan.TransitionID {
		t.Fatalf("runtime identity was not bound: %+v", sealed)
	}
	if sealed.RequestBytes != len([]byte(acceptance.RequestText)) || sealed.CapturedAt != acceptance.WrittenAt {
		t.Fatalf("request boundary was not bound: %+v", sealed)
	}
	delivered := 0
	for _, entry := range sealed.Entries {
		if entry.State == "delivered" && entry.Precedence == "matrix" {
			delivered++
		}
	}
	if delivered != 1 {
		t.Fatalf("delivered Matrix entries = %d; manifest=%+v", delivered, sealed)
	}

	for _, tc := range []struct {
		name   string
		mutate func(*BridgeDeliveryAcceptance)
	}{
		{"missing payload", func(a *BridgeDeliveryAcceptance) { a.RequestText = "Please continue." }},
		{"duplicate payload", func(a *BridgeDeliveryAcceptance) { a.RequestText = reviewed.Payload + reviewed.Payload }},
		{"missing session", func(a *BridgeDeliveryAcceptance) { a.SessionID = "" }},
		{"source session reused", func(a *BridgeDeliveryAcceptance) { a.SessionID = plan.Source.Session.NativeSessionID }},
		{"missing turn", func(a *BridgeDeliveryAcceptance) { a.TurnID = "" }},
		{"wrong provider", func(a *BridgeDeliveryAcceptance) { a.Provider = "provider:other" }},
		{"no write time", func(a *BridgeDeliveryAcceptance) { a.WrittenAt = time.Time{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := acceptance
			tc.mutate(&changed)
			if _, err := SealBridgeDelivery(plan, preview, review, current, reviewed, changed); err == nil {
				t.Fatal("accepted unproven delivery")
			}
		})
	}
}

func TestSealBridgeDeliveryRerendersAndRejectsChangedEvidence(t *testing.T) {
	plan, preview, review, current, reviewed, acceptance := bridgeDeliveryFixture(t)
	changed := current
	changed.Candidates = cloneCandidateMap(current.Candidates)
	candidate := changed.Candidates["candidate:a"]
	candidate.Revision = "sha256:changed"
	changed.Candidates["candidate:a"] = candidate
	if _, err := SealBridgeDelivery(plan, preview, review, changed, reviewed, acceptance); err == nil {
		t.Fatal("accepted changed current evidence")
	}

	tampered := reviewed
	tampered.Payload = strings.Replace(reviewed.Payload, "visible user text", "replacement", 1)
	if _, err := SealBridgeDelivery(plan, preview, review, current, tampered, acceptance); err == nil {
		t.Fatal("accepted caller-replaced reviewed payload")
	}
}

func TestWriteBridgeDeliveryIsAtomicAndIdempotent(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	plan, preview, review, current, reviewed, acceptance := bridgeDeliveryFixture(t)
	acceptance.TurnSequence = 0 // the app delegates allocation to the atomic writer

	type result struct {
		manifestID string
		turn       int
		duplicate  bool
		err        error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			m, id, duplicate, err := WriteBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
			results <- result{id, m.TurnSeq, duplicate, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	seen := map[string]bool{}
	duplicates := 0
	for got := range results {
		if got.err != nil {
			t.Fatal(got.err)
		}
		seen[got.manifestID] = true
		if got.turn != 1 {
			t.Fatalf("turn = %d, want 1", got.turn)
		}
		if got.duplicate {
			duplicates++
		}
	}
	if len(seen) != 1 || duplicates != 1 {
		t.Fatalf("ids=%v duplicates=%d; retry created more than one delivery", seen, duplicates)
	}

	changed := acceptance
	changed.TurnID = "turn:other"
	if _, _, _, err := WriteBridgeDelivery(plan, preview, review, current, reviewed, changed); err == nil {
		t.Fatal("same transition was delivered a second time on another turn")
	}
	changed = acceptance
	changed.RequestText = strings.Replace(acceptance.RequestText, "Please continue.", "Please diverge!!", 1)
	if len(changed.RequestText) != len(acceptance.RequestText) {
		t.Fatal("same-length retry fixture changed byte count")
	}
	if _, _, _, err := WriteBridgeDelivery(plan, preview, review, current, reviewed, changed); err == nil {
		t.Fatal("changed same-length request was mistaken for an identical retry")
	}
}
