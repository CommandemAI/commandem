package announce

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testReceipt(id string, resolved time.Time) Receipt {
	return Receipt{
		ID:            id,
		Project:       "Commandem",
		Outcome:       OutcomeDelivered,
		StagedAt:      resolved.Add(-time.Second),
		ResolvedAt:    resolved,
		To:            "claude",
		From:          "codex",
		MatchingLanes: 1,
		Reason:        ReasonLiveLaneAccepted,
	}
}

func TestReceiptRoundTripIsContentFreeAndNewestFirst(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	older := testReceipt("old", time.Unix(1000, 0).UTC())
	newer := testReceipt("new", time.Unix(2000, 0).UTC())
	newer.Outcome = OutcomeSkipped
	newer.MatchingLanes = 0
	newer.Reason = ReasonNoMatchingLiveLane
	if err := WriteReceipt(newer); err != nil {
		t.Fatal(err)
	}
	if err := WriteReceipt(older); err != nil {
		t.Fatal(err)
	}

	got, err := ListReceipts(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "new" || got[0].Outcome != OutcomeSkipped {
		t.Fatalf("newest receipt = %+v", got)
	}
	if !ReceiptExists("new") {
		t.Fatal("receipt existence should provide the replay seam")
	}
	b, err := os.ReadFile(receiptPath("new"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"message", "options", "suggested"} {
		if strings.Contains(string(b), `"`+secret+`"`) {
			t.Fatalf("receipt persisted content field %q: %s", secret, b)
		}
	}
	info, err := os.Stat(receiptPath("new"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("receipt mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestReceiptTokenIDsDoNotCollapseToOnePath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, id := range []string{"same.id", "same-id"} {
		if err := WriteReceipt(testReceipt(id, time.Now().UTC())); err != nil {
			t.Fatal(err)
		}
	}
	if !ReceiptExists("same.id") || !ReceiptExists("same-id") {
		t.Fatal("distinct valid token IDs should retain distinct receipts")
	}
	got, err := ListReceipts(0)
	if err != nil || len(got) != 2 {
		t.Fatalf("receipts = %+v, err = %v", got, err)
	}
}

func TestListReceiptsQuarantinesInvalidOutcome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := WriteReceipt(testReceipt("good", time.Unix(1000, 0).UTC())); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(ReceiptDir(), "bad.json")
	if err := os.WriteFile(bad, []byte(`{"schema_version":1,"id":"bad","project":"P","outcome":"vanished","staged_at":"2026-09-29T00:00:00Z","resolved_at":"2026-09-29T00:00:00Z","reason":"unknown"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ListReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "good" {
		t.Fatalf("invalid receipt leaked into history: %+v", got)
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("invalid receipt was not quarantined")
	}
}

func TestListReceiptsQuarantinesOversizedFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(ReceiptDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(ReceiptDir(), "oversized.json")
	if err := os.WriteFile(bad, []byte(strings.Repeat("x", maxReceiptBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ListReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("oversized receipt leaked into history: %+v", got)
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("oversized receipt was not quarantined")
	}
}

func TestWriteReceiptRejectsFalseDeliveryClaims(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := testReceipt("bad", time.Now().UTC())
	r.Outcome = ""
	if err := WriteReceipt(r); err == nil {
		t.Fatal("missing outcome should be refused")
	}
	r = testReceipt("bad", time.Now().UTC())
	r.Reason = ""
	if err := WriteReceipt(r); err == nil {
		t.Fatal("missing causal reason should be refused")
	}
	r = testReceipt("future", time.Now().UTC())
	r.SchemaVersion = ReceiptSchemaVersion + 1
	if err := WriteReceipt(r); err == nil {
		t.Fatal("unsupported schema version should be refused")
	}
}

func TestWriteReceiptRejectsUnboundedIdentifiersAndInconsistentReason(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := testReceipt(strings.Repeat("x", maxReceiptIDBytes+1), time.Now().UTC())
	if err := WriteReceipt(r); err == nil {
		t.Fatal("oversized id should be refused")
	}
	r = testReceipt("bad-lane", time.Now().UTC())
	r.To = "claude lane"
	if err := WriteReceipt(r); err == nil {
		t.Fatal("non-token lane should be refused")
	}
	r = testReceipt("bad-reason", time.Now().UTC())
	r.Reason = ReasonNoMatchingLiveLane
	if err := WriteReceipt(r); err == nil {
		t.Fatal("reason inconsistent with outcome should be refused")
	}
}

func TestReceiptExactLaneIdentityRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const uuid = "11111111-1111-4111-8111-111111111111"
	for _, lane := range []string{"codex@" + uuid, "api:" + uuid, "api:" + uuid + "@" + uuid, "api:TeamCase.v2", "api:TeamCase@" + uuid, "api:team.v2@" + uuid, "api:9Team.API_-@" + uuid} {
		r := testReceipt("exact", time.Now().UTC())
		r.To, r.From = lane, lane
		if err := WriteReceipt(r); err != nil {
			t.Fatalf("valid lane %q: %v", lane, err)
		}
		if !ReceiptExists(r.ID) {
			t.Fatal("exact identity lost replay receipt")
		}
		got, err := ListReceipts(0)
		if err != nil || len(got) != 1 || got[0].To != lane || got[0].From != lane {
			t.Fatalf("round trip = %+v, err %v", got, err)
		}
	}
}

func TestReceiptLaneGrammarDoesNotBroadenReceiptIDs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, lane := range []string{"codex@broken", "codex@11111111-1111-4111-8111-111111111111\n", "codex@@11111111-1111-4111-8111-111111111111", "../codex", "codex lane", strings.Repeat("a", 129)} {
		r := testReceipt("invalid", time.Now().UTC())
		r.To = lane
		if err := WriteReceipt(r); err == nil {
			t.Fatalf("invalid lane %q accepted", lane)
		}
	}
	r := testReceipt("codex@11111111-1111-4111-8111-111111111111", time.Now().UTC())
	if err := WriteReceipt(r); err == nil {
		t.Fatal("lane grammar leaked into filename ID grammar")
	}
}
