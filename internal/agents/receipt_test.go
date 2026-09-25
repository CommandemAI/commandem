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

// The join keys (RunID -> AgentRun, SessionID -> transcript) must round-trip:
// they are what lets a receipt's run-level label join to per-turn telemetry
// (the benchmark-sweep contract). Empty stays omitted on the wire.
func TestReceiptJoinKeysRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := AppendReceipt(Receipt{
		Project: "p", Reason: "verified",
		RunID: "1700000000-abcd", SessionID: "sess-1234-uuid", Account: "work",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(1)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d receipts err %v", len(got), err)
	}
	if got[0].RunID != "1700000000-abcd" || got[0].SessionID != "sess-1234-uuid" {
		t.Errorf("join keys did not round-trip: run_id=%q session_id=%q",
			got[0].RunID, got[0].SessionID)
	}
	if got[0].Account != "work" {
		t.Errorf("account did not round-trip: %q", got[0].Account)
	}
}

// Agent and Effort mirror AgentRun's fields and must round-trip the same way
// Account/Model already do.
func TestReceiptAgentEffortRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := AppendReceipt(Receipt{
		Project: "p", Reason: "verified",
		Agent: "codex", Model: "gpt-5", Effort: "high",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(1)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d receipts err %v", len(got), err)
	}
	if got[0].Agent != "codex" || got[0].Effort != "high" {
		t.Errorf("agent/effort did not round-trip: agent=%q effort=%q", got[0].Agent, got[0].Effort)
	}
}
