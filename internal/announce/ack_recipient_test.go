package announce

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

func TestRecordActedRequiresExactDelivery(t *testing.T) {
	now := stageAckFixture(t, "ack-identity")
	const recipient = "codex@11111111-1111-4111-8111-111111111111"
	const other = "codex@22222222-2222-4222-8222-222222222222"

	for _, tc := range []struct {
		name string
		id   string
		to   string
		from string
		want bool
	}{
		{name: "stored only", id: "ack-identity", from: recipient},
		{name: "other lane", id: "ack-other", to: recipient, from: other},
		{name: "provider route", id: "ack-provider", to: "codex", from: recipient},
		{name: "exact lane", id: "ack-recipient", to: recipient, from: recipient, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.to != "" {
				err := WriteReceipt(Receipt{
					SchemaVersion: ReceiptSchemaVersion, ID: tc.id, Project: "Fixture",
					Outcome: OutcomeDelivered, Reason: ReasonLiveLaneAccepted, StagedAt: now,
					ResolvedAt: now.Add(time.Second), To: tc.to, MatchingLanes: 1,
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			_, created, err := RecordActed(tc.id, "fixture evidence", tc.from, now.Add(2*time.Second))
			if (err == nil && created) != tc.want {
				t.Fatalf("created = %v, err = %v, want accepted = %v", created, err, tc.want)
			}
			got, err := LookupReceipt(tc.id, now.Add(3*time.Second))
			if err != nil || (got.Lifecycle == ReceiptActed) != tc.want {
				t.Fatalf("receipt = %+v, err = %v, want acted = %v", got, err, tc.want)
			}
		})
	}
}

func TestRecordActedUsesNamedDeliveryRecipient(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	note := stageFixture(t, "ack-named")
	resolved := namedNow().Add(time.Minute)
	note.Outcome = OutcomeDelivered
	note.Message = ""
	note.Options = nil
	note.ResolvedAt = &resolved
	const recipient = "codex@11111111-1111-4111-8111-111111111111"
	const wrong = "codex@22222222-2222-4222-8222-222222222222"
	note.RecipientAddress = recipient
	putNamedJSON(t, filepath.Join(NamedDir(), note.ID+".json"), note)

	if _, _, err := RecordActed(note.ID, "fixture evidence", wrong, resolved); err == nil {
		t.Fatal("a different lane acknowledged the named note")
	}
	if _, created, err := RecordActed(note.ID, "fixture evidence", recipient, resolved); err != nil || !created {
		t.Fatalf("stored recipient could not acknowledge: created=%v err=%v", created, err)
	}
}

func TestRecordActedDoesNotWriteWhileAnotherAckHoldsLock(t *testing.T) {
	const id = "ack-locked"
	now := stageAckFixture(t, id)
	const recipient = "codex@11111111-1111-4111-8111-111111111111"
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
	unlock, err := store.Lock(ackPath(id))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, _, err := RecordActed(id, "fixture evidence", recipient, now); err == nil {
		t.Fatal("wrote the ack while another writer held the lock")
	}
}
