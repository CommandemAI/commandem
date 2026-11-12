package announce

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStageNamedCarriesSenderRoleAndValidatesIt(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "target")
	rec := Record{ID: "1-role", Project: "Fixture", Message: "hello", From: "codex@11111111-1111-4111-8111-111111111111", FromName: "sender-tab", Role: "developer"}
	n, err := StageNamed("target", rec, namedNow())
	if err != nil || n.Role != "developer" {
		t.Fatalf("role must be stamped on the stored record: %+v err=%v", n, err)
	}
	rec.ID, rec.Role = "2-role", "wizard"
	if _, err := StageNamed("target", rec, namedNow()); err == nil {
		t.Fatal("an unknown role must be refused, not stored")
	}
}

func TestAbsentRoleIsOmittedFromEveryRecordShape(t *testing.T) {
	for name, v := range map[string]any{
		"record": Record{ID: "x", Project: "p", Message: "m"},
		"named":  NamedRecord{ID: "x"},
		"defer":  DeferredRecord{ID: "x"},
	} {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), "role") {
			t.Fatalf("%s: an absent role must not appear on the wire: %s", name, raw)
		}
	}
	raw, _ := json.Marshal(Record{ID: "x", Project: "p", Message: "m", Role: "tester"})
	if !strings.Contains(string(raw), `"role":"tester"`) {
		t.Fatalf("role must round-trip: %s", raw)
	}
}

func TestValidRoleIsTheClosedSevenIDs(t *testing.T) {
	for _, r := range []string{"orchestrator", "developer", "debugger", "reviewer", "planner", "tester", "researcher"} {
		if !ValidRole(r) {
			t.Fatalf("%s must be valid", r)
		}
	}
	for _, r := range []string{"", "Developer", "owner", "dev "} {
		if ValidRole(r) {
			t.Fatalf("%q must be invalid", r)
		}
	}
}
