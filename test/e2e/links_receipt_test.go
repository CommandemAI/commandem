package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// linkReceiptRows reads the raw receipts.jsonl the real binary wrote, by JSON
// key, so the test sees exactly what is on disk.
func linkReceiptRows(t *testing.T, c *cli) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(supportPath(c.home), "receipts.jsonl"))
	if err != nil {
		t.Fatalf("no receipts.jsonl: %v", err)
	}
	var rows []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad receipt line %q: %v", l, err)
		}
		rows = append(rows, m)
	}
	return rows
}

func TestAutopilotReceiptCarriesIDRunAndBinary(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("linkrcpt")
	bin := c.fakeClaude(`{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"s","total_cost_usd":0}`)
	_, stderr, code := c.runEnv([]string{"COMMANDEM_CLAUDE_BIN=" + bin, "COMMANDEM_AGENT_MEM_MB=0"},
		"autopilot", "linkrcpt", "say done", "--yes", "--force", "--max-turns", "1")
	if code != 0 {
		t.Fatalf("autopilot exited %d: %s", code, stderr)
	}
	rows := linkReceiptRows(t, c)
	if len(rows) != 1 {
		t.Fatalf("want one receipt, got %d", len(rows))
	}
	r := rows[0]
	for _, k := range []string{"receipt_id", "run_id", "binary_version"} {
		if s, _ := r[k].(string); s == "" {
			t.Errorf("%s missing from the receipt: %v", k, r)
		}
	}
	if _, orphan := r["run_orphan"]; orphan {
		t.Errorf("a registered run must not be an orphan: %v", r)
	}
}
