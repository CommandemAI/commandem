package announce

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLookupReceiptUsesNamedExpiryWithoutWriting(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	staged := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expires := staged.Add(NamedTTL)
	note := NamedRecord{
		SchemaVersion: 1, ID: "named-fixture", Project: "Fixture",
		Name: "worker", PreferenceKey: "Fixture\x01tab:worker", Message: "fixture private note",
		CreatedAt: staged, ExpiresAt: expires, Outcome: OutcomeStored,
	}
	if err := os.MkdirAll(NamedDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(note)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(NamedDir(), note.ID+".json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}

	pending, err := LookupReceipt(note.ID, expires.Add(-time.Nanosecond))
	if err != nil || pending.Lifecycle != ReceiptStaged || pending.ResolvedAt != nil {
		t.Fatalf("before expiry: %+v, %v", pending, err)
	}
	expired, err := LookupReceipt(note.ID, expires)
	if err != nil || expired.Lifecycle != ReceiptExpired || expired.ResolvedAt == nil || !expired.ResolvedAt.Equal(expires) {
		t.Fatalf("at expiry: %+v, %v", expired, err)
	}
	after, err := os.ReadFile(file)
	if err != nil || string(after) != string(data) {
		t.Fatalf("receipt lookup edited the named mailbox: %v", err)
	}
}

func TestLookupReceiptRequiresExactStagedID(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	now := time.Now()
	if err := Write(Record{ID: "same-id", Project: "Fixture", CreatedAt: now, Message: "fixture"}); err != nil {
		t.Fatal(err)
	}
	if _, err := LookupReceipt("same.id", now); !errors.Is(err, ErrReceiptNotFound) {
		t.Fatalf("staging filename alias resolved to another id: %v", err)
	}
	if _, err := LookupReceipt("../same-id", now); !errors.Is(err, ErrInvalidReceiptID) {
		t.Fatalf("path lookup was not refused: %v", err)
	}
}

func TestLookupReceiptPreservesUnknownSchema(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	const id = "future-schema"
	const future = `{"schema_version":99,"id":"future-schema","future":true}`
	path := receiptPath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LookupReceipt(id, time.Now()); err == nil {
		t.Fatal("future routing receipt was accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != future {
		t.Fatalf("receipt lookup changed the future schema: %v", err)
	}
}

func TestReceiptReadTimeRequiresDeliveryAndChronology(t *testing.T) {
	resolved := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	receipt := testReceipt("fixture", resolved)
	receipt.SchemaVersion = ReceiptSchemaVersion
	before, after := resolved.Add(-time.Nanosecond), resolved.Add(time.Nanosecond)
	receipt.ReadAt = &before
	if err := ValidateReceipt(receipt); err == nil {
		t.Fatal("read timestamp earlier than delivery was accepted")
	}
	receipt.ReadAt = &after
	if err := ValidateReceipt(receipt); err != nil {
		t.Fatalf("explicit read timestamp following delivery: %v", err)
	}
	receipt.Outcome, receipt.Reason, receipt.MatchingLanes = OutcomeExpired, ReasonDeliveryWindowExpired, 0
	if err := ValidateReceipt(receipt); err == nil {
		t.Fatal("read timestamp on undelivered note was accepted")
	}
}
