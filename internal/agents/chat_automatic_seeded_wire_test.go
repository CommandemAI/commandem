package agents

import (
	"encoding/base64"
	"fmt"
	"testing"
)

func TestChatAutomaticEnvelopeExportsActualSeededWire(t *testing.T) {
	const body = "Actual cross-language synthetic instruction."
	got := automaticPendingPipeline(t, userTurn{Text: testedAutomaticPrefix + body})
	actual := got.singleText(t)
	if actual != testedAutomaticPrefix+got.seedBefore+body {
		t.Fatal("INSTRUMENT_INVALID: actual received reason/seed/body composition")
	}
	// Export received bytes, not the constructed comparison above. Every byte
	// is from the isolated synthetic fixture; there is no transcript access.
	wireText := []byte(actual)
	fmt.Printf("ACTUAL_GO_SEEDED_WIRE text_base64=%s text_sha256=%s text_bytes=%d reason=operator_note receiver_joined=true\n",
		base64.StdEncoding.EncodeToString(wireText), automaticPendingWireSHA(wireText), len(wireText))
}
