package continuationrelay

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sealedDeliveryFixture(t *testing.T) DeliveryResolution {
	t.Helper()
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	bridge := reviewedBridgeFixture(t, request.Source, request.Destination)
	request.Bridge = &bridge
	planned := Resolve(request)
	return SealDelivery(planned.Route, *planned.Bridge, DeliveryAcceptance{
		SchemaVersion: SchemaVersion, RelayID: planned.Route.RelayID,
		TransitionID: planned.Route.TransitionID, PayloadRevision: planned.Route.PayloadRevision,
		RunID: "run:fallback", DestinationSessionID: "codex-session-2", TurnSequence: 3,
		WrittenAt:  time.Date(2026, 9, 29, 2, 59, 59, 0, time.UTC),
		AcceptedAt: time.Date(2026, 9, 29, 3, 0, 0, 0, time.UTC), Accepted: true,
	})
}

func TestDeliveryStoreRoundTripsAtomicallyAndIdempotently(t *testing.T) {
	base := filepath.Join(t.TempDir(), "relay-deliveries")
	sealed := sealedDeliveryFixture(t)
	first, err := writeDeliveryAt(base, sealed)
	if err != nil {
		t.Fatal(err)
	}
	second, err := writeDeliveryAt(base, sealed)
	if err != nil || !sameDeliveryRecord(first, second) {
		t.Fatalf("idempotent write = %+v err=%v", second, err)
	}
	got, err := readDeliveryAt(base, sealed.Route.RelayID)
	if err != nil || !sameDeliveryRecord(first, got) || got.Manifest.Entries[0].State != "delivered" {
		t.Fatalf("reloaded delivery = %+v err=%v", got, err)
	}
	dirInfo, _ := os.Stat(base)
	fileInfo, _ := os.Stat(deliveryPath(base, sealed.Route.RelayID))
	if dirInfo == nil || dirInfo.Mode().Perm() != 0o700 || fileInfo == nil || fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("private delivery permissions dir=%v file=%v", dirInfo, fileInfo)
	}
}

func TestDeliveryStoreRefusesChangedOrCorruptExistingEvidence(t *testing.T) {
	base := filepath.Join(t.TempDir(), "relay-deliveries")
	sealed := sealedDeliveryFixture(t)
	if _, err := writeDeliveryAt(base, sealed); err != nil {
		t.Fatal(err)
	}
	changed := sealed
	manifest := *sealed.Manifest
	manifest.TurnSeq++
	changed.Manifest = &manifest
	if _, err := writeDeliveryAt(base, changed); err == nil {
		t.Fatal("changed delivery overwrote immutable evidence")
	}
	path := deliveryPath(base, sealed.Route.RelayID)
	if err := os.WriteFile(path, []byte("{not-json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := writeDeliveryAt(base, sealed); err == nil {
		t.Fatal("corrupt delivery was silently overwritten")
	}
}
