package announce

import (
	"testing"
	"time"
)

func TestDeliveryProjectionAllowsAckObservedBeforeWriteReturn(t *testing.T) {
	for _, fast := range []bool{false, true} {
		name := "write_return_first"
		if fast {
			name = "ack_first"
		}
		t.Run(name, func(t *testing.T) {
			now := time.Unix(1000, 0).UTC()
			generation := int64(7)
			stages := []DeliveryStage{{Stage: "lane_selected", At: now}, {Stage: "write_started", At: now.Add(time.Second)}}
			first, second := "bytes_written", "provider_acknowledged"
			if fast {
				first, second = second, first
			}
			stages = append(stages, DeliveryStage{Stage: first, At: now.Add(2 * time.Second)}, DeliveryStage{Stage: second, At: now.Add(3 * time.Second)})
			trace := deliveryTrace{SchemaVersion: 1, ID: "ordered-note", SelectedAt: now, ConfirmationDeadline: now.Add(30 * time.Second), Receivers: []deliveryReceiver{{Lane: "codex@11111111-1111-4111-8111-111111111111", BubbleID: "22222222-2222-4222-8222-222222222222", Generation: &generation, Acknowledgement: "codex_steer", Stages: stages}}}
			if !validDeliveryTrace(&trace, now.Add(4*time.Second)) {
				t.Fatal("actual ACK may precede the writer observing syscall return; both must be retained")
			}
			row := projectDeliveryStatus(trace, Receipt{}, now.Add(4*time.Second))
			if row.Status != "provider_acknowledged" {
				t.Fatalf("both actual stages must confirm: %q", row.Status)
			}
		})
	}
}

func TestDeliveryDeadlineDistinguishesUnsupportedFromMissingAck(t *testing.T) {
	now := time.Unix(1000, 0).UTC()
	generation := int64(7)
	for _, ack := range []string{"codex_steer", "unavailable"} {
		t.Run(ack, func(t *testing.T) {
			trace := deliveryTrace{SchemaVersion: 1, ID: "deadline-note", SelectedAt: now, ConfirmationDeadline: now.Add(30 * time.Second), Receivers: []deliveryReceiver{{Lane: "codex@11111111-1111-4111-8111-111111111111", BubbleID: "22222222-2222-4222-8222-222222222222", Generation: &generation, Acknowledgement: ack, Stages: []DeliveryStage{{Stage: "lane_selected", At: now}, {Stage: "write_started", At: now}, {Stage: "bytes_written", At: now}, {Stage: "retired", At: now.Add(30 * time.Second), Reason: "confirmation_deadline"}}}}}
			if !validDeliveryTrace(&trace, now.Add(31*time.Second)) {
				t.Fatal("bounded observation retirement must remain readable")
			}
			row := projectDeliveryStatus(trace, Receipt{}, now.Add(31*time.Second))
			want := "not_confirmed"
			if ack == "unavailable" {
				want = "acknowledgement_unavailable"
			}
			if row.Status != want {
				t.Fatalf("got %q want %q", row.Status, want)
			}
		})
	}
}

func TestDeliveryProjectionDoesNotInferConfirmationTimeoutFromMissingObservation(t *testing.T) {
	now := time.Unix(1000, 0).UTC()
	generation := int64(7)
	for _, kind := range []string{"unobserved_deadline", "observer_failed", "routing_unobserved"} {
		t.Run(kind, func(t *testing.T) {
			stages := []DeliveryStage{{Stage: "lane_selected", At: now}, {Stage: "write_started", At: now}, {Stage: "bytes_written", At: now}}
			want := "observation_incomplete"
			if kind != "unobserved_deadline" {
				stages = append(stages, DeliveryStage{Stage: "retired", At: now.Add(30 * time.Second), Reason: kind})
			}
			if kind == "routing_unobserved" {
				stages = stages[:1]
				stages = append(stages, DeliveryStage{Stage: "retired", At: now.Add(time.Second), Reason: kind})
				want = "routing_unobserved"
			}
			trace := deliveryTrace{SchemaVersion: 1, ID: "coverage-note", SelectedAt: now, ConfirmationDeadline: now.Add(30 * time.Second), Receivers: []deliveryReceiver{{Lane: "codex@11111111-1111-4111-8111-111111111111", BubbleID: "22222222-2222-4222-8222-222222222222", Generation: &generation, Acknowledgement: "codex_steer", Stages: stages}}}
			if !validDeliveryTrace(&trace, now.Add(31*time.Second)) {
				t.Fatal("named coverage gap must remain readable")
			}
			row := projectDeliveryStatus(trace, Receipt{}, now.Add(31*time.Second))
			if row.Status != want {
				t.Fatalf("got %q want %q", row.Status, want)
			}
			if kind == "routing_unobserved" && row.Receivers[0].LastStage != "lane_selected" {
				t.Fatalf("last exact barrier was lane selection, got %q", row.Receivers[0].LastStage)
			}
		})
	}
}
