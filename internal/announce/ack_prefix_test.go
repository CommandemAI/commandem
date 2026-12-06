package announce

import (
	"errors"
	"testing"
	"time"
)

// A relayed note names its receipt by the numeric part only ("relay
// 1796537247"), while stored ids carry a suffix ("1796537247-ab12cd34ef56").
// On 2026-12-06 `announce --ack 1796537247` answered "receipt not found" for a
// minutes-old relay, so an owner decision could not be acked. A unique
// numeric prefix now resolves to the full id; an ambiguous one is refused.
func TestRecordActedResolvesAUniqueNumericPrefix(t *testing.T) {
	now := stageAckFixture(t, "1796537247-ab12cd34ef56")
	const recipient = "codex@11111111-1111-4111-8111-111111111111"
	for _, id := range []string{"1796537247-ab12cd34ef56", "1796599999-aaaaaaaaaaaa", "1796599999-bbbbbbbbbbbb"} {
		if err := WriteReceipt(Receipt{
			SchemaVersion: ReceiptSchemaVersion, ID: id, Project: "Fixture",
			Outcome: OutcomeDelivered, Reason: ReasonLiveLaneAccepted, StagedAt: now,
			ResolvedAt: now.Add(time.Second), To: recipient, MatchingLanes: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, created, err := RecordActed("1796537247", "fixture evidence", recipient, now.Add(2*time.Second)); err != nil || !created {
		t.Fatalf("a unique numeric prefix must ack: created=%v err=%v", created, err)
	}
	got, err := LookupReceipt("1796537247", now.Add(3*time.Second))
	if err != nil || got.ID != "1796537247-ab12cd34ef56" || got.Lifecycle != ReceiptActed {
		t.Fatalf("prefix lookup = %+v, %v; want the full id, acted", got, err)
	}
	if _, _, err := RecordActed("1796599999", "fixture evidence", recipient, now.Add(2*time.Second)); !errors.Is(err, ErrReceiptAmbiguous) {
		t.Fatalf("an ambiguous prefix must be refused, got %v", err)
	}
	if _, err := LookupReceipt("1796500000", now); !errors.Is(err, ErrReceiptNotFound) {
		t.Fatalf("an unknown prefix must stay not found, got %v", err)
	}
}

// A bare numeric id for a note that is still staged (no receipt yet) must
// resolve to it rather than read "not found" (post-landing audit).
func TestLookupReceiptResolvesAStagedNoteByNumericPrefix(t *testing.T) {
	now := stageAckFixture(t, "1796611111-cccccccccccc")
	got, err := LookupReceipt("1796611111", now)
	if err != nil || got.ID != "1796611111-cccccccccccc" {
		t.Fatalf("staged note by prefix = %+v, %v", got, err)
	}
}
