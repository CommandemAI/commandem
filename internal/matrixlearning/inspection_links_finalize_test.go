package matrixlearning

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func qualifiedInspectionLinkState() Inspection {
	return Inspection{State: "available", Complete: true, SnapshotConsistency: "cooperating_lock",
		PreparedEnvelopes: 1, ReviewedEnvelopes: 1, DeliveredEnvelopes: 1,
		LinkIntegrity: InspectionLinks{State: "evaluated",
			Reviewed:  &InspectionReviewLinkCounts{Consistent: 999},
			Delivered: &InspectionDeliveryLinkCounts{Consistent: 999}}}
}

func assertInspectionLinksOmitted(t *testing.T, got InspectionLinks, reason string) {
	t.Helper()
	if got.State != "not_evaluated" || got.Reason != reason || got.Reviewed != nil || got.Delivered != nil {
		t.Fatalf("unqualified snapshot retained relationship counts: %+v", got)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"reviewed", "delivered"} {
		if _, present := decoded[key]; present {
			t.Fatalf("not-evaluated %s was serialized rather than omitted", key)
		}
	}
}

func TestInspectionLinksFinalizeRefusesSyntheticCleanupAndSnapshotStates(t *testing.T) {
	// These are synthetic final states for the last publication gate. They do
	// not inject or certify real filesystem Close or unlock failures.
	for _, name := range []string{"close_failure", "unlock_failure", "unavailable", "uncoordinated", "projection_missing", "invalid_projection"} {
		t.Run(name, func(t *testing.T) {
			p, r, d := inspectionLinkFixture(t)
			events := []Event{p, r, d}
			out := qualifiedInspectionLinkState()
			reason := "snapshot_incomplete"
			switch name {
			case "close_failure":
				out.State, out.Complete, out.Reason = "incomplete", false, "close_unavailable"
			case "unlock_failure":
				out.State, out.Complete, out.Reason = "incomplete", false, "unlock_unavailable"
			case "unavailable":
				out.State, reason = "absent", "snapshot_unavailable"
			case "uncoordinated":
				out.SnapshotConsistency, reason = "best_effort", "snapshot_not_coordinated"
			case "projection_missing":
				events, reason = events[:2], "projection_incomplete"
			case "invalid_projection":
				events, reason = []Event{p, p, d}, "invalid_projection"
			}
			before := out
			finalizeInspectionLinks(context.Background(), &out, events)
			assertInspectionLinksOmitted(t, out.LinkIntegrity, reason)
			before.LinkIntegrity = out.LinkIntegrity
			if !reflect.DeepEqual(before, out) {
				t.Fatal("link finalization rewrote existing inspection state or counts")
			}
		})
	}
}

type inspectionLinksLateCancellation struct {
	context.Context
	cancel context.CancelFunc
	polls  int
}

func (c *inspectionLinksLateCancellation) Err() error {
	c.polls++
	if c.polls == 2 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestInspectionLinksFinalizeContextAdmissionAndLateCancellation(t *testing.T) {
	for _, name := range []string{"nil", "already_canceled", "after_classification"} {
		t.Run(name, func(t *testing.T) {
			p, r, d := inspectionLinkFixture(t)
			out := qualifiedInspectionLinkState()
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			var ctx context.Context = base
			reason := "context_canceled"
			var late *inspectionLinksLateCancellation
			switch name {
			case "nil":
				ctx, reason = nil, "context_unavailable"
			case "already_canceled":
				cancel()
			case "after_classification":
				late = &inspectionLinksLateCancellation{Context: base, cancel: cancel}
				ctx = late
			}
			finalizeInspectionLinks(ctx, &out, []Event{p, r, d})
			assertInspectionLinksOmitted(t, out.LinkIntegrity, reason)
			if late != nil && (late.polls != 2 || base.Err() != context.Canceled) {
				t.Fatal("late cancellation condition was not delivered at the second finalization checkpoint")
			}
		})
	}
}

func TestInspectionLinksFinalizeQualifiedEmptyAndDetachedQualityCounters(t *testing.T) {
	t.Run("qualified_empty", func(t *testing.T) {
		out := Inspection{State: "available", Complete: true, SnapshotConsistency: "cooperating_lock"}
		finalizeInspectionLinks(context.Background(), &out, nil)
		if out.LinkIntegrity.State != "evaluated" || out.LinkIntegrity.Reason != "" || out.LinkIntegrity.Reviewed == nil || out.LinkIntegrity.Delivered == nil ||
			*out.LinkIntegrity.Reviewed != (InspectionReviewLinkCounts{}) || *out.LinkIntegrity.Delivered != (InspectionDeliveryLinkCounts{}) {
			t.Fatalf("qualified empty snapshot was confused with not evaluated: %+v", out.LinkIntegrity)
		}
	})
	t.Run("envelope_quality_is_separate", func(t *testing.T) {
		p, r, d := inspectionLinkFixture(t)
		out := qualifiedInspectionLinkState()
		out.InvalidEntries, out.UnsafeEntries, out.PendingEntries = 2, 3, 4
		finalizeInspectionLinks(context.Background(), &out, []Event{p, r, d})
		if out.LinkIntegrity.State != "evaluated" || out.LinkIntegrity.Reviewed == nil || out.LinkIntegrity.Delivered == nil ||
			out.LinkIntegrity.Reviewed.Consistent != 1 || out.LinkIntegrity.Delivered.Consistent != 1 || out.InvalidEntries != 2 || out.UnsafeEntries != 3 || out.PendingEntries != 4 {
			t.Fatalf("link counts erased or substituted a health verdict for existing quality counters: %+v", out)
		}
	})
}
