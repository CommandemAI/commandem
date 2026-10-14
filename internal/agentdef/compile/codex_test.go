package compile

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// TestCodexRefusesClaudeModel is the named A3 acceptance test. RED against
// a stub that would happily write model = "claude-opus-5-5" into a codex
// TOML file; GREEN here: codex is an OpenAI-provider engine (confirmed via
// learn.chatgpt.com/docs/agent-configuration/subagents, fetched 2026-10-13:
// "Custom agents inherit the parent's permissions, PROVIDER, and MCP
// servers but cannot override those settings" -- a claude id would be a
// guaranteed engine mismatch at spawn, not merely an untested value), so
// Compile refuses outright rather than emitting a file that cannot work.
func TestCodexRefusesClaudeModel(t *testing.T) {
	def := blankFixture()
	def.Model.ID = "claude-opus-5-5"

	_, err := Compile(def, agentdef.CompileCodex, t.TempDir())
	if err == nil {
		t.Fatal("Compile(codex) with a claude model id must be refused")
	}
	if !strings.Contains(err.Error(), "claude") {
		t.Errorf("refusal error should name the offending model id, got: %v", err)
	}

	// An OpenAI-shaped id, and an empty one (inherit), must both compile
	// cleanly -- the refusal is specific to a claude id, not to having any
	// model set at all.
	def.Model.ID = "gpt-6.1-sol"
	if _, err := Compile(def, agentdef.CompileCodex, t.TempDir()); err != nil {
		t.Fatalf("Compile(codex) with an OpenAI model id should succeed: %v", err)
	}
	def.Model.ID = ""
	if _, err := Compile(def, agentdef.CompileCodex, t.TempDir()); err != nil {
		t.Fatalf("Compile(codex) with no model id should succeed: %v", err)
	}
}

// TestCodexNeverEmitsInheritedFields: sandbox_mode and mcp_servers do not
// override the parent session when placed in a codex custom-agent TOML
// file (the documented correction recorded in codex.go's codexFile doc
// comment) -- so compile must never write either key, and must instead
// warn that the definition's permission/MCP settings were not applied to
// this target.
func TestCodexNeverEmitsInheritedFields(t *testing.T) {
	def := deepResearcherFixture()
	def.Model.ID = "gpt-6.1-sol" // avoid the claude-model refusal; MCP/permissions are this test's subject

	plan, err := Compile(def, agentdef.CompileCodex, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(codex) = %v", err)
	}
	data := string(plan.Files[0].Data)
	if strings.Contains(data, "sandbox_mode") {
		t.Errorf("codex subagent files cannot set sandbox_mode; it must never appear:\n%s", data)
	}
	if strings.Contains(data, "mcp_servers") {
		t.Errorf("codex subagent files cannot scope mcp_servers; it must never appear:\n%s", data)
	}

	var sawMCPWarning, sawPermissionWarning bool
	for _, w := range plan.Warnings {
		if w.Field == "mcp_servers" {
			sawMCPWarning = true
		}
		if w.Field == "permissions.allow_web" {
			sawPermissionWarning = true
		}
	}
	if !sawMCPWarning {
		t.Error("expected a warning disclosing that mcp_servers was not applied")
	}
	if !sawPermissionWarning {
		t.Error("expected a warning disclosing that allow_web was not applied")
	}
}

// TestCodexShellToolReflectsPlanMode: the one real capability lever this
// format has (features.shell_tool) must be false for a plan-mode
// definition and absent (codex's own default) otherwise.
func TestCodexShellToolReflectsPlanMode(t *testing.T) {
	def := blankFixture()
	def.Permissions.Mode = agentdef.PermissionPlan

	plan, err := Compile(def, agentdef.CompileCodex, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(codex) = %v", err)
	}
	data := string(plan.Files[0].Data)
	if !strings.Contains(data, "shell_tool = false") {
		t.Errorf("plan mode must set features.shell_tool = false:\n%s", data)
	}

	def.Permissions.Mode = agentdef.PermissionEdit
	plan, err = Compile(def, agentdef.CompileCodex, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(codex) = %v", err)
	}
	if strings.Contains(string(plan.Files[0].Data), "shell_tool") {
		t.Errorf("edit mode with bash allowed must leave features.shell_tool unset (codex's own default applies):\n%s", plan.Files[0].Data)
	}
}
