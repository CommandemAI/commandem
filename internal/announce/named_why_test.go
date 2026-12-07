package announce

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func writeWhy(t *testing.T, id, reason string) {
	t.Helper()
	if err := os.MkdirAll(NamedWhyDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{"id": id, "reason": reason})
	if err := os.WriteFile(filepath.Join(NamedWhyDir(), id+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Each closed reason round-trips onto the stored receipt, an unknown value is
// dropped, and a note with no sidecar shows no reason.
func TestStoredReceiptCarriesWhyNotAccepted(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	n := stageFixture(t, "note-why")
	for _, reason := range NamedNotAccepted {
		writeWhy(t, n.ID, reason)
		rs, err := NamedReceipts(namedNow())
		if err != nil || len(rs) != 1 || rs[0].NotAcceptedReason != reason {
			t.Fatalf("reason %q: receipts=%+v err=%v", reason, rs, err)
		}
	}
	writeWhy(t, n.ID, "free text with a note body")
	rs, _ := NamedReceipts(namedNow())
	if rs[0].NotAcceptedReason != "" {
		t.Fatalf("unknown reason leaked: %q", rs[0].NotAcceptedReason)
	}
	_ = os.Remove(filepath.Join(NamedWhyDir(), n.ID+".json"))
	rs, _ = NamedReceipts(namedNow())
	if rs[0].NotAcceptedReason != "" {
		t.Fatal("no sidecar must mean no reason")
	}
}

func TestNotAcceptedVocabularyMatchesSharedContract(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]json.RawMessage
	_ = json.Unmarshal(body, &fixture)
	var want []string
	if err := json.Unmarshal(fixture["announce_not_accepted_reasons"], &want); err != nil {
		t.Fatal("missing announce_not_accepted_reasons in contract/vocab.json")
	}
	got := append([]string(nil), NamedNotAccepted...)
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("drift got=%v want=%v", got, want)
	}
}
