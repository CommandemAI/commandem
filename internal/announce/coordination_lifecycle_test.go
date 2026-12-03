package announce

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCoordinationReceiptKeepsRoutingAndActionEvidenceSeparate(t *testing.T) {
	if _, ok := namedReadFlags(); !ok {
		t.Skip("private delivery trace inspection unavailable on this platform")
	}
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	const lane = "codex@22222222-2222-4222-8222-222222222222"
	const other = "codex@33333333-3333-4333-8333-333333333333"
	staged := time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC)
	resolved := staged.Add(time.Second)
	now := staged.Add(2 * time.Minute)
	receipt := Receipt{
		SchemaVersion: ReceiptSchemaVersion, ID: "coordination-fixture", Project: "Fixture",
		To: lane, StagedAt: staged, ResolvedAt: resolved,
		Outcome: OutcomeDelivered, Reason: ReasonLiveLaneAccepted, MatchingLanes: 1,
	}
	assert := func(want string, old ReceiptLifecycle) {
		t.Helper()
		view, err := LookupReceipt(receipt.ID, now)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		var wire struct {
			CoordinationState string           `json:"coordination_state"`
			Lifecycle         ReceiptLifecycle `json:"lifecycle"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if wire.CoordinationState != want || wire.Lifecycle != old {
			t.Fatalf("state = %q, legacy lifecycle = %q; want %q, %q", wire.CoordinationState, wire.Lifecycle, want, old)
		}
	}
	write := func(path string, value any) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Write(Record{ID: receipt.ID, Project: receipt.Project, To: lane,
		CreatedAt: staged, Message: "offline fixture"}); err != nil {
		t.Fatal(err)
	}
	assert("stored", ReceiptStaged)
	if err := WriteReceipt(receipt); err != nil {
		t.Fatal(err)
	}
	assert("stored", ReceiptDelivered)

	tracePath := filepath.Join(root, "announce_delivery", receipt.ID+".json")
	writeTrace := func(destination string, selected time.Time, bound bool) {
		var generation *int64
		var bubble string
		if bound {
			value := int64(4)
			generation, bubble = &value, "44444444-4444-4444-8444-444444444444"
		}
		write(tracePath, deliveryTrace{
			SchemaVersion: 1, ID: receipt.ID, SelectedAt: selected,
			ConfirmationDeadline: selected.Add(deliveryAckWindow),
			Receivers: []deliveryReceiver{{
				Lane: destination, BubbleID: bubble, Generation: generation, Acknowledgement: deliveryAckUnavailable,
				Stages: []DeliveryStage{
					{Stage: deliveryLaneSelected, At: selected},
					{Stage: deliveryWriteStarted, At: selected},
					{Stage: deliveryBytesWritten, At: selected.Add(time.Second)},
				},
			}},
		})
	}
	writeTrace(other, resolved, true)
	assert("stored", ReceiptDelivered)
	writeTrace(lane, staged.Add(-time.Second), true)
	assert("stored", ReceiptDelivered)
	writeTrace(lane, resolved.Add(time.Second), true)
	assert("stored", ReceiptDelivered)
	writeTrace(lane, resolved, false)
	assert("stored", ReceiptDelivered)
	writeTrace(lane, resolved, true)
	assert("delivered", ReceiptDelivered)

	write(ackPath(receipt.ID), Ack{SchemaVersion: AckSchemaVersion, ID: receipt.ID,
		ActedAt: now, Evidence: "offline mismatch", From: other})
	assert("delivered", ReceiptActed)
	if err := os.Remove(ackPath(receipt.ID)); err != nil {
		t.Fatal(err)
	}
	if _, created, err := RecordActed(receipt.ID, "offline action", lane, now); err != nil || !created {
		t.Fatalf("record exact recipient action: created=%t, err=%v", created, err)
	}
	assert("acked", ReceiptActed)
}
