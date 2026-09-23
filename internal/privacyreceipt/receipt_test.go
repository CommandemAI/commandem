package privacyreceipt

import (
	"os"
	"path/filepath"
	"testing"
)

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
