package matrixlearning

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// This file intentionally uses only pre-feature APIs. Each treatment first
// establishes individually valid envelopes, actual Store.Inspect delivery and
// unchanged filesystem evidence before checking the missing link contract.
func linkBaselinePublish(t *testing.T, s Store, events ...Event) {
	t.Helper()
	inspectionWrite(t, s, ".lock", nil)
	for _, event := range events {
		if err := event.Validate(); err != nil {
			t.Fatalf("INVALID_LINK_FIXTURE: event kind=%s validation=%v", event.Kind, err)
		}
		raw, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		inspectionWrite(t, s, eventFilename(event), raw)
	}
}

func linkBaselineObserve(t *testing.T, s Store, ctx context.Context, state, consistency string, complete bool, prepared, reviewed, delivered int) map[string]any {
	t.Helper()
	before := inspectionSnapshot(t, s.Root)
	got := s.Inspect(ctx)
	if got.State != state || got.SnapshotConsistency != consistency || got.Complete != complete ||
		got.PreparedEnvelopes != prepared || got.ReviewedEnvelopes != reviewed || got.DeliveredEnvelopes != delivered || got.InvalidEntries != 0 || got.UnsafeEntries != 0 {
		t.Fatalf("INVALID_LINK_INSTRUMENT: actual Store.Inspect branch/counts=%+v", got)
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Fatal("LINK_INSPECTION_MUTATED_STORE: names, modes, bytes or modification times changed")
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func linkBaselineCheck(t *testing.T, observed map[string]any, state string, reviewCounts, deliveryCounts map[string]int) {
	t.Helper()
	links, ok := observed["link_integrity"].(map[string]any)
	if !ok {
		t.Fatal("LINK_INTEGRITY_MISSING: actual inspector returned the expected old envelope counts without link_integrity")
	}
	if links["state"] != state {
		t.Fatalf("LINK_INTEGRITY_WRONG_STATE: got=%v want=%s", links, state)
	}
	if state == "not_evaluated" {
		if _, exists := links["reviewed"]; exists {
			t.Fatal("UNEVALUATED_LINK_COUNTS_PRESENT: reviewed must be omitted, not zero")
		}
		if _, exists := links["delivered"]; exists {
			t.Fatal("UNEVALUATED_LINK_COUNTS_PRESENT: delivered must be omitted, not zero")
		}
		return
	}
	for kind, expected := range map[string]map[string]int{"reviewed": reviewCounts, "delivered": deliveryCounts} {
		counts, ok := links[kind].(map[string]any)
		if !ok {
			t.Fatalf("LINK_INTEGRITY_COUNTS_MISSING: %s", kind)
		}
		if len(counts) != len(expected) {
			t.Fatalf("LINK_INTEGRITY_COUNTS_SHAPE: %s=%v", kind, counts)
		}
		for key, want := range expected {
			if got, ok := counts[key].(float64); !ok || got != float64(want) {
				t.Fatalf("LINK_INTEGRITY_WRONG_COUNT: %s.%s=%v want%d", kind, key, counts[key], want)
			}
		}
	}
}

func linkBaselineCounts(reviewConsistent, reviewMissing, reviewConflict, deliveryConsistent, deliveryPreparedMissing, deliveryReviewMissing, deliveryConflict int) (map[string]int, map[string]int) {
	return map[string]int{"consistent": reviewConsistent, "prepared_unavailable": reviewMissing, "conflicting": reviewConflict},
		map[string]int{"consistent": deliveryConsistent, "prepared_unavailable": deliveryPreparedMissing, "review_unavailable": deliveryReviewMissing, "conflicting": deliveryConflict}
}

func linkBaselineSeal(t *testing.T, p, r, d Event) (Event, Event, Event) {
	t.Helper()
	var err error
	p, err = NewPreparedEvent(*p.Prepared)
	if err != nil {
		t.Fatal("INVALID_LINK_FIXTURE prepared", err)
	}
	r, err = NewReviewEvent(*r.Review)
	if err != nil {
		t.Fatal("INVALID_LINK_FIXTURE reviewed", err)
	}
	d, err = NewDeliveryEvent(*d.Delivery)
	if err != nil {
		t.Fatal("INVALID_LINK_FIXTURE delivered", err)
	}
	return p, r, d
}

func TestInspectionLinkIntegrityBaselineEnvelopeHealthyOpposite(t *testing.T) {
	s, p, r, d := validStoreFixture(t)
	for _, event := range []Event{p, r, d} {
		if err := s.Put(context.Background(), event); err != nil {
			t.Fatal(err)
		}
	}
	// This healthy opposite uses only the existing contract and must pass on
	// both unchanged production and the candidate implementation.
	linkBaselineObserve(t, s, context.Background(), "available", "cooperating_lock", true, 1, 1, 1)
}

func TestInspectionLinkIntegrityBaselineEvaluatedBindings(t *testing.T) {
	for _, name := range []string{
		"full_chain", "prepared_only", "start_clean_review", "review_prepared_unavailable", "delivery_prepared_unavailable", "delivery_review_unavailable",
		"review_prepared_digest_conflict", "review_ineligible_selection", "delivery_prepared_digest_conflict", "delivery_route_conflict", "delivery_time_conflict",
		"delivery_payload_conflict", "delivery_set_conflict", "delivery_start_clean_conflict", "delivery_referenced_review_conflict", "delivery_referenced_review_opportunity_conflict", "review_and_delivery_ineligible_selection",
	} {
		t.Run(name, func(t *testing.T) {
			s, p, r, d := validStoreFixture(t)
			events := []Event{p, r, d}
			rc, dc := linkBaselineCounts(1, 0, 0, 1, 0, 0, 0)
			switch name {
			case "prepared_only":
				events = []Event{p}
				rc, dc = linkBaselineCounts(0, 0, 0, 0, 0, 0, 0)
			case "start_clean_review":
				r.Review.StartClean, r.Review.PayloadHash, r.Review.SelectedCandidateIDs = true, "", nil
				p, r, d = linkBaselineSeal(t, p, r, d)
				events = []Event{p, r}
				rc, dc = linkBaselineCounts(1, 0, 0, 0, 0, 0, 0)
			case "review_prepared_unavailable":
				events = []Event{r}
				rc, dc = linkBaselineCounts(0, 1, 0, 0, 0, 0, 0)
			case "delivery_prepared_unavailable":
				events = []Event{d}
				rc, dc = linkBaselineCounts(0, 0, 0, 0, 1, 0, 0)
			case "delivery_review_unavailable":
				events = []Event{p, d}
				rc, dc = linkBaselineCounts(0, 0, 0, 0, 0, 1, 0)
			case "review_prepared_digest_conflict", "delivery_referenced_review_conflict":
				r.Review.PreparedDigest = digestFixture("different-prepared")
				p, r, d = linkBaselineSeal(t, p, r, d)
				d.Delivery.ReviewID = r.ID
				p, r, d = linkBaselineSeal(t, p, r, d)
				events = []Event{p, r}
				rc, dc = linkBaselineCounts(0, 0, 1, 0, 0, 0, 0)
				if name == "delivery_referenced_review_conflict" {
					events = []Event{p, r, d}
					rc, dc = linkBaselineCounts(0, 0, 1, 0, 0, 0, 1)
				}
			case "review_ineligible_selection", "review_and_delivery_ineligible_selection":
				p.Prepared.Candidates[1].State, p.Prepared.Candidates[1].Exclusion = CandidateExcluded, ExclusionPrivacyBlocked
				p, r, d = linkBaselineSeal(t, p, r, d)
				digest, err := p.Prepared.Digest()
				if err != nil {
					t.Fatal(err)
				}
				r.Review.PreparedDigest, d.Delivery.PreparedDigest = digest, digest
				p, r, d = linkBaselineSeal(t, p, r, d)
				d.Delivery.ReviewID = r.ID
				p, r, d = linkBaselineSeal(t, p, r, d)
				events = []Event{p, r}
				rc, dc = linkBaselineCounts(0, 0, 1, 0, 0, 0, 0)
				if name == "review_and_delivery_ineligible_selection" {
					events = []Event{p, r, d}
					rc, dc = linkBaselineCounts(0, 0, 1, 0, 0, 0, 1)
				}
			case "delivery_referenced_review_opportunity_conflict":
				r.Review.OpportunityID = digestFixture("another-opportunity")
				p, r, d = linkBaselineSeal(t, p, r, d)
				d.Delivery.ReviewID = r.ID
				p, r, d = linkBaselineSeal(t, p, r, d)
				events = []Event{p, r, d}
				rc, dc = linkBaselineCounts(0, 1, 0, 0, 0, 0, 1)
			default:
				switch name {
				case "delivery_prepared_digest_conflict":
					d.Delivery.PreparedDigest = digestFixture("different-prepared")
				case "delivery_route_conflict":
					d.Delivery.DestinationRouteHash = digestFixture("different-route")
				case "delivery_time_conflict":
					d.Delivery.WrittenAt = p.Prepared.PreparedAt.Add(-time.Second)
				case "delivery_payload_conflict":
					d.Delivery.PayloadHash = digestFixture("different-payload")
				case "delivery_set_conflict":
					d.Delivery.DeliveredCandidateIDs = d.Delivery.DeliveredCandidateIDs[:1]
				case "delivery_start_clean_conflict":
					r.Review.StartClean, r.Review.PayloadHash, r.Review.SelectedCandidateIDs = true, "", nil
				}
				if name != "full_chain" {
					p, r, d = linkBaselineSeal(t, p, r, d)
					if name == "delivery_start_clean_conflict" {
						d.Delivery.ReviewID = r.ID
						p, r, d = linkBaselineSeal(t, p, r, d)
					}
					events = []Event{p, r, d}
					rc, dc = linkBaselineCounts(1, 0, 0, 0, 0, 0, 1)
				}
			}
			linkBaselinePublish(t, s, events...)
			prepared, reviewed, delivered := 0, 0, 0
			for _, event := range events {
				switch event.Kind {
				case EventPrepared:
					prepared++
				case EventReviewed:
					reviewed++
				case EventDelivered:
					delivered++
				}
			}
			observed := linkBaselineObserve(t, s, context.Background(), "available", "cooperating_lock", true, prepared, reviewed, delivered)
			linkBaselineCheck(t, observed, "evaluated", rc, dc)
		})
	}
}

func TestInspectionLinkIntegrityBaselineNotEvaluatedWithoutQualifiedSnapshot(t *testing.T) {
	for _, name := range []string{"best_effort", "busy", "canceled", "incomplete"} {
		t.Run(name, func(t *testing.T) {
			s, p, r, d := validStoreFixture(t)
			for _, event := range []Event{p, r, d} {
				if err := s.Put(context.Background(), event); err != nil {
					t.Fatal(err)
				}
			}
			// Confirm the whole healthy stream was retained before creating the
			// refusal condition; the condition never means zero captured events.
			linkBaselineObserve(t, s, context.Background(), "available", "cooperating_lock", true, 1, 1, 1)
			ctx := context.Background()
			state, consistency, complete := "available", "cooperating_lock", true
			prepared, reviewed, delivered := 1, 1, 1
			var lock *os.File
			switch name {
			case "best_effort":
				if err := os.Remove(filepath.Join(s.Root, ".lock")); err != nil {
					t.Fatal(err)
				}
				consistency = "best_effort"
			case "busy":
				var err error
				lock, err = os.OpenFile(filepath.Join(s.Root, ".lock"), os.O_RDWR, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
				if err := storeTryLock(lock); err != nil {
					t.Fatal(err)
				}
				defer storeUnlock(lock)
				state, consistency, complete, prepared, reviewed, delivered = "busy", "best_effort", false, 0, 0, 0
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				state, consistency, complete, prepared, reviewed, delivered = "incomplete", "best_effort", false, 0, 0, 0
			case "incomplete":
				// 257 charged entries fit in the bounded listing beside .lock,
				// then exceed the 256-entry store cap after all envelopes decode.
				for i := 0; i < MaxStoreRecords-2; i++ {
					inspectionWrite(t, s, fmt.Sprintf("other-%03d", i), nil)
				}
				state, complete = "incomplete", false
			}
			observed := linkBaselineObserve(t, s, ctx, state, consistency, complete, prepared, reviewed, delivered)
			linkBaselineCheck(t, observed, "not_evaluated", nil, nil)
		})
	}
}
