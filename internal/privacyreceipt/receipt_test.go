package privacyreceipt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// skipIfRoot skips a permission-based negative test when running as root
// (or another uid that bypasses normal file permission checks), since the
// underlying os call would then unexpectedly succeed.
func skipIfRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("skipping permission-based test: running as root bypasses file mode checks")
	}
}

func TestContentFreeReceiptIsPrivateAndBounded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	for i := 0; i < maxRecords+7; i++ {
		if err := Append(Receipt{DecisionID: "d", Provider: "claude", Account: "default",
			Classification: "internal", Posture: "unknown", Decision: "block", Rule: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Recent(maxRecords + 10)
	if err != nil || len(got) != maxRecords {
		t.Fatalf("Recent = %d, %v", len(got), err)
	}
	info, err := os.Stat(filepath.Join(home, "privacy_receipts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("receipt mode = %o, want 600", info.Mode().Perm())
	}
}

func TestNewID(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 200; i++ {
		id := NewID()
		if !strings.HasPrefix(id, "pr-") {
			t.Fatalf("NewID() = %q, want pr- prefix", id)
		}
		hexPart := strings.TrimPrefix(id, "pr-")
		if len(hexPart) != 24 {
			t.Fatalf("NewID() hex part = %q (len %d), want len 24 (12 bytes hex)", hexPart, len(hexPart))
		}
		if seen[id] {
			t.Fatalf("NewID() produced duplicate id %q across %d calls", id, i)
		}
		seen[id] = true
	}
}

func TestDigestFindingsEmpty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	out, err := DigestFindings(nil)
	if err != nil {
		t.Fatalf("DigestFindings(nil) error: %v", err)
	}
	if out == nil || len(out) != 0 {
		t.Fatalf("DigestFindings(nil) = %#v, want empty non-nil slice", out)
	}
	// An empty slice must not even touch the salt file.
	if _, err := os.Stat(filepath.Join(home, "privacy_receipt_salt")); !os.IsNotExist(err) {
		t.Fatalf("DigestFindings(nil) unexpectedly created a salt file: err=%v", err)
	}

	out2, err := DigestFindings([]privacy.Finding{})
	if err != nil {
		t.Fatalf("DigestFindings([]) error: %v", err)
	}
	if len(out2) != 0 {
		t.Fatalf("DigestFindings([]) = %#v, want empty", out2)
	}
}

func TestDigestFindingsDeterministicAndSensitive(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	findings := []privacy.Finding{
		{Category: "pii", Kind: "email", Path: "a.go", Line: 10},
		{Category: "secret", Kind: "api_key", Path: "b.go", Line: 20},
	}

	first, err := DigestFindings(findings)
	if err != nil {
		t.Fatalf("DigestFindings error: %v", err)
	}
	if len(first) != 2 {
		t.Fatalf("DigestFindings len = %d, want 2", len(first))
	}
	for _, d := range first {
		if len(d) != 24 {
			t.Fatalf("digest %q has len %d, want 24 (12 bytes hex)", d, len(d))
		}
	}
	if !sort.StringsAreSorted(first) {
		t.Fatalf("DigestFindings output not sorted: %v", first)
	}

	// Same findings, called again (reusing the persisted salt): identical digests.
	second, err := DigestFindings(findings)
	if err != nil {
		t.Fatalf("DigestFindings (second call) error: %v", err)
	}
	if !equalStringSlices(first, second) {
		t.Fatalf("DigestFindings not deterministic: first=%v second=%v", first, second)
	}

	// Same findings, different input order: the sorted output must match.
	reordered := []privacy.Finding{findings[1], findings[0]}
	third, err := DigestFindings(reordered)
	if err != nil {
		t.Fatalf("DigestFindings (reordered) error: %v", err)
	}
	if !equalStringSlices(first, third) {
		t.Fatalf("DigestFindings sensitive to input order: first=%v third=%v", first, third)
	}

	// A different finding set must produce a different digest set.
	changed := []privacy.Finding{
		{Category: "pii", Kind: "email", Path: "a.go", Line: 11}, // line differs
		{Category: "secret", Kind: "api_key", Path: "b.go", Line: 20},
	}
	fourth, err := DigestFindings(changed)
	if err != nil {
		t.Fatalf("DigestFindings (changed) error: %v", err)
	}
	if equalStringSlices(first, fourth) {
		t.Fatalf("DigestFindings did not change for a different finding: %v", fourth)
	}
}

func TestDigestFindingsSaltPersistsAndIsPrivate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	findings := []privacy.Finding{{Category: "pii", Kind: "email", Path: "a.go", Line: 10}}
	if _, err := DigestFindings(findings); err != nil {
		t.Fatalf("DigestFindings error: %v", err)
	}
	saltPath := filepath.Join(home, "privacy_receipt_salt")
	info, err := os.Stat(saltPath)
	if err != nil {
		t.Fatalf("expected salt file to be created: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("salt file mode = %o, want 600", info.Mode().Perm())
	}
	saltBytes, err := os.ReadFile(saltPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(saltBytes) != 32 {
		t.Fatalf("salt length = %d, want 32", len(saltBytes))
	}
}

func TestDigestFindingsDifferentInstallationsDiffer(t *testing.T) {
	findings := []privacy.Finding{{Category: "pii", Kind: "email", Path: "a.go", Line: 10}}

	home1 := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home1)
	d1, err := DigestFindings(findings)
	if err != nil {
		t.Fatal(err)
	}

	home2 := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home2)
	d2, err := DigestFindings(findings)
	if err != nil {
		t.Fatal(err)
	}

	if equalStringSlices(d1, d2) {
		t.Fatalf("identical findings under two installations (different salts) produced the same digest: %v", d1)
	}
}

func TestAppendDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	if err := Append(Receipt{Provider: "claude", Account: "default", Classification: "internal",
		Posture: "unknown", Decision: "block", Rule: "test"}); err != nil {
		t.Fatal(err)
	}
	got, err := Recent(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("Recent(1) = %d records, want 1", len(got))
	}
	r := got[0]
	if r.SchemaVersion != 1 {
		t.Errorf("SchemaVersion = %d, want 1", r.SchemaVersion)
	}
	if r.DecisionID == "" {
		t.Errorf("DecisionID left empty, want auto-generated")
	}
	if r.Timestamp.IsZero() {
		t.Errorf("Timestamp left zero, want auto-stamped")
	}
	if r.TriggerKind != "provider_launch" {
		t.Errorf("TriggerKind = %q, want provider_launch default", r.TriggerKind)
	}
	if r.Retention != "standard" {
		t.Errorf("Retention = %q, want standard default", r.Retention)
	}
	if r.Egress != "provider_cloud" {
		t.Errorf("Egress = %q, want provider_cloud default for provider claude", r.Egress)
	}
}

