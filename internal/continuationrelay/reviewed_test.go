package continuationrelay

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReviewedRelayStoreIsPrivateReplaceableAndSingleUse(t *testing.T) {
	base := filepath.Join(t.TempDir(), "reviews")
	record := reviewedRelayFixture(t)
	written, err := writeReviewedRelayAt(base, record)
	if err != nil {
		t.Fatal(err)
	}
	if written.ReviewRevision == "" || written.Status != ReviewedRelayArmed {
		t.Fatalf("written = %+v", written)
	}
	if mode := mustMode(t, base); mode.Perm() != 0o700 {
		t.Fatalf("directory mode = %o", mode.Perm())
	}
	path := reviewedRelayPath(base, record.RunID)
	if mode := mustMode(t, path); mode.Perm() != 0o600 {
		t.Fatalf("file mode = %o", mode.Perm())
	}
	read, err := readReviewedRelayAt(base, record.RunID)
	if err != nil || read.ReviewRevision != written.ReviewRevision || read.Reviewed.Payload != record.Reviewed.Payload {
		t.Fatalf("read = %+v err=%v", read, err)
	}

	// An explicit second review may replace an armed review for the same run.
	replacement := reviewedRelayFixture(t)
	replacement.ArmedAt = record.ArmedAt.Add(time.Second)
	replaced, err := writeReviewedRelayAt(base, replacement)
	if err != nil || replaced.ReviewRevision == written.ReviewRevision {
		t.Fatalf("replacement = %+v err=%v", replaced, err)
	}
	if _, err := markReviewedRelayDeliveredAt(base, record.RunID, "relay-old", written.ReviewRevision); err == nil {
		t.Fatal("review replaced after preparation was marked delivered")
	}
	delivered, err := markReviewedRelayDeliveredAt(base, record.RunID, "relay-1", replaced.ReviewRevision)
	if err != nil || delivered.Status != ReviewedRelayDelivered || delivered.DeliveredRelayID != "relay-1" {
		t.Fatalf("delivered = %+v err=%v", delivered, err)
	}
	if _, err := markReviewedRelayDeliveredAt(base, record.RunID, "relay-1", replaced.ReviewRevision); err != nil {
		t.Fatalf("idempotent mark: %v", err)
	}
	if _, err := markReviewedRelayDeliveredAt(base, record.RunID, "relay-2", replaced.ReviewRevision); err == nil {
		t.Fatal("different relay reused one reviewed authorization")
	}
	if _, err := writeReviewedRelayAt(base, reviewedRelayFixture(t)); err == nil {
		t.Fatal("delivered review was replaced")
	}
}

func TestReviewedRelayStoreRefusesTampering(t *testing.T) {
	base := filepath.Join(t.TempDir(), "reviews")
	record, err := writeReviewedRelayAt(base, reviewedRelayFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	path := reviewedRelayPath(base, record.RunID)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range data {
		if data[i] == 'r' {
			data[i] = 'x'
			break
		}
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readReviewedRelayAt(base, record.RunID); err == nil {
		t.Fatal("tampered review was accepted")
	}
}

func reviewedRelayFixture(t *testing.T) ReviewedRelay {
	t.Helper()
	request := baseRequest()
	request.ContextPolicy = PolicyReviewedMatrix
	bridge := reviewedBridgeFixture(t, request.Source, request.Destination)
	request.Bridge = &bridge
	resolution := Resolve(request)
	if resolution.Route.Status != "ready" || resolution.Bridge == nil {
		t.Fatalf("fixture resolution = %+v", resolution)
	}
	return ReviewedRelay{SchemaVersion: SchemaVersion, RunID: "run-1", LimitRuleRevision: request.LimitRuleRevision,
		SourceSignalRevision: "source-signal", DestinationSignalRevision: "destination-signal",
		Evidence: *request.Bridge, Reviewed: *resolution.Bridge, Status: ReviewedRelayArmed,
		ArmedAt: time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)}
}

func mustMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode()
}
