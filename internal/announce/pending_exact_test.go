package announce

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPendingExactHistoryIsContentFreeAndResolutionWins(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	now := time.Now().UTC()
	address := "codex@11111111-1111-4111-8111-111111111111"
	if err := Write(Record{ID: "pending-note", Project: "Fixture", To: address, Message: "PRIVATE BODY CANARY", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	rows, source := PendingExactReceipts(now, 10)
	raw, _ := json.Marshal(rows)
	if source != "available" || len(rows) != 1 || rows[0].Lifecycle != ReceiptStaged || strings.Contains(string(raw), "PRIVATE BODY") {
		t.Fatalf("storage only: %s %s", source, raw)
	}
	if err := WriteReceipt(Receipt{ID: "pending-note", Project: "Fixture", To: address, Outcome: OutcomeDelivered, Reason: ReasonLiveLaneAccepted, MatchingLanes: 1, StagedAt: now, ResolvedAt: now}); err != nil {
		t.Fatal(err)
	}
	rows, source = PendingExactReceipts(now, 10)
	if source != "available" || len(rows) != 0 {
		t.Fatal("terminal receipt must supersede leftover stage")
	}
	malformed := filepath.Join(Dir(), "malformed.json")
	if err := os.WriteFile(malformed, []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	_, source = PendingExactReceipts(now, 10)
	if source != "partial" {
		t.Fatal("malformed source must disclose partial observation")
	}
	if _, err := os.Stat(malformed); err != nil {
		t.Fatal("history mutated malformed record")
	}
}
