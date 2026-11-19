package compile

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentdef/templates"
)

func TestOwnerEyeDoctorClaudeModelMismatchIsExplicit(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	doc, err := templates.Store().LoadTemplate("owners-eye-doctor")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(doc.Definition, agentdef.CompileClaude, t.TempDir()); err != nil {
		t.Fatalf("healthy declared Claude target failed: %v", err)
	}
	if _, err := Compile(doc.Definition, agentdef.CompileCodex, t.TempDir()); err == nil || !strings.Contains(err.Error(), "engine mismatch") || !strings.Contains(err.Error(), "claude-sonnet-5") {
		t.Fatalf("pinned Claude id must receive explicit Codex engine-mismatch refusal: %v", err)
	}
	// The opposite remains compilable; refusal is the declared model pairing,
	// not a blanket exception that silently ignores all Codex failures.
	def := doc.Definition
	def.Model.ID = ""
	if _, err := Compile(def, agentdef.CompileCodex, t.TempDir()); err != nil {
		t.Fatalf("healthy inherited-model Codex target failed: %v", err)
	}
}
