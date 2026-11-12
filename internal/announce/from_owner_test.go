package announce

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAbsentFromOwnerIsOmittedFromEveryRecordShape(t *testing.T) {
	for name, v := range map[string]any{
		"record": Record{ID: "x", Project: "p", Message: "m"},
		"named":  NamedRecord{ID: "x"},
		"defer":  DeferredRecord{ID: "x"},
	} {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), "from_owner") {
			t.Fatalf("%s: an absent owner marker must not appear on the wire: %s", name, raw)
		}
	}
	raw, _ := json.Marshal(Record{ID: "x", Project: "p", Message: "m", FromOwner: true})
	if !strings.Contains(string(raw), `"from_owner":true`) {
		t.Fatalf("owner marker must round-trip: %s", raw)
	}
}

func TestStageNamedCarriesOwnerMarkerButNeverWithAnAgentSender(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "target")
	rec := Record{ID: "1-owner", Project: "Fixture", Message: "hello", FromOwner: true}
	n, err := StageNamed("target", rec, namedNow())
	if err != nil || !n.FromOwner {
		t.Fatalf("owner marker must be stamped on the stored record: %+v err=%v", n, err)
	}
	for name, bad := range map[string]Record{
		"agent sender": {ID: "2-owner", Project: "Fixture", Message: "hello", FromOwner: true, From: "codex@11111111-1111-4111-8111-111111111111"},
		"role":         {ID: "3-owner", Project: "Fixture", Message: "hello", FromOwner: true, Role: "developer"},
	} {
		if _, err := StageNamed("target", bad, namedNow()); err == nil {
			t.Fatalf("%s: an owner marker beside an agent identity must be refused, not stored", name)
		}
	}
}

func TestDeferredCarriesOwnerMarkerThroughRelease(t *testing.T) {
	d := DeferredRecord{ID: "x", FromOwner: true, From: "codex@11111111-1111-4111-8111-111111111111"}
	d.SchemaVersion = DeferredSchemaVersion
	if err := ValidateDeferredRecord(d); err == nil {
		t.Fatal("deferred owner marker with an agent sender must be refused")
	}
}
