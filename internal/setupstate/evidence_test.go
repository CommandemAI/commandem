package setupstate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSetupLastUseOppositeProfileDiscriminator(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	evidence := []UseEvidence{{Agent: "codex", Account: "work", AccountSource: "flag", At: now.Add(-2 * time.Minute), Success: true}, {Agent: "codex", Account: "personal", AccountSource: "flag", At: now.Add(-time.Minute), AuthFailed: true}}
	reducer := LastUse
	// TEST-ONLY intentional counter-instrument. A baseline run using this
	// provider-wide mistake MUST fail the exact-profile admission assertion.
	if os.Getenv("COMMANDEM_SETUP_TEST_PROVIDER_ONLY") == "1" {
		reducer = func(agent, account string, items []UseEvidence, now time.Time) LastUseEvidence {
			copy := append([]UseEvidence(nil), items...)
			for i := range copy {
				copy[i].Account = account
			}
			return LastUse(agent, account, copy, now)
		}
	}
	got := reducer("codex", "work", evidence, now)
	if got.State != "ok" || got.LastOKAt == nil || !got.LastOKAt.Equal(evidence[0].At) {
		t.Fatalf("opposite profile contaminated target: state=%s", got.State)
	}
}
func TestSetupLastUseEvidenceRules(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	ok := UseEvidence{Agent: "codex", Account: "work", AccountSource: "flag", At: now.Add(-time.Hour), Success: true}
	failed := UseEvidence{Agent: "codex", Account: "work", AccountSource: "flag", At: now.Add(-time.Minute), AuthFailed: true}
	for _, tc := range []struct {
		name  string
		items []UseEvidence
		state string
		hasOK bool
	}{
		{"no evidence", nil, "unknown", false},
		{"healthy", []UseEvidence{ok}, "ok", true},
		{"latest exact auth failure", []UseEvidence{failed, ok}, "auth_failed", true},
		{"newer success", []UseEvidence{failed, {Agent: "codex", Account: "work", AccountSource: "flag", At: now, Success: true}}, "ok", true},
		{"legacy unbound", []UseEvidence{{Agent: "codex", Account: "", At: now, AuthFailed: true}}, "unknown", false},
		{"other agent", []UseEvidence{{Agent: "claude", Account: "work", AccountSource: "flag", At: now, AuthFailed: true}}, "unknown", false},
		{"future", []UseEvidence{{Agent: "codex", Account: "work", AccountSource: "flag", At: now.Add(time.Second), Success: true}}, "unknown", false},
		{"zero", []UseEvidence{{Agent: "codex", Account: "work", AccountSource: "flag", Success: true}}, "unknown", false},
		{"contradictory tie", []UseEvidence{failed, {Agent: "codex", Account: "work", AccountSource: "flag", At: failed.At, Success: true}}, "ambiguous", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := LastUse("codex", "work", tc.items, now)
			if got.State != tc.state || (got.LastOKAt != nil) != tc.hasOK {
				t.Fatalf("state=%s hasOK=%v", got.State, got.LastOKAt != nil)
			}
		})
	}
}
func TestSetupReceiptReaderBoundsAndReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipts.jsonl")
	data := []byte("{\"agent\":\"codex\",\"account\":\"work\",\"account_source\":\"flag\",\"reason\":\"done\",\"finished_at\":\"2026-10-17T12:00:00Z\",\"task\":\"private@example.invalid\"}\n" +
		"not-json\n{\"agent\":\"codex\",\"account\":\"personal\",\"account_source\":\"flag\",\"reason\":\"invalid api key sk-ant-PRIVATE\",\"finished_at\":\"2026-10-17T12:00:01Z\"}\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	got := ReadReceiptEvidence(path)
	if len(got) != 2 || !got[0].Success || !got[1].AuthFailed || got[1].Account != "personal" {
		t.Fatalf("normalized count=%d", len(got))
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(data) {
		t.Fatal("receipt journal mutated")
	}
	if got := ReadReceiptEvidence(path + "missing"); len(got) != 0 {
		t.Fatal("missing evidence invented")
	}
	if err := os.WriteFile(path, make([]byte, (4<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if len(ReadReceiptEvidence(path)) != 0 {
		t.Fatal("oversized file admitted")
	}
}

func TestSetupLastUseAccountSourceAttribution(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		account, source string
		known           bool
	}{
		{"work", "flag", true}, {"work", "role", true}, {"work", "stored", true}, {"default", "default", true},
		{"work", "env", true}, {"env", "env", false}, {"default", "env", false}, {"work", "default", false},
		{"work", "", false}, {"work", "future", false}, {"", "flag", false},
	} {
		t.Run(tc.account+"/"+tc.source, func(t *testing.T) {
			got := LastUse("codex", tc.account, []UseEvidence{{Agent: "codex", Account: tc.account, AccountSource: tc.source, At: now, Success: true}}, now)
			if (got.State == "ok") != tc.known {
				t.Fatalf("source attribution became %s", got.State)
			}
		})
	}
}

func TestSetupReceiptReaderIncludesArchives(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "receipts.jsonl")
	row := func(acct, at string) string {
		return `{"agent":"codex","account":"` + acct + `","account_source":"flag","reason":"done","finished_at":"` + at + `"}` + "\n"
	}
	os.WriteFile(path, []byte(row("live", "2026-11-12T10:00:00Z")), 0600)
	os.WriteFile(path+".archive-20261112T121901.000000000-1", []byte(row("old1", "2026-11-01T10:00:00Z")+row("old2", "2026-11-02T10:00:00Z")), 0600)
	bad := []byte("garbage\n")
	os.WriteFile(path+".archive-20261101T000000.000000000-2", bad, 0600)
	got := ReadReceiptEvidence(path)
	if len(got) != 3 || got[0].Account != "old1" || got[2].Account != "live" {
		t.Fatalf("archives not joined oldest-first: %+v", got)
	}
	if after, _ := os.ReadFile(path + ".archive-20261101T000000.000000000-2"); string(after) != string(bad) {
		t.Fatal("corrupt archive modified")
	}
}
