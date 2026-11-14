package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// Two chats on a 97% account are the 2026-10-30 failure the menu row names.
func TestUsageFleetLanesAtLimit(t *testing.T) {
	fleetCachedTestEnv(t)
	now := time.Now()
	writeClaudeUsageFixture(t, 40, 97, now.Add(-time.Minute))
	ledger := support.Path("chat_processes.json")
	if err := os.MkdirAll(filepath.Dir(ledger), 0o700); err != nil {
		t.Fatal(err)
	}
	rows := `[
 {"pid":9101,"lstart":"Fri Nov 13 10:00:00 2026","project":"Harbor","agent":"claude","preferenceKey":"Harbor","state":"busy","account":"default"},
 {"pid":9102,"lstart":"Fri Nov 13 10:01:00 2026","project":"Quay","agent":"claude","preferenceKey":"Quay","state":"idle","account":"default"},
 {"pid":9103,"lstart":"Fri Nov 13 10:02:00 2026","project":"Quay","agent":"claude","preferenceKey":"Quay\u0001tab:2","state":"idle"},
 {"pid":9104,"lstart":"Fri Nov 13 10:03:00 2026","project":"Quay","agent":"codex","preferenceKey":"Quay\u0001tab:3","state":"idle","account":"default"},
 {"pid":9105,"lstart":"Fri Nov 13 10:04:00 2026","project":"Pier","agent":"claude","preferenceKey":"Pier","state":"idle","account":"spare"}
]`
	if err := os.WriteFile(ledger, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "usage", "--fleet", "--cached", "--json")
	if code != 0 {
		t.Fatal(out)
	}
	var wire struct {
		LanesAtLimit []struct {
			Provider string `json:"provider"`
			Account  string `json:"account"`
			Tabs     int    `json:"tabs"`
		} `json:"lanes_at_limit"`
		Status   string `json:"lanes_at_limit_status"`
		Coverage string `json:"lanes_at_limit_coverage"`
	}
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err, out)
	}
	// The row with no recorded account is unknown and is not counted; the
	// codex and spare-account chats are not on the limited account.
	if len(wire.LanesAtLimit) != 1 || wire.LanesAtLimit[0].Provider != "claude" || wire.LanesAtLimit[0].Account != "default" || wire.LanesAtLimit[0].Tabs != 2 {
		t.Fatalf("lanes_at_limit = %+v status=%q\n%s", wire.LanesAtLimit, wire.Status, out)
	}
	if wire.Status != "available" { // Frozen ledger readability is independent of JOIN completeness.
		t.Fatalf("status = %q", wire.Status)
	}
	if wire.Coverage != "partial" {
		t.Fatalf("coverage = %q", wire.Coverage)
	}

	// Below the limit nothing is listed, and the key is an empty list, not absent.
	writeClaudeUsageFixture(t, 40, 60, now.Add(-time.Minute))
	code, out = execVerb(t, "usage", "--fleet", "--cached", "--json")
	var keys map[string]json.RawMessage
	if code != 0 || json.Unmarshal([]byte(out), &keys) != nil || string(keys["lanes_at_limit"]) != "[]" {
		t.Fatalf("under the limit: lanes_at_limit=%s", keys["lanes_at_limit"])
	}
}

func TestFoldLanesAtLimitCountsEachChatOnce(t *testing.T) {
	at := 97.0
	rows := []fleetUsageRow{
		{Provider: "codex", Account: "work", Kind: "subscription", Window: "7d", UsedPct: &at, LimitState: fleetLimitAt},
		{Provider: "codex", Account: "work", Kind: "subscription", Window: "5h", LimitState: fleetLimitOK},
		{Provider: "claude", Account: "default", Kind: "subscription", Window: "7d", LimitState: fleetLimitNear},
	}
	chats := []fleetChatOnAccount{
		{Provider: "codex", Account: "work", Key: "A"},
		{Provider: "codex", Account: "work", Key: "A"}, // the same chat reported twice
		{Provider: "codex", Account: "work", Key: "B"},
		{Provider: "codex", Account: "work", Key: "C"},
		{Provider: "codex", Account: "", Key: "D"}, // unknown account
		{Provider: "claude", Account: "default", Key: "E"},
	}
	got := foldLanesAtLimit(rows, chats)
	if len(got) != 1 || got[0].Provider != "codex" || got[0].Account != "work" || got[0].Tabs != 3 {
		t.Fatalf("fold = %+v", got)
	}
	if got := foldLanesAtLimit(rows, nil); got == nil || len(got) != 0 {
		t.Fatalf("no chats must be an empty list, got %#v", got)
	}
}
