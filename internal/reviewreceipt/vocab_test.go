package reviewreceipt

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/CommandemAI/commandem/internal/readyreport"
)

func TestReviewVocabularyMatchesContract(t *testing.T) {
	data, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var vocab struct {
		RedKinds       []readyreport.RedKind `json:"ready_red_kinds"`
		CheckQualities []CheckQuality        `json:"review_check_qualities"`
	}
	if err := json.Unmarshal(data, &vocab); err != nil {
		t.Fatal(err)
	}
	if want := AllCheckQualities(); !slices.Equal(vocab.CheckQualities, want) {
		t.Errorf("review_check_qualities = %q, want %q", vocab.CheckQualities, want)
	}
	if want := readyreport.AllRedKinds(); !slices.Equal(vocab.RedKinds, want) {
		t.Errorf("ready_red_kinds = %q, want %q", vocab.RedKinds, want)
	}
}
