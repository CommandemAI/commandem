package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The real binary must expose app-side announce outcomes without treating the
// original message as history. Watcher routing itself is pinned by Swift tests.
func TestAnnounceHistoryRealBinary(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := supportPath(c.home, "announce_receipts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	receipt := `{
  "schema_version": 1,
  "id": "e2e-receipt",
  "project": "private-project",
  "outcome": "skipped",
  "staged_at": "2026-09-29T00:00:00Z",
  "resolved_at": "2026-09-29T00:00:01Z",
  "to": "claude",
  "from": "codex",
  "draft_requested": false,
  "matching_lanes": 0,
  "reason": "no_matching_live_lane"
}`
	if err := os.WriteFile(filepath.Join(dir, "e2e-receipt.json"), []byte(receipt), 0o600); err != nil {
		t.Fatal(err)
	}

	out, errb, code := c.run("announce", "--history", "--json")
	if code != 0 || errb != "" {
		t.Fatalf("announce history exit=%d stderr=%q", code, errb)
	}
	var envelope struct {
		SchemaVersion int `json:"schema_version"`
		Receipts      []struct {
			ID      string `json:"id"`
			Outcome string `json:"outcome"`
			Reason  string `json:"reason"`
		} `json:"receipts"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("decode history: %v\n%s", err, out)
	}
	if envelope.SchemaVersion != 1 || len(envelope.Receipts) != 1 ||
		envelope.Receipts[0].ID != "e2e-receipt" ||
		envelope.Receipts[0].Outcome != "skipped" ||
		envelope.Receipts[0].Reason != "no_matching_live_lane" {
		t.Fatalf("unexpected receipt envelope: %+v", envelope)
	}
	if strings.Contains(out, "message") || strings.Contains(out, "options") {
		t.Fatalf("content-shaped fields leaked into history: %s", out)
	}
}

// The real binary lists archived note records only behind --archived.
func TestAnnounceHistoryArchivedRealBinary(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := supportPath(c.home, "announce-archive")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"archived_at":"2026-11-16T00:00:00Z","reason":"pruned","kind":"receipts","record":{"id":"arch-1","project":"p"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "receipts-2026-11-16.jsonl"), []byte(line+"garbage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errb, code := c.run("announce", "--history", "--json")
	if code != 0 || errb != "" || strings.Contains(out, "arch-1") {
		t.Fatalf("default history exit=%d stderr=%q out=%s", code, errb, out)
	}
	out, errb, code = c.run("announce", "--history", "--archived", "--json")
	if code != 0 || errb != "" || !strings.Contains(out, `"id": "arch-1"`) && !strings.Contains(out, `"id":"arch-1"`) ||
		!strings.Contains(out, `"archived_skipped": 1`) && !strings.Contains(out, `"archived_skipped":1`) {
		t.Fatalf("archived history exit=%d stderr=%q out=%s", code, errb, out)
	}
}
