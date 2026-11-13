package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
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

// M8: the base captured when the run started distinguishes no commits from
// changes which were later merged. Current-main equality cannot distinguish it.
func TestBridgeReceiptNoChangesUsesRecordedBase(t *testing.T) {
	opGateFixtureEnv(t)
	dir := opGitProject(t, "empty-run-fixture", "")
	base := opGateGit(t, dir, "rev-parse", "HEAD")
	opGateGit(t, dir, "branch", "empty-run")
	wire, err := json.Marshal(map[string]any{"project": "empty-run-fixture", "branch": "empty-run", "run_id": "empty-run-id", "start_commit": base})
	if err != nil {
		t.Fatal(err)
	}
	var r agents.Receipt
	if err = json.Unmarshal(wire, &r); err != nil {
		t.Fatal(err)
	}
	if got := branchReceiptWire(t, r)["branch_state"]; got != "no-changes" {
		t.Fatalf("branch at recorded base is %v, want no-changes, not merged", got)
	}
	// The ref is still the base, but its checked-out worktree has uncommitted
	// work. Do not hide that work by calling it no-changes.
	opGateGit(t, dir, "checkout", "-q", "empty-run")
	if err = os.WriteFile(filepath.Join(dir, "uncommitted.txt"), []byte("synthetic pending change\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := branchReceiptWire(t, r)["branch_state"]; got != "open" {
		t.Fatalf("dirty equal-base branch is %v, want open", got)
	}
	// Once the run commits and that commit enters main, the same recorded
	// base proves it did have changes: actual merged remains merged.
	opGateGit(t, dir, "add", "uncommitted.txt")
	opGateGit(t, dir, "commit", "-qm", "fixture real work")
	opGateGit(t, dir, "checkout", "-q", "main")
	opGateGit(t, dir, "merge", "--ff-only", "empty-run")
	if got := branchReceiptWire(t, r)["branch_state"]; got != "merged" {
		t.Fatalf("real committed work is %v, want merged", got)
	}
	// The captured base can itself be outside main. A clean equal-base run
	// still has no changes; dirty work in that unmerged checkout stays open.
	opGateGit(t, dir, "checkout", "-qb", "unmerged-parent")
	if err = os.WriteFile(filepath.Join(dir, "parent.txt"), []byte("synthetic parent work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opGateGit(t, dir, "add", "parent.txt")
	opGateGit(t, dir, "commit", "-qm", "fixture unmerged parent")
	r.StartCommit = opGateGit(t, dir, "rev-parse", "HEAD")
	r.Branch = "unmerged-parent"
	if got := branchReceiptWire(t, r)["branch_state"]; got != "no-changes" {
		t.Fatalf("clean equal-base unmerged checkout is %v, want no-changes", got)
	}
	if err = os.WriteFile(filepath.Join(dir, "pending.txt"), []byte("synthetic uncommitted work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := branchReceiptWire(t, r)["branch_state"]; got != "open" {
		t.Fatalf("dirty equal-base unmerged checkout is %v, want open", got)
	}
}

func TestBridgeReceiptStatusProbeBudgetIsPerPoll(t *testing.T) {
	opGateFixtureEnv(t)
	var receipts []agents.Receipt
	var configs []registry.ProjectConfig
	for project := 0; project < 2; project++ {
		name := fmt.Sprintf("status-budget-%d", project)
		dir := opGitProject(t, name, "")
		configs = append(configs, registry.ProjectConfig{Name: name, WorkingDir: dir})
		for i := 0; i < 9; i++ {
			branch := fmt.Sprintf("run-%02d", i)
			checkout := filepath.Join(t.TempDir(), "checkout")
			opGateGit(t, dir, "worktree", "add", "-q", "-b", branch, checkout, "HEAD")
			receipts = append(receipts, agents.Receipt{Project: name, Branch: branch, RunID: name + branch})
		}
	}
	// This shim counts only real status invocations, then delegates unchanged
	// to the real local Git. It performs no provider or owner-repository work.
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shimDir := t.TempDir()
	logPath := filepath.Join(shimDir, "status-calls")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	shim := "#!/bin/sh\ncase \" $* \" in *\" status \"*) printf 'status\\n' >> " + quote(logPath) + ";; esac\nexec " + quote(realGit) + " \"$@\"\n"
	if err = os.WriteFile(filepath.Join(shimDir, "git"), []byte(shim), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	rows := receiptBranchStates(receipts, configs)
	calls, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	n := len(strings.Fields(string(calls)))
	if n > 16 {
		t.Errorf("one projection made %d git status calls; want a hard cap of 16 across all roots", n)
	}
	if n == 0 {
		t.Fatal("status instrumentation did not observe a real Git call")
	}
	unknown := 0
	for _, r := range rows {
		if r.BranchState == "" {
			unknown++
		}
	}
	if unknown < 2 {
		t.Errorf("status budget exhaustion silently claimed clean disposition: unknown=%d rows=%+v", unknown, rows)
	}
}
