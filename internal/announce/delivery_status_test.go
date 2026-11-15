package announce

import (
	"strings"
	"testing"
	"time"
)

// A legacy routing receipt cannot distinguish a registry match or pipe write
// from provider acceptance. Its prose must expose that missing evidence.
func TestReceiptSummaryLegacyDeliveryDoesNotConfirmAcknowledgement(t *testing.T) {
	receipt := testReceipt("legacy-routing-only", time.Unix(1000, 0).UTC())
	got := ReceiptSummary(receipt)
	if !strings.Contains(got, "handed off") || !strings.Contains(got, "acknowledgement unavailable") {
		t.Fatalf("legacy routing summary claims more than its evidence: %q; want handoff and acknowledgement unavailable", got)
	}
}
