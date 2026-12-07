package announce

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestDeliveryVocabularyMatchesSharedContract(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]json.RawMessage
	if err = json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	sets := map[string][]string{
		"announce_delivery_stages":     {deliveryLaneSelected, deliveryWriteStarted, deliveryBytesWritten, deliveryTurnStarted, deliveryProviderAcknowledged, deliveryPrivacyRefused, deliveryRetired},
		"announce_acknowledgements":    {deliveryAckUnknown, deliveryAckUnavailable, deliveryAckCodexSteer},
		"announce_observation_reasons": {deliveryWriteFailed, deliveryPrivacyRefused, deliveryProcessRetired, deliveryObserverCapacity, deliveryConfirmationDeadline, deliveryObserverFailed, deliveryRoutingUnobserved},
	}
	for key, actual := range sets {
		t.Run(key, func(t *testing.T) {
			var expected []string
			if err := json.Unmarshal(fixture[key], &expected); err != nil {
				t.Fatalf("missing or invalid shared vocabulary: %s", key)
			}
			sort.Strings(actual)
			sort.Strings(expected)
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("delivery vocabulary drift: %s got=%v want=%v", key, actual, expected)
			}
		})
	}
}
