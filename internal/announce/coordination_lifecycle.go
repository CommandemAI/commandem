package announce

import "time"

// coordinationLifecycle is a projection of the retained note and evidence.
// Routing alone stays "stored". A transport write proves delivery to one lane.
// The observation becomes "acked" after a matching explicit acknowledgment.
// The legacy receipt lifecycle keeps its separate wire values.
func coordinationLifecycle(receipt Receipt, delivery DeliveryStatus, now time.Time) string {
	switch receipt.Outcome {
	case OutcomeStored:
		return string(OutcomeStored)
	case OutcomeDelivered:
		if !ValidLaneAddress(receipt.To) || receipt.MatchingLanes != 1 {
			return ""
		}
	default:
		return ""
	}
	if delivery.ID != receipt.ID || delivery.SourceStatus != "available" ||
		delivery.Incomplete || len(delivery.Receivers) != 1 ||
		delivery.Receivers[0].Lane != receipt.To || delivery.SelectedAt == nil ||
		delivery.SelectedAt.Truncate(time.Millisecond).Before(receipt.StagedAt.Truncate(time.Millisecond)) ||
		delivery.SelectedAt.Truncate(time.Millisecond).After(receipt.ResolvedAt.Truncate(time.Millisecond)) {
		return string(OutcomeStored)
	}
	receiver := delivery.Receivers[0]
	if receiver.BubbleID == "" || receiver.Generation == nil {
		return string(OutcomeStored)
	}
	for _, stage := range receiver.Stages {
		if stage.Stage == deliveryBytesWritten && stage.Reason == "" && !stage.At.After(now) {
			return string(ReceiptDelivered)
		}
	}
	return string(OutcomeStored)
}
