package matrixlearning

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func inspectionLinkFixture(t *testing.T) (Event, Event, Event) {
	t.Helper()
	op := validOpportunityFixture()
	p, err := NewPreparedEvent(op)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := op.Digest()
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{op.Candidates[0].CandidateHash, op.Candidates[1].CandidateHash}
	r, err := NewReviewEvent(Review{OpportunityID: op.ID, PreparedDigest: digest, ReviewHash: digestFixture("link-review"), PayloadHash: digestFixture("link-payload"), SelectedCandidateIDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDeliveryEvent(Delivery{OpportunityID: op.ID, PreparedDigest: digest, ReviewID: r.ID, ManifestHash: digestFixture("link-manifest"), DestinationRouteHash: op.DestinationRouteHash, DestinationHash: digestFixture("link-destination"), PayloadHash: r.Review.PayloadHash, DeliveredCandidateIDs: ids, WrittenAt: op.PreparedAt.Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	return p, r, d
}

func inspectionLinkReview(t *testing.T, r Review) Event {
	t.Helper()
	e, err := NewReviewEvent(r)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func inspectionLinkDelivery(t *testing.T, d Delivery) Event {
	t.Helper()
	e, err := NewDeliveryEvent(d)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func inspectionLinkAssertPartition(t *testing.T, events []Event, got InspectionLinks) {
	t.Helper()
	if got.State != "evaluated" || got.Reviewed == nil || got.Delivered == nil || got.Reason != "" {
		t.Fatalf("not evaluated: %+v", got)
	}
	reviews, deliveries := 0, 0
	for _, e := range events {
		if err := e.Validate(); err != nil {
			t.Fatal("invalid discriminator envelope", err)
		}
		if e.Kind == EventReviewed {
			reviews++
		}
		if e.Kind == EventDelivered {
			deliveries++
		}
	}
	if got.Reviewed.Consistent+got.Reviewed.PreparedUnavailable+got.Reviewed.Conflicting != reviews || got.Delivered.Consistent+got.Delivered.PreparedUnavailable+got.Delivered.ReviewUnavailable+got.Delivered.Conflicting != deliveries {
		t.Fatal("reference categories do not partition stage-valid records")
	}
}

func TestInspectionLinksHealthyAndMissingReferences(t *testing.T) {
	for _, name := range []string{"empty", "prepared_only", "review_without_prepared", "delivery_without_prepared", "delivery_without_review", "healthy", "start_clean", "multiple_reviews", "multiple_deliveries"} {
		t.Run(name, func(t *testing.T) {
			p, r, d := inspectionLinkFixture(t)
			events := []Event{p, r, d}
			wantR := InspectionReviewLinkCounts{Consistent: 1}
			wantD := InspectionDeliveryLinkCounts{Consistent: 1}
			switch name {
			case "empty":
				events = nil
				wantR = InspectionReviewLinkCounts{}
				wantD = InspectionDeliveryLinkCounts{}
			case "prepared_only":
				events = []Event{p}
				wantR = InspectionReviewLinkCounts{}
				wantD = InspectionDeliveryLinkCounts{}
			case "review_without_prepared":
				events = []Event{r}
				wantR = InspectionReviewLinkCounts{PreparedUnavailable: 1}
				wantD = InspectionDeliveryLinkCounts{}
			case "delivery_without_prepared":
				events = []Event{d}
				wantR = InspectionReviewLinkCounts{}
				wantD = InspectionDeliveryLinkCounts{PreparedUnavailable: 1}
			case "delivery_without_review":
				events = []Event{p, d}
				wantR = InspectionReviewLinkCounts{}
				wantD = InspectionDeliveryLinkCounts{ReviewUnavailable: 1}
			case "start_clean":
				clean := *r.Review
				clean.StartClean = true
				clean.PayloadHash = ""
				clean.SelectedCandidateIDs = nil
				events = []Event{p, inspectionLinkReview(t, clean)}
				wantD = InspectionDeliveryLinkCounts{}
			case "multiple_reviews":
				other := *r.Review
				other.ReviewHash = digestFixture("other-link-review")
				events = append(events, inspectionLinkReview(t, other))
				wantR.Consistent++
			case "multiple_deliveries":
				other := *d.Delivery
				other.DestinationHash = digestFixture("other-link-destination")
				events = append(events, inspectionLinkDelivery(t, other))
				wantD.Consistent++
			}
			got := inspectEventLinks(events)
			inspectionLinkAssertPartition(t, events, got)
			if *got.Reviewed != wantR || *got.Delivered != wantD {
				t.Fatalf("counts reviewed=%+v delivered=%+v", *got.Reviewed, *got.Delivered)
			}
			reversed := append([]Event{}, events...)
			for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
				reversed[i], reversed[j] = reversed[j], reversed[i]
			}
			if !reflect.DeepEqual(got, inspectEventLinks(reversed)) {
				t.Fatal("input order changed relationship counts")
			}
		})
	}
}

func TestInspectionLinksIndividuallyValidReviewConflicts(t *testing.T) {
	for _, name := range []string{"prepared_digest", "unknown_candidate", "excluded_candidate"} {
		t.Run(name, func(t *testing.T) {
			p, r, _ := inspectionLinkFixture(t)
			changed := *r.Review
			switch name {
			case "prepared_digest":
				changed.PreparedDigest = digestFixture("wrong-prepared")
			case "unknown_candidate":
				changed.SelectedCandidateIDs = []string{digestFixture("not-prepared-candidate")}
			case "excluded_candidate":
				op := cloneOpportunity(*p.Prepared)
				op.Candidates[1].State = CandidateExcluded
				op.Candidates[1].Exclusion = ExclusionPrivacyBlocked
				var err error
				p, err = NewPreparedEvent(op)
				if err != nil {
					t.Fatal(err)
				}
				changed.PreparedDigest, err = op.Digest()
				if err != nil {
					t.Fatal(err)
				}
			}
			events := []Event{p, inspectionLinkReview(t, changed)}
			got := inspectEventLinks(events)
			inspectionLinkAssertPartition(t, events, got)
			if got.Reviewed.Conflicting != 1 || got.Reviewed.Consistent != 0 || got.Reviewed.PreparedUnavailable != 0 {
				t.Fatalf("review conflict not distinguished: %+v", *got.Reviewed)
			}
		})
	}
}

func TestInspectionLinksIndividuallyValidDeliveryConflicts(t *testing.T) {
	for _, name := range []string{"prepared_digest", "route", "before_prepared", "review_opportunity", "review_prepared_digest", "start_clean", "payload", "candidate_set", "ineligible_candidate"} {
		t.Run(name, func(t *testing.T) {
			p, r, d := inspectionLinkFixture(t)
			review, delivery := *r.Review, *d.Delivery
			switch name {
			case "prepared_digest":
				delivery.PreparedDigest = digestFixture("wrong-prepared")
			case "route":
				delivery.DestinationRouteHash = digestFixture("wrong-route")
			case "before_prepared":
				delivery.WrittenAt = p.Prepared.PreparedAt.Add(-time.Nanosecond)
			case "review_opportunity":
				review.OpportunityID = digestFixture("other-opportunity")
			case "review_prepared_digest":
				review.PreparedDigest = digestFixture("wrong-review-prepared")
			case "start_clean":
				review.StartClean = true
				review.PayloadHash = ""
				review.SelectedCandidateIDs = nil
			case "payload":
				delivery.PayloadHash = digestFixture("wrong-payload")
			case "candidate_set":
				delivery.DeliveredCandidateIDs = []string{p.Prepared.Candidates[0].CandidateHash}
			case "ineligible_candidate":
				review.SelectedCandidateIDs = []string{digestFixture("unprepared-candidate")}
				delivery.DeliveredCandidateIDs = review.SelectedCandidateIDs
			}
			r = inspectionLinkReview(t, review)
			delivery.ReviewID = r.ID
			d = inspectionLinkDelivery(t, delivery)
			events := []Event{p, r, d}
			got := inspectEventLinks(events)
			inspectionLinkAssertPartition(t, events, got)
			if got.Delivered.Conflicting != 1 || got.Delivered.Consistent != 0 || got.Delivered.PreparedUnavailable != 0 || got.Delivered.ReviewUnavailable != 0 {
				t.Fatalf("delivery conflict not distinguished: %+v", *got.Delivered)
			}
		})
	}
}

func TestInspectionLinksDeliveryPreparedConflictPrecedesMissingReview(t *testing.T) {
	for _, name := range []string{"digest", "route", "time"} {
		t.Run(name, func(t *testing.T) {
			p, _, d := inspectionLinkFixture(t)
			changed := *d.Delivery
			switch name {
			case "digest":
				changed.PreparedDigest = digestFixture("wrong")
			case "route":
				changed.DestinationRouteHash = digestFixture("wrong")
			case "time":
				changed.WrittenAt = p.Prepared.PreparedAt.Add(-time.Nanosecond)
			}
			events := []Event{p, inspectionLinkDelivery(t, changed)}
			got := inspectEventLinks(events)
			inspectionLinkAssertPartition(t, events, got)
			if got.Delivered.Conflicting != 1 || got.Delivered.ReviewUnavailable != 0 {
				t.Fatal("missing review hid an earlier prepared-reference conflict")
			}
		})
	}
}

func TestInspectionLinksRejectInvalidProjectionWithoutContentOutput(t *testing.T) {
	for _, name := range []string{"capacity", "duplicate_event", "duplicate_prepared", "wrong_kind", "missing_payload"} {
		t.Run(name, func(t *testing.T) {
			p, r, d := inspectionLinkFixture(t)
			events := []Event{p, r, d}
			switch name {
			case "capacity":
				events = make([]Event, MaxStoreRecords+1)
			case "duplicate_event":
				events = append(events, r)
			case "duplicate_prepared":
				op := cloneOpportunity(*p.Prepared)
				op.Candidates[1].Features.SharedFile = clonePointer(new(bool))
				other, err := NewPreparedEvent(op)
				if err != nil {
					t.Fatal(err)
				}
				events = append(events, other)
			case "wrong_kind":
				events[0].Kind = "private-identity-canary"
			case "missing_payload":
				events[0].Prepared = nil
			}
			got := inspectEventLinks(events)
			if got.State != "not_evaluated" || got.Reason != "invalid_projection" || got.Reviewed != nil || got.Delivered != nil {
				t.Fatal("invalid projection produced reassuring counts")
			}
			raw, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"private-identity-canary", "sha256:", "candidate", "prepared\"", "reviewed\"", "delivered\""} {
				if strings.Contains(string(raw), private) {
					t.Fatal("invalid projection output contains identity or relationship counts")
				}
			}
		})
	}
}

func TestInspectionLinksExactRecordCapacityAndDetachedCounts(t *testing.T) {
	events := make([]Event, 0, MaxStoreRecords)
	for i := 0; i < MaxStoreRecords; i++ {
		op := validOpportunityFixture()
		op.TransitionHash = HashBytes([]byte{byte(i)})
		op.ID = ""
		p, err := NewPreparedEvent(op)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, p)
	}
	got := inspectEventLinks(events)
	inspectionLinkAssertPartition(t, events, got)
	got.Reviewed.Consistent = 100
	if inspectEventLinks(events).Reviewed.Consistent != 0 {
		t.Fatal("caller mutated later inspection counts")
	}
}
