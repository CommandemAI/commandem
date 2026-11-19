package main

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestReceiptRowsAddVerdictAndKeepStoredFields(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	rows := receiptRows([]agents.Receipt{
		{Project: "P", Task: "g", Kind: "autopilot", Reason: "verified", Title: "A title"},
		{Project: "P", Task: "g", Kind: "autopilot", Reason: "error"},
	}, time.Now())
	b, err := json.Marshal(map[string]any{"receipts": rows})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Receipts []map[string]any `json:"receipts"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Receipts[0]["title"] != "A title" || out.Receipts[0]["project"] != "P" {
		t.Fatalf("stored fields must stay flat: %s", b)
	}
	v0 := out.Receipts[0]["verdict"].(map[string]any)
	if v0["outcome"] != "unverified" || !strings.Contains(v0["note"].(string), "not an outcome gate") {
		t.Fatalf("passing verify command must not read verified: %v", v0)
	}
	if out.Receipts[1]["verdict"].(map[string]any)["outcome"] != "failed" {
		t.Fatalf("error run: %v", out.Receipts[1])
	}
	if _, has := out.Receipts[1]["title"]; has {
		t.Fatalf("an untitled receipt must not gain a title: %s", b)
	}
}

// Receipt ownership uses the archive resolver, never a display-name prefix.
func TestReceiptRowsAttributeRegisteredWorkbenchAndRefuseUnknownOwner(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	base := filepath.Join(home, "Alpha")
	lane := filepath.Join(home, "worktrees", "alpha-lane")
	for _, p := range []registry.ProjectConfig{
		{Name: "Alpha", WorkingDir: base},
		{Name: "Alpha-lane", WorkingDir: lane, Tags: []string{"agent-worktree"}},
		{Name: "Alpha-product", WorkingDir: filepath.Join(home, "product")},
	} {
		if err := os.MkdirAll(p.WorkingDir, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	rows := receiptRows([]agents.Receipt{
		{Project: "Alpha-lane", Reason: "verified"},
		{Project: "Alpha-product", Reason: "error"},
		{Project: "Alpha-missing", Reason: "done"},
	}, time.Now())
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	var wire []struct {
		Project string `json:"project"`
		Owner   *struct {
			Project string `json:"project"`
			Reason  string `json:"reason"`
		} `json:"owner"`
	}
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	if wire[0].Owner == nil || wire[0].Owner.Project != "Alpha" {
		t.Errorf("registered lane owner = %+v; want Alpha", wire[0].Owner)
	}
	if wire[1].Owner == nil || wire[1].Owner.Project != "Alpha-product" {
		t.Errorf("real project must keep its own identity: %+v", wire[1].Owner)
	}
	if wire[2].Owner == nil || wire[2].Owner.Project != "" || wire[2].Owner.Reason == "" {
		t.Errorf("unregistered name must have an explicit unknown owner: %+v", wire[2].Owner)
	}
	if wire[0].Project != "Alpha-lane" {
		t.Error("stored receipt identity changed")
	}
}
