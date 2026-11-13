package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type linksOut struct {
	Links struct {
		Epoch        string `json:"epoch"`
		Total        int    `json:"total"`
		Linked       int    `json:"linked"`
		Mission      int    `json:"mission"`
		DeclaredNone int    `json:"declared_none"`
		Percent      int    `json:"percent"`
		AllTime      struct {
			Total   int `json:"total"`
			Mission int `json:"mission"`
		} `json:"all_time"`
		RunsWithoutReceipt []struct {
			RunID string `json:"run_id"`
			Phase string `json:"phase"`
		} `json:"runs_without_receipt"`
		UnlinkedRows []struct {
			ReceiptID string   `json:"receipt_id"`
			RunID     string   `json:"run_id"`
			Reasons   []string `json:"reasons"`
		} `json:"unlinked_rows"`
	} `json:"links"`
}

// TestDoctorLinksNamesUnlinkedRows writes the spec's five-row red-control
// fixture into a hermetic support dir and drives the real binary.
func TestDoctorLinksNamesUnlinkedRows(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := supportPath(c.home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rows := []string{
		`{"project":"Old","kind":"autopilot","reason":"done","finished_at":"2026-01-01T00:00:00Z"}`,
		`{"receipt_id":"rc-a","run_id":"run-a","mission_id":"m-aaaaaaaa","base_project":"B","binary_version":"v1","project":"B","kind":"autopilot","finished_at":"2026-11-13T10:00:00Z"}`,
		`{"receipt_id":"rc-b","run_id":"run-b","mission_basis":"none","base_project":"B","binary_version":"v1","project":"B","kind":"autopilot","finished_at":"2026-11-13T11:00:00Z"}`,
		`{"receipt_id":"rc-c","run_id":"run-c","base_project":"B","binary_version":"v1","project":"B","kind":"autopilot","finished_at":"2026-11-13T12:00:00Z"}`,
		`{"run_id":"run-d","project":"B","kind":"runner","finished_at":"2026-11-13T13:00:00Z"}`,
	}
	if err := os.WriteFile(filepath.Join(dir, "receipts.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	agents := `{"schema_version":2,"runs":[{"run_id":"run-x","project":"B","task":"t","phase":"killed","ended_at":"2026-11-13T14:00:00Z"}]}`
	if err := os.WriteFile(filepath.Join(dir, "agents.json"), []byte(agents), 0o600); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := c.run("doctor", "--links", "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var out linksOut
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("stdout is not clean JSON: %v\n%s", err, stdout)
	}
	l := out.Links
	if l.Total != 4 || l.Linked != 2 || l.Percent != 50 || l.Mission != 1 || l.DeclaredNone != 1 {
		t.Fatalf("want 2 of 4 (50%%), mission 1, none 1: %+v", l)
	}
	if l.AllTime.Total != 5 || l.AllTime.Mission != 1 {
		t.Fatalf("all time: %+v", l.AllTime)
	}
	if len(l.UnlinkedRows) != 2 {
		t.Fatalf("unlinked rows: %+v", l.UnlinkedRows)
	}
	if got := strings.Join(l.UnlinkedRows[0].Reasons, ","); l.UnlinkedRows[0].ReceiptID != "rc-c" || got != "no_mission_choice" {
		t.Fatalf("row C: %+v", l.UnlinkedRows[0])
	}
	if got := strings.Join(l.UnlinkedRows[1].Reasons, ","); l.UnlinkedRows[1].RunID != "run-d" ||
		got != "no_receipt_id,no_mission_choice,no_base_project,no_binary_stamp" {
		t.Fatalf("row D: %+v", l.UnlinkedRows[1])
	}
	if len(l.RunsWithoutReceipt) != 1 || l.RunsWithoutReceipt[0].RunID != "run-x" || l.RunsWithoutReceipt[0].Phase != "killed" {
		t.Fatalf("runs without receipt: %+v", l.RunsWithoutReceipt)
	}

	text, _, code := c.run("doctor", "--links")
	if code != 0 || !strings.Contains(text, "2 of 4 receipts since 2026-11-13 are linked (50%)") ||
		!strings.Contains(text, "no_base_project") {
		t.Fatalf("text (exit %d):\n%s", code, text)
	}
}

// TestDoctorLinksEmptyStoreIsCleanAndExitsZero: no data is a clean report.
func TestDoctorLinksEmptyStoreIsCleanAndExitsZero(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	stdout, stderr, code := c.run("doctor", "--links", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	var out linksOut
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.Links.Total != 0 {
		t.Fatalf("%v %s", err, stdout)
	}
}
