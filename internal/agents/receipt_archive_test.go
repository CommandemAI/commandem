package agents

import (
	"fmt"
	"os"
	"testing"
)

func TestAuditReceiptArchivePreservesHistory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for i := 0; i < 1001; i++ {
		if err := AppendReceipt(Receipt{RunID: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := RecentReceiptsStrict(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1001 {
		t.Fatalf("history silently lost: got %d receipts, want 1001", len(got))
	}
	for i, r := range got {
		if r.RunID != fmt.Sprint(i) {
			t.Fatalf("receipt %d = %q", i, r.RunID)
		}
	}
	recent, err := RecentReceiptsStrict(2)
	if err != nil || len(recent) != 2 || recent[0].RunID != "999" || recent[1].RunID != "1000" {
		t.Fatalf("recent receipts across rotation: %v, %v", recent, err)
	}
	info, err := os.Stat(receiptPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
}

func TestAuditReceiptReadDisclosesCorruptGap(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := AppendReceipt(Receipt{RunID: "before"}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(receiptPath(), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("broken\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := AppendReceipt(Receipt{RunID: "after"}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceiptsStrict(0)
	if err == nil || len(got) != 2 {
		t.Fatalf("gap hidden: got %d receipts, err=%v", len(got), err)
	}
}
