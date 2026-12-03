package announce

import (
	"bytes"
	"os"
	"testing"
	"time"
)

func TestRecordActedPreservesUnreadableExistingAcknowledgment(t *testing.T) {
	const id = "ack-preserve"
	const recipient = "codex@11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"newer schema", `{"schema_version":2,"id":"ack-preserve","acted_at":"2026-12-03T12:00:01Z","evidence":"prior","future_field":true}`},
		{"wrong ID", `{"schema_version":1,"id":"other-note","acted_at":"2026-12-03T12:00:01Z","evidence":"prior"}`},
		{"malformed", `{"schema_version":1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := stageAckFixture(t, id)
			if err := WriteReceipt(Receipt{
				SchemaVersion: ReceiptSchemaVersion, ID: id, Project: "Fixture",
				Outcome: OutcomeDelivered, Reason: ReasonLiveLaneAccepted, StagedAt: now,
				ResolvedAt: now, To: recipient, MatchingLanes: 1,
			}); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(AckDir(), 0o700); err != nil {
				t.Fatal(err)
			}
			old := []byte(tc.raw)
			if err := os.WriteFile(ackPath(id), old, 0o600); err != nil {
				t.Fatal(err)
			}
			_, created, err := RecordActed(id, "new evidence", recipient, now.Add(time.Second))
			if err == nil || created {
				t.Errorf("expected refusal preserving prior acknowledgment, created=%v err=%v", created, err)
			}
			got, err := os.ReadFile(ackPath(id))
			if err != nil || !bytes.Equal(got, old) {
				t.Fatalf("prior acknowledgment changed, read err=%v", err)
			}
			view, err := LookupReceipt(id, now.Add(2*time.Second))
			if err != nil || view.Lifecycle != ReceiptDelivered || view.ActedAt != nil {
				t.Fatalf("invalid acknowledgment changed receipt projection: %+v, %v", view, err)
			}
		})
	}
}
