package compile

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// TestLocalCompileValidatesButWritesNothing: local has no target file
// (local.go's doc comment), but Compile still runs agentdef.Validate on its
// way there, so an invalid definition is caught here exactly like every
// other target rather than silently accepted because "there's nothing to
// write anyway".
func TestLocalCompileValidatesButWritesNothing(t *testing.T) {
	def := blankFixture()
	plan, err := Compile(def, agentdef.CompileLocal, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(local) = %v", err)
	}
	if len(plan.Files) != 0 || len(plan.Warnings) != 0 {
		t.Fatalf("local target must produce no files and no warnings, got %+v", plan)
	}

	def.Schema = "garbage"
	if _, err := Compile(def, agentdef.CompileLocal, t.TempDir()); err == nil {
		t.Fatal("Compile(local) with an invalid definition must still fail validation")
	}
}
