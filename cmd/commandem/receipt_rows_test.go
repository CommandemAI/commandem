package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestReceiptRowsAddVerdictAndKeepStoredFields(t *testing.T) {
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
