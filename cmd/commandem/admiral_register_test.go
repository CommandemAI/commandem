package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	admiralRegAddr  = "claude@33333333-3333-4333-8333-333333333333"
	admiralOtherAdr = "claude@44444444-4444-4444-8444-444444444444"
	admiralRegKey   = namedBaselineProject + "\x01admiral"
)

func admiralRegLedger(t *testing.T, f chatLanesFixture) {
	t.Helper()
	row := func(addr, key string, pid int, birth string) map[string]any {
		return map[string]any{"pid": pid, "lstart": birth, "project": namedBaselineProject,
			"agent": "claude", "preferenceKey": key, "address": addr, "state": "idle"}
	}
	raw, _ := json.Marshal([]map[string]any{
		// Immediate named delivery requires genuine process birth evidence.
		row(admiralRegAddr, admiralRegKey, os.Getpid(), namedBaselineBirth(t, os.Getpid())),
		row(admiralOtherAdr, namedBaselineProject+"\x01tab-two", 4202, "Sun Oct 25 00:00:00 2026"),
	})
	chatLanesWrite(t, f.ledger, raw)
}

func TestAnnounceToAdmiralNameReachesTheAdmiralChat(t *testing.T) {
	f := namedBaselineFixture(t)
	admiralRegLedger(t, f)
	// before registration the name does not exist
	if r := chatLanesRun(t, false, "announce", "--to", "@admiral", "--from", "claude", "--yes", "--json", namedBaselineProject, "hello"); r.code == 0 {
		t.Fatalf("@admiral must not resolve before the Admiral chat registers: %s", r.stdout)
	}
	r := chatLanesRun(t, false, "admiral", "register", "--chat", admiralRegAddr, "--json")
	if r.code != 0 {
		t.Fatalf("register: %d %s", r.code, r.stderr)
	}
	found := false
	for _, b := range namedCLIRegistry(t, f) {
		if b.Name == "admiral" {
			found = b.PreferenceKey == admiralRegKey
		}
		if b.Name == "alpha" && b.PreferenceKey != namedBaselineKey {
			t.Errorf("existing names must stay: %+v", b)
		}
	}
	if !found {
		t.Fatalf("admiral not bound to the Admiral tab: %+v", namedCLIRegistry(t, f))
	}
	// idempotent
	if r = chatLanesRun(t, false, "admiral", "register", "--chat", admiralRegAddr, "--json"); r.code != 0 {
		t.Fatalf("second register: %d %s", r.code, r.stderr)
	}
	r = chatLanesRun(t, false, "announce", "--to", "@admiral", "--from", "claude", "--yes", "--json", namedBaselineProject, "from an agent")
	if r.code != 0 {
		t.Fatalf("announce --to @admiral: %d %s", r.code, r.stderr)
	}
	var out struct {
		Name        string   `json:"name"`
		IDs         []string `json:"ids"`
		LiveAddress string   `json:"live_address"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || out.Name != "admiral" ||
		len(out.IDs) != 1 || out.LiveAddress != admiralRegAddr {
		t.Fatalf("announce output: %v %s", err, r.stdout)
	}
}

func TestAdmiralNameCannotBeClaimedBySecondChatOrAnAgent(t *testing.T) {
	f := namedBaselineFixture(t)
	admiralRegLedger(t, f)
	// an agent may not claim the name first, by any verb
	for _, args := range [][]string{
		{"announce", "name", "set", "admiral", admiralOtherAdr, "--json"},
		{"announce", "name", "rename", "alpha", "admiral", "--json"},
	} {
		if r := chatLanesRun(t, false, args...); r.code == 0 {
			t.Errorf("%v must be refused: %s", args, r.stdout)
		}
	}
	// a call from inside a chat lane may not register
	t.Setenv("COMMANDEM_CHAT_ADDRESS", admiralOtherAdr)
	if r := chatLanesRun(t, false, "admiral", "register", "--chat", admiralOtherAdr); r.code == 0 || !strings.Contains(r.stderr, "refused") {
		t.Errorf("register from a chat lane: %d %s", r.code, r.stderr)
	}
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "")
	if r := chatLanesRun(t, false, "admiral", "register", "--chat", admiralRegAddr); r.code != 0 {
		t.Fatalf("register: %s", r.stderr)
	}
	// a second chat cannot take the registered name
	r := chatLanesRun(t, false, "admiral", "register", "--chat", admiralOtherAdr)
	if r.code == 0 || !strings.Contains(r.stderr, "already bound") {
		t.Errorf("a second chat must not claim @admiral: %d %s", r.code, r.stderr)
	}
	for _, b := range namedCLIRegistry(t, f) {
		if b.Name == "admiral" && b.PreferenceKey != admiralRegKey {
			t.Errorf("name moved: %+v", b)
		}
	}
}

// Trigger 2026-11-28: @admiral stayed bound to the strip tab the Admiral used
// to be (tab:23) after the chat moved to its own panel namespace, so the name
// reached a dead tab and register failed "already bound" on every launch.
func TestAdmiralRegisterMovesAStaleBindingToThePanelChat(t *testing.T) {
	f := namedBaselineFixture(t)
	admiralRegLedger(t, f)
	raw, _ := json.Marshal(map[string]any{"schema_version": 1, "bindings": []map[string]any{
		{"name": "admiral", "project": namedBaselineProject, "preference_key": namedBaselineProject + "\x01tab:23", "created_at": "2026-11-27T11:21:13Z"},
		{"name": "alpha", "project": namedBaselineProject, "preference_key": namedBaselineKey, "created_at": "2026-10-25T00:00:00Z"},
	}})
	chatLanesWrite(t, filepath.Join(f.support, "announce_names.json"), raw)
	if r := chatLanesRun(t, false, "admiral", "register", "--chat", admiralRegAddr); r.code != 0 {
		t.Fatalf("register over a stale binding: %d %s", r.code, r.stderr)
	}
	got := map[string]string{}
	for _, b := range namedCLIRegistry(t, f) {
		got[b.Name] = b.PreferenceKey
	}
	if got["admiral"] != admiralRegKey || got["alpha"] != namedBaselineKey {
		t.Fatalf("bindings after register: %+v", got)
	}
	// a plain tab still cannot take the name
	if r := chatLanesRun(t, false, "admiral", "register", "--chat", admiralOtherAdr); r.code == 0 {
		t.Fatalf("a non-Admiral tab must not take @admiral: %s", r.stdout)
	}
}