func TestAppendEgressDefaultLocalProviders(t *testing.T) {
	for _, provider := range []string{"local", "apple"} {
		t.Run(provider, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("COMMANDEM_HOME", home)
			if err := Append(Receipt{Provider: provider, Account: "default", Classification: "internal",
				Posture: "unknown", Decision: "allow", Rule: "test"}); err != nil {
				t.Fatal(err)
			}
			got, err := Recent(1)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("Recent(1) = %d records, want 1", len(got))
			}
			if got[0].Egress != "local_only" {
				t.Errorf("Egress = %q, want local_only for provider %q", got[0].Egress, provider)
			}
		})
	}
}

func TestAppendDoesNotOverrideExplicitFields(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	explicitTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	r := Receipt{
		DecisionID:     "explicit-id",
		Timestamp:      explicitTime,
		TriggerKind:    "manual_check",
		Retention:      "ephemeral",
		Egress:         "local_only",
		Provider:       "claude", // would default to provider_cloud if Egress were unset
		Account:        "default",
		Classification: "internal",
		Posture:        "unknown",
		Decision:       "allow",
		Rule:           "test",
		FindingCounts:  map[string]int{"secret": 2},
	}
	if err := Append(r); err != nil {
		t.Fatal(err)
	}
	got, err := Recent(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("Recent(1) = %d records, want 1", len(got))
	}
	gotR := got[0]
	if gotR.DecisionID != "explicit-id" {
		t.Errorf("DecisionID = %q, want explicit-id preserved", gotR.DecisionID)
	}
	if !gotR.Timestamp.Equal(explicitTime) {
		t.Errorf("Timestamp = %v, want preserved %v", gotR.Timestamp, explicitTime)
	}
	if gotR.TriggerKind != "manual_check" {
		t.Errorf("TriggerKind = %q, want manual_check preserved", gotR.TriggerKind)
	}
	if gotR.Retention != "ephemeral" {
		t.Errorf("Retention = %q, want ephemeral preserved", gotR.Retention)
	}
	if gotR.Egress != "local_only" {
		t.Errorf("Egress = %q, want local_only preserved (not re-derived)", gotR.Egress)
	}
	if gotR.FindingCounts["secret"] != 2 {
		t.Errorf("FindingCounts = %v, want secret:2 preserved", gotR.FindingCounts)
	}
}

