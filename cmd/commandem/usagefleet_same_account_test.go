package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func writeFleetCodexAuth(t *testing.T, home, accountID string) {
	t.Helper()
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	raw, _ := json.Marshal(map[string]any{"tokens": map[string]any{
		"id_token":     enc(map[string]any{"alg": "none"}) + "." + enc(map[string]any{"email": "someone@example.invalid"}) + ".s",
		"access_token": "ACCESS-SECRET-FLEET", "refresh_token": "REFRESH-SECRET-FLEET", "account_id": accountID}})
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "auth.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Two named Codex homes sharing an account are flagged in the fleet report; a pair
// that differs is not. The field is additive: absent when there is no duplicate.
func TestFleetUsageFlagsTwoAccountsSignedInAsTheSameAccount(t *testing.T) {
	fleetCachedTestEnv(t)
	def := os.Getenv("CODEX_HOME")
	named, err := agentaccount.Add("codex", "reg")
	if err != nil {
		t.Fatal(err)
	}
	writeFleetCodexAuth(t, def, "acct-fleet-same")
	writeFleetCodexAuth(t, named.Home, "acct-fleet-same")

	rep := readFleetUsageNoProbe(time.Now())
	rep.SameAccount = fleetSameAccount()
	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if json.Unmarshal(raw, &wire) != nil || wire["same_account"] == nil {
		t.Fatalf("same_account missing from the fleet JSON: %s", raw)
	}
	var groups []struct {
		Provider    string   `json:"provider"`
		Accounts    []string `json:"accounts"`
		Fingerprint string   `json:"fingerprint"`
		OwnerStep   string   `json:"owner_step"`
	}
	if err := json.Unmarshal(wire["same_account"], &groups); err != nil || len(groups) != 1 {
		t.Fatalf("want one group: %s %v", wire["same_account"], err)
	}
	g := groups[0]
	if g.Provider != "codex" || len(g.Accounts) != 2 || g.Accounts[0] != "default" || g.Accounts[1] != "reg" || g.Fingerprint == "" || g.OwnerStep == "" {
		t.Fatalf("wrong group: %+v", g)
	}
	for _, secret := range []string{"acct-fleet-same", "ACCESS-SECRET-FLEET", "REFRESH-SECRET-FLEET", "someone@example.invalid"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("fleet JSON leaks %q", secret)
		}
	}
	// The established keys stay (frozen shape).
	for _, key := range []string{"rows", "schema_version", "cache"} {
		if wire[key] == nil {
			t.Fatalf("frozen key %q missing: %s", key, raw)
		}
	}
}

func TestFleetUsageOmitsSameAccountWhenAccountsDiffer(t *testing.T) {
	fleetCachedTestEnv(t)
	def := os.Getenv("CODEX_HOME")
	named, err := agentaccount.Add("codex", "reg")
	if err != nil {
		t.Fatal(err)
	}
	writeFleetCodexAuth(t, def, "acct-fleet-one")
	writeFleetCodexAuth(t, named.Home, "acct-fleet-two")
	rep := readFleetUsageNoProbe(time.Now())
	rep.SameAccount = fleetSameAccount()
	raw, _ := json.Marshal(rep)
	if strings.Contains(string(raw), "same_account") {
		t.Fatalf("distinct accounts must not add the field: %s", raw)
	}
}

func TestFleetUsageTextNamesTheDuplicateAndTheOwnerStep(t *testing.T) {
	rep := fleetUsageReport{SameAccount: []agentaccount.SameAccountGroup{{
		Provider: "codex", Accounts: []string{"default", "reg"}, Fingerprint: "abc123def456", OwnerStep: "Sign reg in as its own account (x).",
	}}}
	out := sameAccountStdout(t, func() { printFleetUsage(rep, time.Now()) })
	if !strings.Contains(out, "same account") || !strings.Contains(out, "codex/default") || !strings.Contains(out, "codex/reg") || !strings.Contains(out, "Sign reg in as its own account") {
		t.Fatalf("text output must name both accounts and the owner step: %q", out)
	}
}

func sameAccountStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	fn()
	os.Stdout = old
	_ = w.Close()
	return <-done
}
