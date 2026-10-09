package collabsync

import (
	"encoding/json"
	"errors"
	"time"
)

// UpdateCapabilityBindingContractExact records accepted capability metadata
// without retargeting, changing checkpoints or clobbering another writer.
// Pending reviews/deliveries retain their original contract proof.
func (s *OperationsStore) UpdateCapabilityBindingContractExact(expected CapabilityBinding, contract json.RawMessage) error {
	updated := cloneCapabilityBinding(expected)
	updated.Contract = append(json.RawMessage(nil), contract...)
	updated.ContractDigest = rawDigest(updated.Contract)
	if err := validateCapabilityBinding(updated); err != nil {
		return err
	}
	return s.update(func(state *OperationsState, now time.Time) error {
		for i := range state.CapabilityBindings {
			current := &state.CapabilityBindings[i]
			if current.ID != expected.ID || current.Capability != expected.Capability {
				continue
			}
			if !sameImportedCapabilityBinding(*current, expected) {
				return errors.New("capability binding changed before exact contract update")
			}
			for _, op := range state.CapabilityOutbox {
				if op.Capability == expected.Capability && op.BindingID == expected.ID && op.State != DeliveryDone && op.State != DeliveryFailed {
					return errors.New("pending delivery prevents accepted contract update")
				}
			}
			for _, review := range state.CapabilityReviews {
				if review.Capability == expected.Capability && review.BindingID == expected.ID && review.State == CapabilityReviewPending {
					return errors.New("pending review prevents accepted contract update")
				}
			}
			current.Contract, current.ContractDigest, current.UpdatedAt = updated.Contract, updated.ContractDigest, now
			return nil
		}
		return errors.New("capability binding absent before exact contract update")
	})
}
