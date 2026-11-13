package agents

import (
	"strings"
	"testing"
)

func TestAppendReceiptMintsIDAndStampsBinary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	SetBuildStamp("v9.9.9-test", "abcdef0123456789abcdef0123456789abcdef01")
	t.Cleanup(func() { SetBuildStamp("", "") })
	if err := AppendReceipt(Receipt{Project: "p", Reason: "done", RunID: "run-1"}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(5)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	r := got[0]
	if !strings.HasPrefix(r.ReceiptID, "rc-") || len(r.ReceiptID) < 20 {
		t.Errorf("receipt_id not minted: %q", r.ReceiptID)
	}
	if r.BinaryVersion != "v9.9.9-test" || r.BinaryCommit != "abcdef0123456789abcdef0123456789abcdef01" {
		t.Errorf("binary stamp = %q %q", r.BinaryVersion, r.BinaryCommit)
	}
	if r.RunID != "run-1" || r.RunOrphan {
		t.Errorf("a receipt with a run id must not be an orphan: %+v", r)
	}
}

func TestAppendReceiptWithoutRunIDIsMarkedOrphan(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := AppendReceipt(Receipt{Project: "p", Reason: "done"}); err != nil {
		t.Fatal(err)
	}
	got, _ := RecentReceipts(5)
	if len(got) != 1 || got[0].RunID == "" || !got[0].RunOrphan {
		t.Fatalf("a run-less receipt must be written, given a run id, and marked orphan: %+v", got)
	}
}

func TestAppendReceiptKeepsCallerSuppliedLinks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := AppendReceipt(Receipt{Project: "p", RunID: "r", ReceiptLinks: ReceiptLinks{ReceiptID: "rc-mine", BinaryVersion: "caller"}}); err != nil {
		t.Fatal(err)
	}
	got, _ := RecentReceipts(5)
	if got[0].ReceiptID != "rc-mine" || got[0].BinaryVersion != "caller" {
		t.Fatalf("caller values must win: %+v", got[0].ReceiptLinks)
	}
}
