package lanectl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func s(v string) *string { return &v }
func n(v int64) *int64   { return &v }

func ledger() []chatlanes.Entry {
	return []chatlanes.Entry{
		{PID: n(100), Lstart: s("Mon Dec 8 10:00:00 2026"), Project: s("proj"), Agent: s("claude"),
			PreferenceKey: s("proj/tab-live"), SessionID: s("sess-live"), State: chatlanes.StateIdle},
		{PID: n(200), Lstart: s("Mon Dec 8 09:00:00 2026"), Project: s("proj"), Agent: s("codex"),
			PreferenceKey: s("proj/tab-dead"), SessionID: s("sess-dead"), State: chatlanes.StateIdle},
	}
}

func alive(pid int, _ string) bool { return pid == 100 }

func TestResumeRefusedWhenSessionLiveAnywhere(t *testing.T) {
	rows := Rows(ledger(), "proj", alive)
	// A second, stopped tab that points at the live session must not resume it.
	rows = append(rows, Row{Project: "proj", Tab: "proj/tab-other", SessionID: "sess-live"})
	_, err := Plan(Input{Action: Resume, Project: "proj", Selector: "proj/tab-other", Rows: rows, Lanes: ledger(), Alive: alive, Origin: "owner"})
	if err == nil || !strings.Contains(err.Error(), "live") {
		t.Fatalf("resume of a live session must be refused, got %v", err)
	}
}

func TestResumeAllowedForStoppedTab(t *testing.T) {
	rows := Rows(ledger(), "proj", alive)
	req, err := Plan(Input{Action: Resume, Project: "proj", Selector: "tab-dead", Rows: rows, Lanes: ledger(), Alive: alive, Origin: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	if req.SessionID != "sess-dead" || req.Tab != "proj/tab-dead" || !req.Background {
		t.Fatalf("request = %+v", req)
	}
}

func TestStartNeedsAgent(t *testing.T) {
	if _, err := Plan(Input{Action: Start, Project: "proj", Origin: "owner"}); err == nil {
		t.Fatal("start without --agent must be refused")
	}
}

func TestStopWritesRequestAndReceipt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	rows := Rows(ledger(), "proj", alive)
	req, err := Plan(Input{Action: Stop, Project: "proj", Selector: "tab-live", Note: "wip saved", Rows: rows, Lanes: ledger(), Alive: alive, Origin: "admiral"})
	if err != nil {
		t.Fatal(err)
	}
	rc, err := Submit(dir, req)
	if err != nil {
		t.Fatal(err)
	}
	if rc.Status != StatusRequested || rc.RequestID != req.ID {
		t.Fatalf("receipt = %+v", rc)
	}
	if _, err := os.Stat(filepath.Join(dir, "lane_requests", req.ID+".json")); err != nil {
		t.Fatalf("request file: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "lane_receipts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var got Receipt
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &got); err != nil || got.Action != Stop || got.Origin != "admiral" {
		t.Fatalf("receipt line %q err=%v", raw, err)
	}
	if !req.ExpiresAt.After(time.Now()) {
		t.Fatal("request must carry a future expiry")
	}
}

func TestRefusalWritesReceiptAndNoRequest(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	if _, err := Refuse(dir, Stop, "proj", "lane control requires the current registered Admiral"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "lane_requests")); err == nil {
		t.Fatal("a refusal must not stage a request")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "lane_receipts.jsonl"))
	if !strings.Contains(string(raw), `"status":"refused"`) {
		t.Fatalf("receipt = %q", raw)
	}
}
