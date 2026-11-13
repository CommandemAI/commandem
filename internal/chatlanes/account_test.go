//go:build darwin || linux

package chatlanes

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// The account is additive on both reports. A ledger or presence file written
// before the field existed must still decode, with the account unknown: it is
// never inferred to be the default account.
func TestLaneAccountIsAdditiveAndNeverInferred(t *testing.T) {
	snapshot, err := readFixture(t, []byte(`[
 {"pid":7101,"lstart":"Fri Nov 13 10:00:00 2026","project":"Harbor","agent":"codex","preferenceKey":"Harbor","state":"busy","account":"work"},
 {"pid":7102,"lstart":"Fri Nov 13 10:01:00 2026","project":"Harbor","agent":"claude","preferenceKey":"Harbor\u0001tab:2","state":"idle"},
 {"pid":7103,"lstart":"Fri Nov 13 10:02:00 2026","project":"Harbor","agent":"claude","preferenceKey":"Harbor\u0001tab:3","account":7}
]`))
	if err != nil || snapshot.SourceStatus != SourceAvailable || len(snapshot.Lanes) != 3 {
		t.Fatalf("ledger with and without account: %+v err=%v", snapshot, err)
	}
	raw, _ := json.Marshal(snapshot.Lanes)
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if got := string(rows[0]["account"]); got != `"work"` {
		t.Errorf("recorded account = %s, want \"work\"", got)
	}
	for _, i := range []int{1, 2} {
		if got := string(rows[i]["account"]); got != "null" {
			t.Errorf("row %d account = %s, want null (unknown, not default)", i, got)
		}
	}
	warned := false
	for _, w := range snapshot.Warnings {
		if w.Field == "account" && w.Code == "invalid_type" && w.Index != nil && *w.Index == 2 {
			warned = true
		}
	}
	if !warned {
		t.Errorf("wrong-typed account was not warned: %+v", snapshot.Warnings)
	}
}

func TestOpenTabAccountIsAdditive(t *testing.T) {
	now := time.Now()
	dir, name := openFixture(t, now, false)
	got := ReadOpenTabs(dir, now)
	if len(got.Tabs) != 1 || len(got.Warnings) != 0 {
		t.Fatalf("legacy presence file: %+v", got)
	}
	raw, _ := json.Marshal(got.Tabs[0])
	if strings.Contains(string(raw), `"account"`) {
		t.Fatalf("legacy presence row invented an account: %s", raw)
	}

	write := func(account any) {
		p := map[string]any{"schema_version": 1, "owner_pid": 4201, "owner_lstart": "fixture-birth", "observed_at": now.UTC().Format(time.RFC3339Nano),
			"tabs": []map[string]any{{"project": "Harbor", "preference_key": "Harbor\x01tab:4", "agent": "codex", "chat_started": false, "account": account}}}
		b, _ := json.Marshal(p)
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("work")
	got = ReadOpenTabs(dir, now)
	raw, _ = json.Marshal(got.Tabs)
	if len(got.Tabs) != 1 || !strings.Contains(string(raw), `"account":"work"`) {
		t.Fatalf("presence account not carried: %s warnings=%v", raw, got.Warnings)
	}
	// An unusable account keeps the tab and drops only the account.
	write("bad\x00account")
	got = ReadOpenTabs(dir, now)
	raw, _ = json.Marshal(got.Tabs)
	if len(got.Tabs) != 1 || strings.Contains(string(raw), `"account"`) {
		t.Fatalf("invalid presence account: %s", raw)
	}
	found := false
	for _, w := range got.Warnings {
		found = found || w == "invalid_presence_account"
	}
	if !found {
		t.Fatalf("invalid account not warned: %v", got.Warnings)
	}
}
