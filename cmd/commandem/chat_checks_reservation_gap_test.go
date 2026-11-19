package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatchecks"
)

func TestChatCheckAbandonedReservationDoesNotRestoreOldPassOrBreakRecovery(t *testing.T) {
	_, v := chatCheckFixture(t)
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "gap-session", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	healthy, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || healthy.Status != "verified" {
		t.Fatalf("healthy real gate: %+v %v", healthy, err)
	}
	path := filepath.Join(history.Root, v.ID, "scope.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	metadata["check_sequence"] = json.RawMessage("2")
	reserved, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	// Exact post-reservation/pre-record persisted state, without killing a
	// process or asserting that a missing record proves a particular crash.
	if err := os.WriteFile(path, reserved, 0600); err != nil {
		t.Fatal(err)
	}
	d, err := history.Debrief(context.Background(), v.ID)
	if err != nil || d.Status != "inconclusive" || d.Checks != 2 || d.Latest == nil || d.Latest.Sequence != 2 || !strings.Contains(d.Latest.Reason, "no saved result") {
		t.Fatalf("abandoned reservation must be explicit, not old pass/unavailable: %+v %v", d, err)
	}
	got, err := history.Summary(v.Project, v.Root)
	if err != nil || got.Status != "available" || got.Linked != 1 || got.Verified != 0 || got.Unverified != 1 {
		t.Fatalf("gap broke project counts: %+v %v", got, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(reserved) {
		t.Fatal("read-side gap handling rewrote metadata")
	}
	files, err := filepath.Glob(filepath.Join(history.Root, v.ID, "checks", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("invented persisted attempt: %v %v", files, err)
	}
	next, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || next.Status != "verified" || next.Sequence != 3 {
		t.Fatalf("new real check could not recover: %+v %v", next, err)
	}
	d, err = history.Debrief(context.Background(), v.ID)
	if err != nil || d.Status != "verified" || d.Checks != 3 || d.Latest.Sequence != 3 {
		t.Fatalf("new evidence/history: %+v %v", d, err)
	}
	got, err = history.Summary(v.Project, v.Root)
	if err != nil || got.Verified != 1 || got.Unverified != 0 {
		t.Fatalf("new current verdict unavailable: %+v %v", got, err)
	}
}
