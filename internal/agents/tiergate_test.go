package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestTierDecision(t *testing.T) {
	base := TierInput{Pref: "delegate", Super: roles.Binding{Agent: "claude", Model: "opus"}, Worker: roles.Binding{Agent: "claude", Model: "sonnet"}, SessionModel: "claude-opus-4-6", ToolName: "Edit"}
	for _, tc := range []struct {
		name   string
		change func(*TierInput)
		deny   bool
	}{
		{"off", func(i *TierInput) { i.Pref = "off" }, false},
		{"unknown", func(i *TierInput) { i.SessionModel = "" }, false},
		{"subagent", func(i *TierInput) { i.Subagent = true }, false},
		{"super worker", func(i *TierInput) { i.Subagent = true; i.Worker.Model = "claude-opus-4-6" }, true},
		{"plan", func(i *TierInput) { i.PermissionMode = "plan" }, false},
		{"edit", func(i *TierInput) {}, true},
		{"read", func(i *TierInput) { i.ToolName = "Read" }, false},
		{"worker parent", func(i *TierInput) { i.SessionModel = "sonnet" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.change(&in)
			deny, _ := TierDecision(in)
			if deny != tc.deny {
				t.Fatalf("deny=%v want %v", deny, tc.deny)
			}
		})
	}
	for _, tool := range []string{"Edit", "Write", "MultiEdit", "NotebookEdit"} {
		in := base
		in.ToolName = tool
		deny, reason := TierDecision(in)
		if !deny || !strings.Contains(reason, "claude/sonnet") || !strings.Contains(reason, "SendMessage") || !strings.Contains(reason, "spawn") {
			t.Fatalf("%s: %v %s", tool, deny, reason)
		}
	}
	in := base
	in.Worker = roles.Binding{Agent: "codex", Model: "gpt-5-codex"}
	_, reason := TierDecision(in)
	if !strings.Contains(reason, "codex/gpt-5-codex") || !strings.Contains(reason, "handoff --role worker") {
		t.Fatal(reason)
	}
	for _, tc := range []struct {
		command string
		deny    bool
	}{
		{"echo hi > f", true}, {"echo hi >> f", true}, {"cat <<EOF", true},
		{"cp a b", true}, {"true; mv a b", true}, {"rm f", true}, {"mkdir d", true}, {"touch f", true}, {"chmod +x f", true},
		{"curl url -o f", true}, {"sd a b f", true}, {"sed -i 's/a/b/' f", true}, {"echo hi | tee f", true},
		{"echo hi > 'a b'", true}, {"git commit -m x", false}, {"go test ./...", false}, {"echo hi", false},
		{"cat f > /dev/null", false}, {"cmd 2>&1", false}, {"rg -o pattern f", false}, {"grep -o pattern f", false},
		{`echo "rm f; sed -i x; cmd > f"`, false}, {`cat f > "/dev/null"`, false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			in := base
			in.ToolName = "Bash"
			in.ToolInput = map[string]any{"command": tc.command}
			deny, _ := TierDecision(in)
			if deny != tc.deny {
				t.Fatalf("deny=%v want %v", deny, tc.deny)
			}
		})
	}
}

func TestTierGateWritesWorkerSubagentOnce(t *testing.T) {
	dir := t.TempDir()
	worker := roles.Binding{Agent: "claude", Model: "sonnet"}
	created, err := EnsureWorkerSubagent(dir, worker)
	if err != nil || !created {
		t.Fatalf("%v %v", created, err)
	}
	path := filepath.Join(dir, ".claude", "agents", "worker.md")
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), `model: "sonnet"`) {
		t.Fatalf("%s %v", b, err)
	}
	if !strings.Contains(string(b), "reply ESCALATE: <question> and stop") {
		t.Fatal("worker lacks escalation instruction", string(b))
	}
	const owned = "user-owned worker definition\n"
	if err := os.WriteFile(path, []byte(owned), 0600); err != nil {
		t.Fatal(err)
	}
	created, err = EnsureWorkerSubagent(dir, roles.Binding{Agent: "claude", Model: "haiku"})
	if err != nil || created {
		t.Fatalf("%v %v", created, err)
	}
	b, err = os.ReadFile(path)
	if err != nil || string(b) != owned {
		t.Fatalf("overwrote worker: %s %v", b, err)
	}
}

func TestTierGateSpawnAndReadWarning(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := support.SavePreferences(support.Preferences{RolesEnforceEdits: "delegate", RolesReadCapLines: 2}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	env, hook, err := TierSpawn(dir, "opus")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(env, "\n"), "COMMANDEM_TIER_SESSION_MODEL=opus") || !strings.Contains(strings.Join(env, "\n"), "CLAUDE_CODE_SUBAGENT_MODEL=sonnet") || !strings.Contains(hook, "--tier-only") {
		t.Fatalf("%v %s", env, hook)
	}
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("a\nb\nc\n"), 0600); err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"file_path": "f"}
	if !strings.Contains(TierReadWarning(dir, "Read", input, 2), "WARN") {
		t.Fatal("missing warning")
	}
	input["limit"] = 1
	if TierReadWarning(dir, "Read", input, 2) != "" {
		t.Fatal("ranged read warned")
	}
}
