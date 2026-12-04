package announce

import (
	"errors"
	"os"
	"testing"
	"time"
)

func stageAckFixture(t *testing.T, id string) time.Time {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	now := time.Now().UTC()
	if err := Write(Record{ID: id, Project: "Fixture", CreatedAt: now, Message: "fixture"}); err != nil {
		t.Fatal(err)
	}
	return now
}

func TestUnackedNoteIsNotActed(t *testing.T) {
	now := stageAckFixture(t, "ack-none")
	v, err := LookupReceipt("ack-none", now.Add(time.Second))
	if err != nil || v.Lifecycle == ReceiptActed || v.ActedAt != nil {
		t.Fatalf("a note nobody acked reads as acted: %+v, %v", v, err)
	}
}

func TestRecordActedMarksActedWithEvidence(t *testing.T) {
	now := stageAckFixture(t, "ack-ok")
	const recipient = "codex@11111111-1111-4111-8111-111111111111"
	if err := WriteReceipt(Receipt{
		SchemaVersion: ReceiptSchemaVersion, ID: "ack-ok", Project: "Fixture",
		Outcome: OutcomeDelivered, Reason: ReasonLiveLaneAccepted, StagedAt: now,
		ResolvedAt: now, To: recipient, MatchingLanes: 1,
	}); err != nil {
		t.Fatal(err)
	}
	ack, created, err := RecordActed("ack-ok", "git push exit 0", recipient, now.Add(time.Second))
	if err != nil || !created || ack.Evidence != "git push exit 0" {
		t.Fatalf("ack: %+v created=%v err=%v", ack, created, err)
	}
	v, err := LookupReceipt("ack-ok", now.Add(2*time.Second))
	if err != nil || v.Lifecycle != ReceiptActed || v.ActedAt == nil || v.ActedEvidence != "git push exit 0" {
		t.Fatalf("lookup after ack: %+v, %v", v, err)
	}
	again, created, err := RecordActed("ack-ok", "different", recipient, now.Add(3*time.Second))
	if err != nil || created || again.Evidence != "git push exit 0" {
		t.Fatalf("first ack must win: %+v created=%v err=%v", again, created, err)
	}
}

func TestRecordActedRefusals(t *testing.T) {
	now := stageAckFixture(t, "ack-ref")
	if _, _, err := RecordActed("ack-ref", "  ", "", now); !errors.Is(err, ErrAckNeedsEvidence) {
		t.Fatalf("blank evidence: %v", err)
	}
	if _, _, err := RecordActed("ack-ref", string(make([]byte, MaxAckEvidenceBytes+1)), "", now); err == nil {
		t.Fatal("oversize evidence accepted")
	}
	if _, _, err := RecordActed("no-such-note", "x", "", now); !errors.Is(err, ErrReceiptNotFound) {
		t.Fatalf("unknown note: %v", err)
	}
	if _, err := os.Stat(AckDir()); err == nil {
		t.Fatal("a refused ack wrote state")
	}
}

// Mission m-004f079c Stage 5: a note that was DELIVERED to a live lane but never
// acknowledged reads as delivered, never acted, at any later observation time;
// the receiver's explicit ack is the only way to `acted` (known-good control).
func TestDeliveredButUnackedNoteNeverShowsActed(t *testing.T) {
	now := stageAckFixture(t, "ack-delivered-only")
	const recipient = "codex@22222222-2222-4222-8222-222222222222"
	if err := WriteReceipt(Receipt{
		SchemaVersion: ReceiptSchemaVersion, ID: "ack-delivered-only", Project: "Fixture",
		Outcome: OutcomeDelivered, Reason: ReasonLiveLaneAccepted, StagedAt: now,
		ResolvedAt: now, To: recipient, MatchingLanes: 1,
	}); err != nil {
		t.Fatal(err)
	}
	for _, later := range []time.Duration{time.Second, time.Hour} {
		v, err := LookupReceipt("ack-delivered-only", now.Add(later))
		if err != nil {
			t.Fatal(err)
		}
		if v.Lifecycle == ReceiptActed || v.ActedAt != nil || v.ActedEvidence != "" || v.CoordinationState == "acked" {
			t.Fatalf("a delivered, unacked note reads as acted after %s: %+v", later, v)
		}
	}
	if _, created, err := RecordActed("ack-delivered-only", "pushed, exit 0", recipient, now.Add(2*time.Second)); err != nil || !created {
		t.Fatalf("the receiver's ack must be accepted: created=%v err=%v", created, err)
	}
	if v, err := LookupReceipt("ack-delivered-only", now.Add(3*time.Second)); err != nil || v.Lifecycle != ReceiptActed {
		t.Fatalf("after the receiver's ack the note must read as acted: %+v, %v", v, err)
	}
}
