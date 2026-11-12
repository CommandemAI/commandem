package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func branchReceiptWire(t *testing.T, r agents.Receipt) map[string]any {
	t.Helper()
	rows := receiptRows([]agents.Receipt{r}, time.Now())
	b, err := json.Marshal(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err = json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func TestBridgeReceiptBranchStatesFromRealRepository(t *testing.T) {
	opGateFixtureEnv(t)
	dir := opGitProject(t, "branch-fixture", "")
	opGateGit(t, dir, "checkout", "-qb", "run-branch")
	if err := os.WriteFile(filepath.Join(dir, "change.txt"), []byte("synthetic\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opGateGit(t, dir, "add", "change.txt")
	opGateGit(t, dir, "commit", "-qm", "fixture change")
	opGateGit(t, dir, "checkout", "-q", "main")
	r := agents.Receipt{Project: "branch-fixture", Branch: "run-branch", RunID: "branch-run"}
	if v := branchReceiptWire(t, r); v["branch_state"] != "open" {
		t.Errorf("unmerged=%v", v["branch_state"])
	}
	opGateGit(t, dir, "merge", "--ff-only", "run-branch")
	if v := branchReceiptWire(t, r); v["branch_state"] != "merged" {
		t.Errorf("merged=%v", v["branch_state"])
	}
	// A merged ref can still have uncommitted work in its surviving checkout.
	opGateGit(t, dir, "checkout", "-q", "run-branch")
	if err := os.WriteFile(filepath.Join(dir, "change.txt"), []byte("pending edits\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if v := branchReceiptWire(t, r); v["branch_state"] != "open" {
		t.Errorf("dirty merged ref was treated as decided: %v", v["branch_state"])
	}
	opGateGit(t, dir, "restore", "change.txt")
	opGateGit(t, dir, "checkout", "-q", "main")
	opGateGit(t, dir, "branch", "-d", "run-branch")
	if v := branchReceiptWire(t, r); v["branch_state"] != "gone" {
		t.Errorf("missing branch=%v", v["branch_state"])
	}
	// A durable merge decision survives branch cleanup; an absent decision does not.
	mergedData, _ := json.Marshal(map[string]any{"project": "branch-fixture", "branch": "run-branch", "branch_state": "merged"})
	var decided agents.Receipt
	if err := json.Unmarshal(mergedData, &decided); err != nil {
		t.Fatal(err)
	}
	if v := branchReceiptWire(t, decided); v["branch_state"] != "merged" {
		t.Errorf("merged decision lost after cleanup: %v", v["branch_state"])
	}
	// Rejection is an explicit stored owner decision, never inferred from deletion.
	b, _ := json.Marshal(map[string]any{"project": "branch-fixture", "branch": "run-branch", "branch_state": "rejected"})
	var rejected agents.Receipt
	if err := json.Unmarshal(b, &rejected); err != nil {
		t.Fatal(err)
	}
	if err := agents.AppendReceipt(rejected); err != nil {
		t.Fatal(err)
	}
	saved, err := agents.RecentReceiptsStrict(0)
	if err != nil || len(saved) != 1 {
		t.Fatalf("rejection receipt: %v %v", saved, err)
	}
	rejected = saved[0]
	if v := branchReceiptWire(t, rejected); v["branch_state"] != "rejected" {
		t.Errorf("explicit rejection=%v", v["branch_state"])
	}
	if v := branchReceiptWire(t, agents.Receipt{Project: "branch-fixture"}); v["branch_state"] != nil {
		t.Errorf("no branch became a disposition: %v", v["branch_state"])
	}
	if v := branchReceiptWire(t, agents.Receipt{Project: "unregistered", Branch: "run-branch"}); v["branch_state"] != nil {
		t.Errorf("unknown repo became gone: %v", v["branch_state"])
	}
}