func TestRecentNonPositiveN(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	if err := Append(Receipt{Provider: "claude", Account: "default", Classification: "internal",
		Posture: "unknown", Decision: "allow", Rule: "test"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, -1, -100} {
		got, err := Recent(n)
		if err != nil {
			t.Fatalf("Recent(%d) error: %v", n, err)
		}
		if len(got) != 0 {
			t.Fatalf("Recent(%d) = %d records, want 0", n, len(got))
		}
	}
}

func TestRecentNoFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	got, err := Recent(10)
	if err != nil {
		t.Fatalf("Recent on missing file: error %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Recent on missing file = %d records, want 0", len(got))
	}
}

// TestRecentOrdersByTimestampNotFilePosition proves the real, observed
// behavior: Recent takes the last n LINES by file position, then sorts
// that slice by Timestamp ascending (oldest first) -- it does not trust
// append order to already be chronological.
func TestRecentOrdersByTimestampNotFilePosition(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)

	// Appended out of chronological order on purpose.
	for _, pair := range []struct {
		id string
		ts time.Time
	}{
		{"second", t2},
		{"third", t3},
		{"first", t1},
	} {
		if err := Append(Receipt{DecisionID: pair.id, Timestamp: pair.ts, Provider: "claude",
			Account: "default", Classification: "internal", Posture: "unknown",
			Decision: "allow", Rule: "test"}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Recent(3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("Recent(3) = %d records, want 3", len(got))
	}
	wantOrder := []string{"first", "second", "third"}
	for i, want := range wantOrder {
		if got[i].DecisionID != want {
			t.Fatalf("Recent order[%d] = %q, want %q (full: %v)", i, got[i].DecisionID, want, decisionIDs(got))
		}
	}
}

// TestRecentNLimitTakesTailOfFile proves Recent(n) with n smaller than the
// number of stored records returns the LAST n appended (not the first n).
func TestRecentNLimitTakesTailOfFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	for i := 1; i <= 5; i++ {
		ts := time.Date(2026, 1, i, 0, 0, 0, 0, time.UTC)
		if err := Append(Receipt{DecisionID: "r" + itoa(i), Timestamp: ts, Provider: "claude",
			Account: "default", Classification: "internal", Posture: "unknown",
			Decision: "allow", Rule: "test"}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Recent(3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("Recent(3) = %d records, want 3", len(got))
	}
	want := []string{"r3", "r4", "r5"}
	for i, w := range want {
		if got[i].DecisionID != w {
			t.Fatalf("Recent(3) order[%d] = %q, want %q (full: %v)", i, got[i].DecisionID, w, decisionIDs(got))
		}
	}
}

// TestRecentSkipsCorruptLines proves the real behavior of a corrupt/partial
// trailing line in the JSONL file: Recent silently skips any line that
// fails to unmarshal and still returns the valid records around it, rather
// than erroring the whole read.
func TestRecentSkipsCorruptLines(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	valid1, err := json.Marshal(Receipt{DecisionID: "good-1",
		Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Provider:  "claude", Account: "default", Classification: "internal",
		Posture: "unknown", Decision: "allow", Rule: "test"})
	if err != nil {
		t.Fatal(err)
	}
	valid2, err := json.Marshal(Receipt{DecisionID: "good-2",
		Timestamp: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		Provider:  "claude", Account: "default", Classification: "internal",
		Posture: "unknown", Decision: "allow", Rule: "test"})
	if err != nil {
		t.Fatal(err)
	}

	var buf strings.Builder
	buf.Write(valid1)
	buf.WriteByte('\n')
	buf.WriteString(`{not valid json`) // corrupt/partial trailing-style line
	buf.WriteByte('\n')
	buf.Write(valid2)
	buf.WriteByte('\n')

	receiptsPath := filepath.Join(home, "privacy_receipts.jsonl")
	if err := os.WriteFile(receiptsPath, []byte(buf.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := Recent(10)
	if err != nil {
		t.Fatalf("Recent should skip the corrupt line rather than error, got: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Recent = %d records, want 2 (corrupt line skipped): %v", len(got), decisionIDs(got))
	}
	if got[0].DecisionID != "good-1" || got[1].DecisionID != "good-2" {
		t.Fatalf("Recent = %v, want [good-1 good-2]", decisionIDs(got))
	}
}

func TestDataPathHonorsPrivacyReceiptHomeOverride(t *testing.T) {
	// Point COMMANDEM_HOME somewhere that must NOT be used once the more
	// specific override is set.
	wrongHome := t.TempDir()
	t.Setenv("COMMANDEM_HOME", wrongHome)
	rightHome := t.TempDir()
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", rightHome)

	if err := Append(Receipt{Provider: "claude", Account: "default", Classification: "internal",
		Posture: "unknown", Decision: "allow", Rule: "test"}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(rightHome, "privacy_receipts.jsonl")); err != nil {
		t.Fatalf("expected receipts file under COMMANDEM_PRIVACY_RECEIPT_HOME override: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wrongHome, "privacy_receipts.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("receipts file leaked into COMMANDEM_HOME despite the override being set: err=%v", err)
	}

	got, err := Recent(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("Recent via override = %d records, want 1", len(got))
	}
}

// TestRecentReadFileErrorPropagates proves Recent returns the underlying
// error (rather than treating it as "no receipts") when the file exists
// but cannot be read for a reason other than os.IsNotExist.
func TestRecentReadFileErrorPropagates(t *testing.T) {
	skipIfRoot(t)
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	if err := Append(Receipt{Provider: "claude", Account: "default", Classification: "internal",
		Posture: "unknown", Decision: "allow", Rule: "test"}); err != nil {
		t.Fatal(err)
	}
	receiptsPath := filepath.Join(home, "privacy_receipts.jsonl")
	if err := os.Chmod(receiptsPath, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(receiptsPath, 0o600) // restore so TempDir cleanup can remove it

	if _, err := Recent(10); err == nil {
		t.Fatal("Recent on an unreadable file should return the read error, got nil")
	}
}

// TestDigestFindingsSaltWriteErrorPropagates proves DigestFindings surfaces
// a failure to persist the newly generated salt (rather than silently
// proceeding with an unsaved salt).
func TestDigestFindingsSaltWriteErrorPropagates(t *testing.T) {
	skipIfRoot(t)
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	if err := os.Chmod(home, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(home, 0o700) // restore so TempDir cleanup can remove it

	_, err := DigestFindings([]privacy.Finding{{Category: "pii", Kind: "email", Path: "a.go", Line: 10}})
	if err == nil {
		t.Fatal("DigestFindings with an unwritable support dir should fail to persist the salt, got nil error")
	}
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func decisionIDs(rs []Receipt) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.DecisionID
	}
	return out
}

func itoa(n int) string {
	return string(rune('0' + n))
}

// Evidence 2026-11-13: 500 rows spanned ~15 h, so allow-row traffic evicted
// every refusal. Retention is capped per class so a refusal outlives the noise.
func TestRefusalsSurviveAllowRowTraffic(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for i := 0; i < 3; i++ {
		if err := Append(Receipt{DecisionID: "refusal", Provider: "claude", Account: "default",
			Classification: "internal", Posture: "unknown", Decision: "require_ack", Rule: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < maxRecords*2; i++ {
		if err := Append(Receipt{DecisionID: "allow", Provider: "claude", Account: "default",
			Classification: "internal", Posture: "unknown", Decision: "allow", Rule: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Recent(10 * maxRecords)
	if err != nil {
		t.Fatal(err)
	}
	refusals, allows := 0, 0
	for _, r := range got {
		if r.Decision == "allow" {
			allows++
		} else {
			refusals++
		}
	}
	if refusals != 3 || allows != maxRecords {
		t.Fatalf("refusals=%d allows=%d, want 3 and %d", refusals, allows, maxRecords)
	}
}

func TestReceiptCarriesAuthorshipAdditively(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := Append(Receipt{Provider: "claude", Decision: "allow", Rule: "r", TriggerKind: "chat_turn",
		Authorship: "owner_composed", Labelled: true, RuleSource: "default"}); err != nil {
		t.Fatal(err)
	}
	got, _ := Recent(1)
	if len(got) != 1 || got[0].TriggerKind != "chat_turn" || got[0].Authorship != "owner_composed" || !got[0].Labelled {
		t.Fatalf("receipt lost the new fields: %+v", got)
	}
	if got[0].SchemaVersion != 1 {
		t.Fatalf("schema must stay 1, got %d", got[0].SchemaVersion)
	}
}
