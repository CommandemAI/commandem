package e2e

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestReceiptResearchLockContention(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit private lock study")
	}
	root := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" {
		t.Fatal("owned output root required")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "receipt_research", "lock_audit.py"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script, "--binary", binPath, "--baseline", filepath.Join(root, "provider-pilot", "healthy.json"), "--output", filepath.Join(root, "lock-contention"))
	log, err := cmd.CombinedOutput()
	if e := os.WriteFile(filepath.Join(root, "lock-contention-process.log"), log, 0600); e != nil {
		t.Fatal(e)
	}
	if err != nil {
		t.Fatal("lock sample invalid; inspect raw")
	}
	raw, err := os.ReadFile(filepath.Join(root, "lock-contention", "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Exit int `json:"exit"`
	}
	if json.Unmarshal(raw, &rows) != nil || len(rows) != 16 {
		t.Fatal("incomplete observed reader controls")
	}
	for _, r := range rows {
		if r.Exit != 0 {
			t.Fatal("reader failed after bounded release")
		}
	}
}
