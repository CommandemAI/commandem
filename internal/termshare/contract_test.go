package termshare

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func vocabFixture(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]json.RawMessage
	if err := json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture
}

// The terminal vocabulary crosses Go and Swift. contract/vocab.json is the
// source; TerminalVocabTests asserts the same keys on the Swift side.
func TestTerminalVocabMatchesContract(t *testing.T) {
	fixture := vocabFixture(t)
	cases := map[string][]string{
		"terminal_origins":            Origins,
		"terminal_integration_states": IntegrationStates,
		"terminal_mark_kinds":         MarkKinds,
		"terminal_request_kinds":      RequestKinds,
		"terminal_request_outcomes":   RequestOutcomes,
		"terminal_check_actions":      CheckActions,
		"terminal_access_kinds":       AccessKinds,
		"terminal_access_results":     AccessResults,
		"terminal_allow_reasons":      AllowReasons,
		"terminal_refusal_reasons":    RefusalReasons,
		"terminal_check_reasons":      CheckReasons,
	}
	for key, actual := range cases {
		raw, ok := fixture[key]
		if !ok {
			t.Fatalf("%s missing from contract/vocab.json", key)
		}
		var want []string
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		got := append([]string(nil), actual...)
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s drift: got=%v want=%v", key, got, want)
		}
	}
}

// The app (Swift) writes the outcome file; this golden is what it writes and
// what the Go side must decode.
func TestOutcomeGoldenDecodes(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "contract", "terminal-request-outcome-golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var o RequestOutcome
	if err := json.Unmarshal(body, &o); err != nil {
		t.Fatal(err)
	}
	if o.SchemaVersion != 1 || !strings.HasPrefix(o.ID, "tr-") || len(o.ID) != 27 || o.Source != "macos_app" || !contains(RequestOutcomes, o.Outcome) || o.DecidedAt == "" ||
		!regexp.MustCompile(`^[a-f0-9]{24}$`).MatchString(o.Tab) || !contains(AllowReasons, o.Reason) {
		t.Fatalf("golden outcome does not match the contract: %+v", o)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Receipts are content-free: feed text through the receipt path and assert
// no fragment of it reaches the file.
func TestAccessLogIsContentFree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "s"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "s"))
	secret := "export TOKEN=sk-live-ABCDEF123456 && rm -rf /tmp/needle-phrase"
	a := NewAccess(AccessRead, "Commandem", "tab-1", "owner", secret)
	a.Requester = Requester{Agent: "claude", Lane: "claude-6", Via: "cli", Verified: true}
	a.Result = ResultServed
	a.Unattended = true
	a.Reason = "full_mode_auto"
	if err := AppendAccess(a); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(AccessPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{"sk-live", "ABCDEF123456", "needle-phrase", "rm -rf", "TOKEN="} {
		if strings.Contains(string(body), frag) {
			t.Fatalf("access log leaked %q: %s", frag, body)
		}
	}
	var row Access
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(body))), &row); err != nil {
		t.Fatal(err)
	}
	if row.Bytes != len(secret) || row.Lines != 1 || len(row.SHA256) != 64 || row.SchemaVersion != 1 || !row.Unattended || row.Reason != "full_mode_auto" || row.At == "" {
		t.Fatalf("row=%+v", row)
	}
	if fi, _ := os.Stat(AccessPath()); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	// Free text in a reason is refused, not written.
	bad := a
	bad.Reason = secret
	if err := AppendAccess(bad); err == nil {
		t.Fatal("a free-text reason must be refused")
	}
	bad = a
	bad.Kind = "bogus"
	if err := AppendAccess(bad); err == nil {
		t.Fatal("an unknown kind must be refused")
	}
}

func TestAccessLogIsCapped(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "s"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "s"))
	a := NewAccess(AccessList, "P", "", "", "")
	a.Result = ResultServed
	for i := 0; i < AccessCap+3; i++ {
		if err := AppendAccess(a); err != nil {
			t.Fatal(err)
		}
	}
	body, _ := os.ReadFile(AccessPath())
	if n := strings.Count(string(body), "\n"); n != AccessCap {
		t.Fatalf("lines=%d want %d", n, AccessCap)
	}
}
