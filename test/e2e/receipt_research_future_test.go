package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestReceiptResearchFutureRunStore(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit future-store study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" {
		t.Fatal("owned evidence root required")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "receipt_research", "receipt_reader_audit.py"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script, "--binary", binPath, "--baseline", filepath.Join(root, "provider-pilot", "healthy.json"), "--output", filepath.Join(root, "future-agent-store"), "--future-store-only")
	log, runErr := cmd.CombinedOutput()
	if err := os.WriteFile(filepath.Join(root, "future-agent-store-process.log"), log, 0600); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if runErr != nil && (!errors.As(runErr, &exit) || exit.ExitCode() != 1) {
		t.Fatal("future-store sample invalid; inspect raw")
	}
	raw, err := os.ReadFile(filepath.Join(root, "future-agent-store", "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Case  string `json:"case"`
		Calls []struct {
			Before string `json:"agent_input_sha256"`
			After  string `json:"agent_after_sha256"`
		} `json:"calls"`
	}
	if json.Unmarshal(raw, &rows) != nil || len(rows) != 2 || len(rows[1].Calls) != 3 {
		t.Fatal("missing future-schema delivery")
	}
	for _, call := range rows[1].Calls {
		if call.Before == "" || call.Before != call.After {
			t.Fatal("future state was rewritten by read; retain and regrade")
		}
	}
}

// Payload-only extension: each source and surface has its own private clone.
func TestReceiptResearchFutureSurfacePayloads(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit future surface study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" {
		t.Fatal("owned evidence root required")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "receipt_research", "surface_audit.py"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script, "--binary", binPath, "--study", root, "--output", filepath.Join(root, "future-agent-surface"), "--future-store-only")
	log, runErr := cmd.CombinedOutput()
	if err := os.WriteFile(filepath.Join(root, "future-agent-surface-process.log"), log, 0600); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatal("future surface instrument failed; retain raw log")
	}
	raw, err := os.ReadFile(filepath.Join(root, "future-agent-surface/summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Case  string `json:"case"`
		Calls []struct {
			Surface   string `json:"surface"`
			Exit      int    `json:"exit"`
			Delivered bool   `json:"json_delivered"`
			Before    string `json:"agents_before_sha256"`
			After     string `json:"agents_after_sha256"`
		} `json:"calls"`
	}
	if json.Unmarshal(raw, &rows) != nil || len(rows) != 2 || rows[0].Case != "healthy" || rows[1].Case != "future-agent-store" {
		t.Fatal("missing exact two source cases")
	}
	for i, row := range rows {
		if len(row.Calls) != 5 {
			t.Fatal("missing five real surfaces")
		}
		seen := map[string]bool{}
		for _, c := range row.Calls {
			if seen[c.Surface] || c.Surface == "" {
				t.Fatal("duplicate/missing surface")
			}
			seen[c.Surface] = true
			if c.Before == "" || c.Before != c.After {
				t.Fatal("read rewrote future store; retain failure")
			}
			if i == 0 && (!c.Delivered || c.Exit != 0) {
				t.Fatal("healthy source did not qualify")
			}
		}
	}
}
