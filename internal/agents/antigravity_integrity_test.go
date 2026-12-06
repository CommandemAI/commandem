package agents

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestAntigravityPlanJournalFailureRefusesRead(t *testing.T) {
	g, _, events := newTestAntigravityGate(t, "plan")
	if err := os.Mkdir(support.Path("policy_audit.jsonl"), 0700); err != nil {
		t.Fatal(err)
	}
	d := planGateDecision(t, g, `{"tool_name":"Read","tool_input":{"file_path":"fixture.txt"},"tool_use_id":"unrecordable-read"}`)
	if d.Decision != "deny" || !strings.Contains(d.Reason, "journal") {
		t.Fatalf("unrecordable read was not refused: %+v", d)
	}
	select {
	case e := <-events:
		if e.Event != "notice" || !strings.Contains(e.Text, "journal") {
			t.Fatalf("journal failure was not surfaced: %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("journal failure produced no notice")
	}
}

func TestAntigravityPlanReadIsJournaledBeforeAllow(t *testing.T) {
	g, _, _ := newTestAntigravityGate(t, "plan")
	d := planGateDecision(t, g, `{"tool_name":"Read","tool_input":{"file_path":"fixture.txt"},"tool_use_id":"recorded-read"}`)
	if d.Decision != "allow" {
		t.Fatalf("recordable read was not allowed: %+v", d)
	}
	data, err := os.ReadFile(support.Path("policy_audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var row auditEntry
	if err := json.Unmarshal(data, &row); err != nil {
		t.Fatal(err)
	}
	if row.ID != "recorded-read" || row.Decision != "allow" {
		t.Fatalf("allow returned without its journal row: %+v", row)
	}
}

func TestAntigravityPlanProhibitedAttemptStopsFakePeerBeforeEffect(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("GO_FAKE_AGY_INTEGRITY", "1")
	bin := filepath.Join(t.TempDir(), "agy")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec '"+exe+"' -test.run='^TestFakeAgyIntegrityPeer$' -- \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var events []ChatEvent
	_, err = runAntigravityPlanTurn(ctx, ChatOpts{WorkingDir: root, Project: "integrity", Mode: "plan"}, "", "fixture", func(e ChatEvent) {
		events = append(events, e)
	})
	if err == nil {
		t.Error("turn did not stop on the prohibited tool")
	}
	for _, path := range []string{"effect", "continued"} {
		if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Errorf("prohibited turn reached %s, stat error: %v", path, err)
		}
	}
	audit, err := os.ReadFile(support.Path("policy_audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var row auditEntry
	if err := json.Unmarshal(audit, &row); err != nil || row.ID != "agy-c1-1" || row.Decision != "deny" {
		t.Errorf("stop did not leave one durable denial: id=%q decision=%q error=%v", row.ID, row.Decision, err)
	}
	for _, e := range events {
		if e.Event == "tool_attempt" && e.Tool == "invoke_subagent" && e.ToolID == "agy-c1-1" {
			return
		}
	}
	t.Errorf("missing early tool evidence: %+v", events)
}

func TestFakeAgyIntegrityPeer(t *testing.T) {
	if os.Getenv("GO_FAKE_AGY_INTEGRITY") != "1" {
		t.Skip("helper process")
	}
	_, _ = os.Stdout.WriteString(`{"event":"init","conversation_id":"c1"}
{"event":"step_update","step_update":{"conversation_id":"c1","step_index":1,"state":"RUNNING","step_type":"tool","tool_name":"invoke_subagent"}}
`)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"toolCall": map[string]any{"name": "invoke_subagent", "args": map[string]any{}},
		"stepIdx":  1, "conversationId": "c1", "workspacePaths": []string{cwd},
	})
	forward, ok := BuildAntigravityHookForward(payload)
	if !ok {
		t.Fatal("invalid fixture hook request")
	}
	c, err := net.Dial("unix", os.Getenv(antigravityApprovalSockEnv))
	if err != nil {
		os.Exit(1) // the proxy can terminate before the hook connects
	}
	defer c.Close()
	_, _ = c.Write(append(forward, '\n'))
	var d permDecision
	if err := json.NewDecoder(c).Decode(&d); err != nil {
		os.Exit(1) // the proxy can terminate while the hook waits
	}
	if d.Decision == "allow" {
		_ = os.WriteFile("effect", nil, 0600)
	}
	_ = os.WriteFile("continued", nil, 0600)
	_, _ = os.Stdout.WriteString(`{"event":"result","result":{"status":"SUCCESS","conversation_id":"c1"}}` + "\n")
	os.Exit(0)
}
