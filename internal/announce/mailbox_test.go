package announce

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stageFixture(t *testing.T, id string) NamedRecord {
	t.Helper()
	n, err := StageNamed("planner", Record{ID: id, Project: "Fixture", To: "@planner", Message: "synthetic private note", From: "codex@11111111-1111-4111-8111-111111111111", Options: []string{"continue", "pause"}}, namedNow())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestNamedMailboxStoresImmutableBindingSeparately(t *testing.T) {
	dir := namedFixture(t)
	b := bindFixture(t, "planner")
	n := stageFixture(t, "note-1")
	if n.Project != b.Project || n.PreferenceKey != b.PreferenceKey || !n.ExpiresAt.Equal(namedNow().Add(7*24*time.Hour)) || n.Outcome != OutcomeStored {
		t.Fatalf("binding not captured: %+v", n)
	}
	got, err := ListNamed()
	if err != nil || len(got) != 1 || got[0].Message != n.Message {
		t.Fatalf("stored notes %+v/%v", got, err)
	}
	legacy, err := List()
	if err != nil || len(legacy) != 0 {
		t.Fatalf("named note leaked to legacy stage: %+v/%v", legacy, err)
	}
	if _, err = os.Lstat(filepath.Join(dir, "announce")); !os.IsNotExist(err) {
		t.Fatal("legacy stage was created")
	}
	info, _ := os.Stat(filepath.Join(NamedDir(), n.ID+".json"))
	directory, _ := os.Stat(NamedDir())
	if info.Mode().Perm() != 0o600 || directory.Mode().Perm() != 0o700 {
		t.Fatal("named payload/store permissions are not private")
	}
	// No startup address is captured: replacement address B can be bound by
	// the app later, while the stored tab identity remains unchanged.
	if n.RecipientAddress != "" {
		t.Fatal("stored note unexpectedly captured an instance address")
	}
}

func TestNamedMailboxUnknownNameAndConflictRefuseWithoutStage(t *testing.T) {
	dir := namedFixture(t)
	if _, err := StageNamed("missing", Record{ID: "n", Message: "note"}, namedNow()); err == nil {
		t.Fatal("unknown name staged")
	}
	bindFixture(t, "planner")
	for _, r := range []Record{{ID: "n", Project: "Other", Message: "note"}, {ID: "n", To: "codex", Message: "note"}, {ID: "n", Draft: true, Message: "note"}, {ID: "../x", Message: "note"}, {ID: "n", Message: ""}, {ID: "n", Message: strings.Repeat("x", MaxNamedMessageBytes+1)}, {ID: "n", Message: "note", From: "@sender"}} {
		if _, err := StageNamed("planner", r, namedNow()); err == nil {
			t.Errorf("invalid note admitted: %+v", r)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "announce_named")); !os.IsNotExist(err) {
		t.Fatal("invalid records created mailbox")
	}
}

func TestNamedMailboxDuplicateIDDoesNotOverwrite(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	n := stageFixture(t, "same")
	path := filepath.Join(NamedDir(), n.ID+".json")
	before, _ := os.ReadFile(path)
	if _, err := StageNamed("planner", Record{ID: "same", Message: "replacement"}, namedNow()); err == nil {
		t.Fatal("duplicate ID admitted")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("duplicate ID overwrote original body")
	}
}

func TestNamedMailboxHistoryStoredExpiryIsContentFreeReadOnly(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	n := stageFixture(t, "pending")
	path := filepath.Join(NamedDir(), n.ID+".json")
	before, _ := os.ReadFile(path)
	for _, tc := range []struct {
		now      time.Time
		outcome  Outcome
		resolved time.Time
	}{
		{namedNow(), OutcomeStored, namedNow()},
		{n.ExpiresAt.Add(-time.Nanosecond), OutcomeStored, namedNow()},
		{n.ExpiresAt, OutcomeExpired, n.ExpiresAt},
	} {
		receipts, err := NamedReceipts(tc.now)
		if err != nil || len(receipts) != 1 || receipts[0].Outcome != tc.outcome || !receipts[0].ResolvedAt.Equal(tc.resolved) {
			t.Fatalf("history %+v/%v", receipts, err)
		}
		data, _ := json.Marshal(receipts)
		if bytes.Contains(data, []byte(n.Message)) || bytes.Contains(data, []byte(`"options"`)) {
			t.Fatal("history exposed stored content")
		}
		if receipts[0].LaneName != "planner" || receipts[0].To != "@planner" {
			t.Fatal("history lost named destination")
		}
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("history mutated expired offline note")
	}
}

func TestNamedMailboxDeliveredAndExpiredTerminalValidation(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	stored := stageFixture(t, "n")
	resolved := namedNow().Add(time.Minute)
	delivered := stored
	delivered.Outcome = OutcomeDelivered
	delivered.Message = ""
	delivered.Options = nil
	delivered.ResolvedAt = &resolved
	delivered.RecipientAddress = "codex@22222222-2222-4222-8222-222222222222"
	if err := ValidateNamedRecord(delivered); err != nil {
		t.Fatal(err)
	}
	beforeCreation := stored.CreatedAt.Add(-time.Millisecond)
	for _, bad := range []NamedRecord{storedTerminalBody(delivered, "private"), func() NamedRecord { x := delivered; x.RecipientAddress = "codex"; return x }(), func() NamedRecord { x := delivered; x.ResolvedAt = &beforeCreation; return x }()} {
		if ValidateNamedRecord(bad) == nil {
			t.Fatal("invalid terminal admitted")
		}
	}
	putNamedJSON(t, filepath.Join(NamedDir(), stored.ID+".json"), delivered)
	receipts, err := NamedReceipts(resolved)
	if err != nil || len(receipts) != 1 || receipts[0].MatchingLanes != 1 || receipts[0].Outcome != OutcomeDelivered {
		t.Fatalf("delivered history %+v/%v", receipts, err)
	}
	expired := stored
	expired.Message = ""
	expired.Options = nil
	expired.Outcome = OutcomeExpired
	expired.ResolvedAt = &stored.ExpiresAt
	if err := ValidateNamedRecord(expired); err != nil {
		t.Fatal(err)
	}
	expired.RecipientAddress = delivered.RecipientAddress
	if ValidateNamedRecord(expired) == nil {
		t.Fatal("expired recipient admitted")
	}
}

func storedTerminalBody(n NamedRecord, message string) NamedRecord { n.Message = message; return n }

func TestNamedMailboxMalformedAndSymlinkPreserveSiblings(t *testing.T) {
	dir := namedFixture(t)
	bindFixture(t, "planner")
	n := stageFixture(t, "healthy")
	healthyPath := filepath.Join(NamedDir(), n.ID+".json")
	before, _ := os.ReadFile(healthyPath)
	badPath := filepath.Join(NamedDir(), "bad.json")
	if err := os.WriteFile(badPath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ListNamed(); err == nil {
		t.Fatal("malformed note silently admitted")
	}
	if _, err := StageNamed("planner", Record{ID: "new", Message: "note"}, namedNow()); err == nil {
		t.Fatal("malformed store was overwritten")
	}
	after, _ := os.ReadFile(healthyPath)
	if !bytes.Equal(before, after) {
		t.Fatal("healthy sibling changed")
	}
	if err := os.Remove(badPath); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "outside.json")
	putNamedJSON(t, target, n)
	if err := os.Symlink(target, badPath); err != nil {
		t.Fatal(err)
	}
	if _, err := ListNamed(); err == nil {
		t.Fatal("named leaf symlink followed")
	}
}

func TestNamedMailboxStoredAndTotalCapacity(t *testing.T) {
	namedFixture(t)
	bindFixture(t, "planner")
	n := stageFixture(t, "capacity-0")
	for i := 1; i < MaxNamedStored; i++ {
		n.ID = fmt.Sprintf("capacity-%d", i)
		putNamedJSON(t, filepath.Join(NamedDir(), n.ID+".json"), n)
	}
	if _, err := StageNamed("planner", Record{ID: "overflow", Message: "note"}, namedNow()); err == nil {
		t.Fatal("stored capacity ignored")
	}
	// Expired pending notes stop counting against the live stored cap but
	// remain physically present and bounded by the independent total cap.
	if _, err := StageNamed("planner", Record{ID: "new-era", Message: "note"}, namedNow().Add(NamedTTL)); err != nil {
		t.Fatal(err)
	}
	for i := MaxNamedStored + 1; i < MaxNamedRecords; i++ {
		n.ID = fmt.Sprintf("capacity-%d", i)
		putNamedJSON(t, filepath.Join(NamedDir(), n.ID+".json"), n)
	}
	if _, err := StageNamed("planner", Record{ID: "all-overflow", Message: "note"}, namedNow().Add(NamedTTL)); err == nil {
		t.Fatal("total capacity ignored")
	}
}

func TestNamedReceiptExtensionDoesNotChangeLegacyValidation(t *testing.T) {
	base := Receipt{SchemaVersion: ReceiptSchemaVersion, ID: "named", Project: "Fixture", LaneName: "planner", To: "@planner", Outcome: OutcomeStored, StagedAt: namedNow(), ResolvedAt: namedNow(), Reason: ReasonNamedMailboxStored}
	if err := ValidateReceipt(base); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Receipt{func() Receipt { x := base; x.LaneName = ""; return x }(), func() Receipt { x := base; x.MatchingLanes = 1; return x }(), func() Receipt { x := base; x.To = "@other"; return x }(), func() Receipt { x := base; x.DraftRequested = true; return x }()} {
		if ValidateReceipt(bad) == nil {
			t.Fatal("invalid stored receipt admitted")
		}
	}
	legacy := testReceipt("legacy", namedNow())
	legacy.SchemaVersion = ReceiptSchemaVersion
	if err := ValidateReceipt(legacy); err != nil {
		t.Fatal(err)
	}
	legacy.To = "@planner"
	if ValidateReceipt(legacy) == nil {
		t.Fatal("legacy receipt started accepting name routing without a binding")
	}
}

func TestNamedStoredReceiptIsNotTerminalReplaySuppression(t *testing.T) {
	namedFixture(t)
	r := Receipt{SchemaVersion: ReceiptSchemaVersion, ID: "pending", Project: "Fixture", LaneName: "planner", To: "@planner", Outcome: OutcomeStored, StagedAt: namedNow(), ResolvedAt: namedNow(), Reason: ReasonNamedMailboxStored}
	if err := WriteReceipt(r); err != nil {
		t.Fatal(err)
	}
	if ReceiptExists(r.ID) {
		t.Fatal("stored named outcome incorrectly suppressed pending delivery")
	}
	r.Outcome = OutcomeDelivered
	r.Reason = ReasonLiveLaneAccepted
	r.MatchingLanes = 1
	if err := WriteReceipt(r); err != nil {
		t.Fatal(err)
	}
	if !ReceiptExists(r.ID) {
		t.Fatal("terminal delivered outcome lost duplicate suppression")
	}
}

func TestNamedTerminalJSONInteropWithSubMillisecondCreation(t *testing.T) {
	const literal = `{"schema_version":1,"id":"literal-1","name":"planner","project":"Fixture","preference_key":"Fixture\u0001tab:work","from":"codex@11111111-1111-4111-8111-111111111111","created_at":"2026-10-24T12:00:00.123456789Z","expires_at":"2026-10-31T12:00:00.123456789Z","outcome":"delivered","resolved_at":"2026-10-24T12:00:00.124Z","recipient_address":"codex@22222222-2222-4222-8222-222222222222"}`
	var n NamedRecord
	if err := json.Unmarshal([]byte(literal), &n); err != nil {
		t.Fatal(err)
	}
	if err := ValidateNamedRecord(n); err != nil {
		t.Fatal(err)
	}
	floored := n.CreatedAt.Truncate(time.Millisecond)
	n.ResolvedAt = &floored
	if ValidateNamedRecord(n) == nil {
		t.Fatal("millisecond floor before creation admitted")
	}
	// Expiry is checked at live send admission, not later disk persistence.
	later := n.ExpiresAt.Add(time.Millisecond)
	n.ResolvedAt = &later
	if err := ValidateNamedRecord(n); err != nil {
		t.Fatal(err)
	}
}
