package contract

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestOperationalLaneRolesMatchVocabulary(t *testing.T) {
	data, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var vocabulary struct {
		Roles []OperationalLaneRole `json:"operational_lane_roles"`
	}
	if err := json.Unmarshal(data, &vocabulary); err != nil {
		t.Fatal(err)
	}
	if roles := OperationalLaneRoles(); !slices.Equal(roles, vocabulary.Roles) {
		t.Fatalf("operational roles = %q, contract wants %q", roles, vocabulary.Roles)
	}
}
