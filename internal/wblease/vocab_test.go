package wblease

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestWorkbenchLeaseStatesMatchContract(t *testing.T) {
	data, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var vocab struct {
		States []State `json:"workbench_lease_states"`
	}
	if err := json.Unmarshal(data, &vocab); err != nil {
		t.Fatal(err)
	}
	if want := AllStates(); !slices.Equal(vocab.States, want) {
		t.Errorf("workbench_lease_states = %q, want %q", vocab.States, want)
	}
}
