package matrixlearning

// InspectionLinks counts references between individually valid retained
// envelopes. It does not authenticate manifests, prove actual delivery, admit
// training examples or measure the completeness of historical capture.
type InspectionLinks struct {
	State     string                        `json:"state"`
	Reason    string                        `json:"reason,omitempty"`
	Reviewed  *InspectionReviewLinkCounts   `json:"reviewed,omitempty"`
	Delivered *InspectionDeliveryLinkCounts `json:"delivered,omitempty"`
}

type InspectionReviewLinkCounts struct {
	Consistent          int `json:"consistent"`
	PreparedUnavailable int `json:"prepared_unavailable"`
	Conflicting         int `json:"conflicting"`
}

type InspectionDeliveryLinkCounts struct {
	Consistent          int `json:"consistent"`
	PreparedUnavailable int `json:"prepared_unavailable"`
	ReviewUnavailable   int `json:"review_unavailable"`
	Conflicting         int `json:"conflicting"`
}

// inspectEventLinks is pure. Its caller supplies at most MaxStoreRecords
// envelopes already admitted by full JSON, filename and Event.Validate checks.
// The caller must gate its result on a complete cooperating-lock snapshot after
// all cleanup and cancellation checks. A missing reference means unavailable
// among these valid envelopes, not proof the event never occurred.
//
// Keep these predicates and their precedence aligned with Store.validateStage
// in store.go. The writer remains unchanged: this observer never calls its
// loaders, which can create a lock or quarantine evidence.
func inspectEventLinks(events []Event) InspectionLinks {
	invalid := func() InspectionLinks { return InspectionLinks{State: "not_evaluated", Reason: "invalid_projection"} }
	if len(events) > MaxStoreRecords {
		return invalid()
	}
	type preparedReference struct {
		op     *Opportunity
		digest string
	}
	prepared := make(map[string]preparedReference, len(events))
	reviewed := make(map[string]Event, len(events))
	seen := make(map[string]bool, len(events))
	for _, e := range events {
		if e.SchemaVersion != SchemaVersion || !ValidDigest(e.ID) || !ValidDigest(e.OpportunityID) || seen[e.ID] {
			return invalid()
		}
		seen[e.ID] = true
		switch e.Kind {
		case EventPrepared:
			if e.Prepared == nil || e.Review != nil || e.Delivery != nil || e.Prepared.ID != e.OpportunityID {
				return invalid()
			}
			if _, exists := prepared[e.OpportunityID]; exists {
				return invalid()
			}
			digest, err := e.Prepared.Digest()
			if err != nil {
				return invalid()
			}
			prepared[e.OpportunityID] = preparedReference{e.Prepared, digest}
		case EventReviewed:
			if e.Prepared != nil || e.Review == nil || e.Delivery != nil || e.Review.OpportunityID != e.OpportunityID || e.Review.Validate() != nil {
				return invalid()
			}
			reviewed[e.ID] = e
		case EventDelivered:
			if e.Prepared != nil || e.Review != nil || e.Delivery == nil || e.Delivery.OpportunityID != e.OpportunityID || e.Delivery.Validate() != nil {
				return invalid()
			}
		default:
			return invalid()
		}
	}
	out := InspectionLinks{State: "evaluated", Reviewed: &InspectionReviewLinkCounts{}, Delivered: &InspectionDeliveryLinkCounts{}}
	for _, e := range events {
		if e.Kind == EventPrepared {
			continue
		}
		anchor, exists := prepared[e.OpportunityID]
		if e.Kind == EventReviewed {
			if !exists {
				out.Reviewed.PreparedUnavailable++
				continue
			}
			valid := e.Review.PreparedDigest == anchor.digest
			for _, id := range e.Review.SelectedCandidateIDs {
				valid = valid && anchor.op.HasEligibleCandidate(id)
			}
			if valid {
				out.Reviewed.Consistent++
			} else {
				out.Reviewed.Conflicting++
			}
			continue
		}
		if !exists {
			out.Delivered.PreparedUnavailable++
			continue
		}
		delivery := e.Delivery
		// These checks precede review lookup in the writer. A conflicting
		// prepared reference is not reclassified as a missing review.
		if delivery.PreparedDigest != anchor.digest || delivery.DestinationRouteHash != anchor.op.DestinationRouteHash || delivery.WrittenAt.Before(anchor.op.PreparedAt) {
			out.Delivered.Conflicting++
			continue
		}
		review, exists := reviewed[delivery.ReviewID]
		if !exists {
			out.Delivered.ReviewUnavailable++
			continue
		}
		r := review.Review
		valid := review.Kind == EventReviewed && review.ID == delivery.ReviewID && review.OpportunityID == e.OpportunityID && r.PreparedDigest == anchor.digest && !r.StartClean && r.PayloadHash == delivery.PayloadHash && sameSet(r.SelectedCandidateIDs, delivery.DeliveredCandidateIDs)
		for _, id := range delivery.DeliveredCandidateIDs {
			valid = valid && anchor.op.HasEligibleCandidate(id)
		}
		if valid {
			out.Delivered.Consistent++
		} else {
			out.Delivered.Conflicting++
		}
	}
	return out
}
