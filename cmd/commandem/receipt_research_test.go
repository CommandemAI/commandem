package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestReceiptResearchLifecycle(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit private lifecycle study")
	}
	out := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if out == "" {
		t.Fatal("private output root required")
	}
	root := t.TempDir()
	state, shared := filepath.Join(root, "state"), filepath.Join(root, "shared")
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", state)
	if err := agents.AppendReceipt(agents.Receipt{RunID: "lifecycle", Project: "BeforeRename", Kind: "research_fixture", Reason: "error"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(state, "receipts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "agents.json"), []byte(`{"schema_version":2,"runs":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if syncSetup(state, shared) != 0 {
		t.Fatal("actual private sync setup failed")
	}
	link, err := os.Readlink(filepath.Join(state, "agents.json"))
	if err != nil || link != filepath.Join(shared, "agents.json") {
		t.Fatal("healthy sync control did not link run state")
	}
	_, receiptErr := os.Stat(filepath.Join(shared, "receipts.jsonl"))
	if !os.IsNotExist(receiptErr) {
		t.Fatal("receipt sync behavior changed; regrade")
	}
	after, err := os.ReadFile(filepath.Join(state, "receipts.jsonl"))
	if err != nil || string(before) != string(after) {
		t.Fatal("sync damaged local receipt")
	}
	project := filepath.Join(root, "project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "BeforeRename", WorkingDir: project, Forge: "none"}); err != nil {
		t.Fatal(err)
	}
	rows, err := agents.RecentReceiptsStrict(0)
	if err != nil || len(rows) != 1 {
		t.Fatal("receipt missing")
	}
	owned := receiptRows(rows, time.Now())
	if len(owned) != 1 || owned[0].Owner.Project != "BeforeRename" {
		t.Fatalf("healthy ownership control: %+v", owned)
	}
	if _, err := registry.Remove("BeforeRename"); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "AfterRename", WorkingDir: project, Forge: "none"}); err != nil {
		t.Fatal(err)
	}
	renamed := receiptRows(rows, time.Now())
	if renamed[0].Owner.Project != "" || renamed[0].Owner.Reason == "" {
		t.Fatal("rename must name unknown attribution, never guess")
	}
	if _, err := registry.Remove("AfterRename"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(project); err != nil {
		t.Fatal(err)
	}
	pruned, err := agents.RecentReceiptsStrict(0)
	if err != nil || len(pruned) != 1 {
		t.Fatal("registration/folder removal lost independent receipt")
	}
	raw, err := json.MarshalIndent(map[string]any{
		"sync_setup_exit": 0, "run_store_synced": true, "receipts_synced": false, "local_receipt_bytes_preserved": true,
		"rename_owner_before": owned[0].Owner, "rename_owner_after": renamed[0].Owner, "after_registration_and_folder_removal_records": len(pruned),
		"scope": "private filesystem sync setup and actual receiptRows registry attribution; not iCloud delivery, full workbench prune, or GUI relaunch",
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "LIFECYCLE.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}
