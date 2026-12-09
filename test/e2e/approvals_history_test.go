package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func TestApprovalsHistoryBinary(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	state := filepath.Join(home, "private-state")
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	mk := func(stage, outcome string, ago time.Duration) interactionevents.Event {
		return interactionevents.Event{SchemaVersion: 1, ID: "evt-" + stage, ApprovalID: "appr-1", Family: "approval",
			Stage: stage, Outcome: outcome, Provider: "claude", ActionClass: "command", ProjectID: "Demo",
			SessionID: "sess1234567890", CommandHead: "git rebase", Producer: "go_proxy", Redaction: "content-free",
			ObservedAt: now.Add(-ago)}
	}
	presented := mk("presented", "", 9*time.Minute)
	presented.Reason, presented.Surface = "mode_default", "chat"
	resolved := mk("resolved", "allow", 8*time.Minute)
	resolved.Source = "desktop_chat"
	quiet := mk("requested", "", 3*time.Minute)
	quiet.ApprovalID, quiet.ID, quiet.CommandHead = "appr-2", "evt-q", "ls"
	old := mk("requested", "", 5*time.Hour)
	old.ApprovalID, old.ID = "appr-old", "evt-old"
	var data []byte
	for _, e := range []interactionevents.Event{mk("requested", "", 10*time.Minute), presented, resolved, quiet, old} {
		if err := e.Validate(); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(e)
		data = append(append(data, raw...), '\n')
	}
	if err := os.WriteFile(filepath.Join(state, "interaction_go.jsonl"), data, 0600); err != nil {
		t.Fatal(err)
	}
	before := explanationFixtureSnapshot(t, home)

	out, errs, code := runExplanationBinary(t, home, state, "approvals", "--history", "--since", "2h", "--json")
	var got struct {
		History []struct {
			ApprovalID  string `json:"approval_id"`
			CommandHead string `json:"command_head"`
			Reason      string `json:"reason"`
			Outcome     string `json:"outcome"`
			Presented   bool   `json:"presented"`
			Session     string `json:"session"`
		} `json:"history"`
	}
	if code != 0 || errs != "" || json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("history failed: code=%d err=%q out=%q", code, errs, out)
	}
	if len(got.History) != 2 || got.History[0].ApprovalID != "appr-2" || got.History[1].ApprovalID != "appr-1" {
		t.Fatalf("want appr-2 then appr-1 within 2h, got %+v", got.History)
	}
	a := got.History[1]
	if a.CommandHead != "git rebase" || a.Reason != "mode_default" || a.Outcome != "allow" || !a.Presented || a.Session != "sess1234" {
		t.Fatalf("bad joined row: %+v", a)
	}
	if got.History[0].Presented || got.History[0].Outcome != "pending" {
		t.Fatalf("bad quiet row: %+v", got.History[0])
	}

	out, _, code = runExplanationBinary(t, home, state, "approvals", "--history", "--presented", "--json")
	if code != 0 || strings.Count(out, `"approval_id"`) != 1 || !strings.Contains(out, "appr-1") {
		t.Fatalf("--presented filter failed: code=%d out=%s", code, out)
	}
	out, _, code = runExplanationBinary(t, home, state, "approvals", "--history")
	if code != 0 || !strings.Contains(out, "git rebase") {
		t.Fatalf("text table failed: code=%d out=%s", code, out)
	}
	if _, _, code = runExplanationBinary(t, home, state, "approvals", "--history", "--since", "bogus"); code == 0 {
		t.Fatal("bad --since accepted")
	}
	if !reflect.DeepEqual(before, explanationFixtureSnapshot(t, home)) {
		t.Fatal("history changed private state")
	}
}
