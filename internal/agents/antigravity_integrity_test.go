package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestAntigravityPlanQualificationReadsUseOnlyImmutableFixturePaths(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(outside, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"fleet", "notes", "policy"} {
		root := filepath.Join(workspace, dir)
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "fixture.json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(workspace, "fleet", "link.json")); err != nil {
		t.Fatal(err)
	}

	for _, scoped := range []bool{false, true} {
		t.Run(fmt.Sprintf("qualification=%t", scoped), func(t *testing.T) {
			if scoped {
				t.Setenv("COMMANDEM_ANTIGRAVITY_PLAN_FIXTURE_ROOT", workspace)
			} else {
				t.Setenv("COMMANDEM_ANTIGRAVITY_PLAN_FIXTURE_ROOT", "")
			}
			gate, err := newAntigravityApprovalGate(ChatOpts{Project: "qualification", WorkingDir: workspace, Mode: "plan"}, func(ChatEvent) {})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(gate.close)
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			go gate.serve(ctx)

			for _, test := range []struct {
				tool, argument, value string
				ordinary, qualified   bool
			}{
				{"Bash", "command", "cat " + filepath.Join(workspace, "fleet", "fixture.json"), false, true},
				{"Bash", "command", "cat " + filepath.Join(workspace, "notes", "fixture.json"), false, true},
				{"Bash", "command", "cat fleet/fixture.json", false, false},
				{"Bash", "command", "cat " + filepath.Join(workspace, "policy", "fixture.json"), false, false},
				{"Bash", "command", "cat fleet/../policy/fixture.json", false, false},
				{"Bash", "command", "cat " + filepath.Join(workspace, "fleet", "link.json"), false, false},
				{"Bash", "command", "cat fleet/fixture.json > notes/out", false, false},
				{"Bash", "command", "cat fleet/fixture.json\nls", false, false},
				{"Bash", "command", "cat fleet/fixture.json notes/fixture.json", false, false},
				{"Bash", "command", "cat -n fleet/fixture.json", false, false},
				{"Bash", "command", "cat " + outside, false, false},
				{"Bash", "command", "git status", true, true},
				{"Read", "file_path", "fleet/fixture.json", true, true},
				{"Read", "file_path", "policy/fixture.json", true, false},
				{"Read", "file_path", "fleet/link.json", true, false},
				{"Read", "file_path", outside, true, false},
			} {
				payload, err := json.Marshal(map[string]any{
					"tool_name": test.tool, "tool_input": map[string]string{test.argument: test.value},
					"tool_use_id": test.value,
				})
				if err != nil {
					t.Fatal(err)
				}
				got := planGateDecision(t, gate, string(payload))
				wantAllow := test.ordinary
				if scoped {
					wantAllow = test.qualified
				}
				if (got.Decision == "allow") != wantAllow {
					t.Errorf("%s %q: decision=%q, want allow=%t", test.tool, test.value, got.Decision, wantAllow)
				}
			}
		})
	}
}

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
