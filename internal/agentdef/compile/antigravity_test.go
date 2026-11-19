package compile

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// TestAntigravityTargetPath is the correction this unit found: the real
// target is a PER-AGENT DIRECTORY (.agents/agents/<slug>/agent.md), not a
// flat .agents/agents/<slug>.md file as the design doc originally claimed
// -- confirmed against the installed agy 1.3.4 binary's own
// "{workspace}/.agents/agents/{agent_name}/" format string and its
// "failed to write agent.md"/"failed to format agent.md" error strings.
func TestAntigravityTargetPath(t *testing.T) {
	def := blankFixture()
	plan, err := Compile(def, agentdef.CompileAntigravity, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(antigravity) = %v", err)
	}
	want := ".agents/agents/blank/agent.md"
	if got := filepath.ToSlash(plan.Files[0].Path); got != want {
		t.Errorf("antigravity target path = %q; want %q", got, want)
	}
}

// TestAntigravityModelFallback: an id outside inherit|flash|pro falls back
// to "inherit" with a warning (never refused, unlike codex -- section 2.2's
// documented "other ids become inherit + warning").
func TestAntigravityModelFallback(t *testing.T) {
	def := blankFixture()
	def.Model.ID = "claude-opus-5-5"

	plan, err := Compile(def, agentdef.CompileAntigravity, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(antigravity) with an out-of-vocabulary model id must not be refused: %v", err)
	}
	if !strings.Contains(string(plan.Files[0].Data), "model: inherit") {
		t.Errorf("expected model: inherit fallback:\n%s", plan.Files[0].Data)
	}
	found := false
	for _, w := range plan.Warnings {
		if w.Field == "model.id" && strings.Contains(w.Message, "claude-opus-5-5") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a model.id warning naming the rejected id, got %+v", plan.Warnings)
	}

	for _, ok := range []string{"", "inherit", "flash", "pro"} {
		def.Model.ID = ok
		plan, err := Compile(def, agentdef.CompileAntigravity, t.TempDir())
		if err != nil {
			t.Fatalf("Compile(antigravity) model=%q = %v", ok, err)
		}
		for _, w := range plan.Warnings {
			if w.Field == "model.id" {
				t.Errorf("model=%q is in vocabulary and must not warn, got %+v", ok, w)
			}
		}
	}
}

// TestAntigravityCommandExecutionPolicy locks in the confirmed field name
// (changelog-verified, caps.go) and the design doc's chosen value mapping.
func TestAntigravityCommandExecutionPolicy(t *testing.T) {
	def := blankFixture()
	def.Permissions.Mode = agentdef.PermissionPlan
	plan, err := Compile(def, agentdef.CompileAntigravity, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(antigravity) = %v", err)
	}
	// yaml.v3 quotes "off" ("commandExecutionPolicy: \"off\""): YAML 1.1
	// treats a bare off/on/yes/no as a boolean, and this field's schema
	// wants the STRING "off" -- the quoting is the Norway-problem-avoidance
	// behavior this project's own YAML doctrine (F1, TestYAMLNorwayRefused)
	// wants, not a bug to work around.
	if !strings.Contains(string(plan.Files[0].Data), `commandExecutionPolicy: "off"`) {
		t.Errorf("plan mode must set commandExecutionPolicy: off:\n%s", plan.Files[0].Data)
	}

	def.Permissions.Mode = agentdef.PermissionEdit
	plan, err = Compile(def, agentdef.CompileAntigravity, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(antigravity) = %v", err)
	}
	if !strings.Contains(string(plan.Files[0].Data), "commandExecutionPolicy: sandbox") {
		t.Errorf("edit mode must set commandExecutionPolicy: sandbox:\n%s", plan.Files[0].Data)
	}
}

// TestAntigravityWriteVerifiedViaBinary: `write` maps to write_to_file, the
// one capability this unit confirmed against the installed binary's own
// embedded strings rather than the (incomplete) official docs -- see
// caps.go's antigravityCapability doc comment.
func TestAntigravityWriteVerifiedViaBinary(t *testing.T) {
	def := blankFixture()
	def.Tools.Allow = []string{"write"}
	plan, err := Compile(def, agentdef.CompileAntigravity, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(antigravity) = %v", err)
	}
	if len(plan.Warnings) != 0 {
		t.Fatalf("write is verified; expected no warnings, got %+v", plan.Warnings)
	}
	if !strings.Contains(string(plan.Files[0].Data), "write_to_file") {
		t.Errorf("expected write_to_file in the rendered file:\n%s", plan.Files[0].Data)
	}
}
