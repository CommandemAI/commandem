package main

import (
	"encoding/json"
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
	row := func(addr, key string, pid int) map[string]any {
		return map[string]any{"pid": pid, "lstart": "Sun Oct 25 00:00:00 2026", "project": namedBaselineProject,
			"agent": "claude", "preferenceKey": key, "address": addr, "state": "idle"}
	}
	raw, _ := json.Marshal([]map[string]any{
		row(admiralRegAddr, admiralRegKey, 4201),
		row(admiralOtherAdr, namedBaselineProject+"\x01tab-two", 4202),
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
		Name string   `json:"name"`
		IDs  []string `json:"ids"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || out.Name != "admiral" || len(out.IDs) != 1 {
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
