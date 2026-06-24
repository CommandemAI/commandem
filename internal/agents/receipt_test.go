package agents

import "testing"

func TestReceiptAppendAndRecent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if r, err := RecentReceipts(10); err != nil || len(r) != 0 {
		t.Fatalf("empty store: got %v err %v", r, err)
	}
	for i := 1; i <= 3; i++ {
		if err := AppendReceipt(Receipt{Project: "p", Reason: "verified", Turns: i, CostUSD: 0.1}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := RecentReceipts(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d receipts, want 3", len(got))
	}
	if got[0].Turns != 1 || got[2].Turns != 3 {
		t.Errorf("receipts should be oldest-first; got turns %d..%d", got[0].Turns, got[2].Turns)
	}
	if got[0].FinishedAt.IsZero() {
		t.Error("AppendReceipt should stamp FinishedAt")
	}

	// Recent(n) returns the LAST n.
	last2, _ := RecentReceipts(2)
	if len(last2) != 2 || last2[0].Turns != 2 {
		t.Errorf("RecentReceipts(2) should be the last two (turns 2,3); got %d entries starting turn %d", len(last2), last2[0].Turns)
	}
}
