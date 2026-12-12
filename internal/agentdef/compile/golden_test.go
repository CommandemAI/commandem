package compile

// TestGolden compiles the two fixtures (blankFixture, deepResearcherFixture)
// for every engine target and compares each rendered file against a
// checked-in golden under testdata/compile/. This is the acceptance test
// named "per-engine golden files" in the agent builder design note (internal)'s A3 row.
//
// Determinism: claude's disallowedTools depends on the project's effective
// fleet policy (internal/policy), which reads COMMANDEM_HOME/HOME state --
// so every case runs under an isolated, freshly empty COMMANDEM_HOME (no
// project commandem.toml, no global policy.toml), exactly like
// internal/policy's own tests (t.Setenv("COMMANDEM_HOME", t.TempDir())).
// With no overrides, the effective deny set is always the full default
// floor (policy.DefaultFloor()), which contains no path or other
// machine-specific text, so the golden bytes are stable across machines and
// runs despite the random temp dir.
//
// Update / regenerate:
//
//	COMMANDEM_UPDATE_GOLDEN=1 go test ./internal/agentdef/compile/... -run TestGolden
import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

func TestGolden(t *testing.T) {
	update := os.Getenv("COMMANDEM_UPDATE_GOLDEN") == "1"
	goldenDir := filepath.Join("testdata", "compile")

	fixtures := map[string]agentdef.Definition{
		"blank":           blankFixture(),
		"deep-researcher": deepResearcherFixture(),
	}

	for fixtureName, def := range fixtures {
		def := def
		for _, target := range EngineTargets() {
			target := target
			t.Run(fixtureName+"_"+string(target), func(t *testing.T) {
				t.Setenv("COMMANDEM_HOME", t.TempDir())
				workingDir := t.TempDir()

				plan, err := Compile(def, target, workingDir)
				var got string
				if err != nil {
					// A refusal (e.g. deep-researcher's claude model id on
					// the codex target, TestCodexRefusesClaudeModel) is
					// itself a stable, goldenable outcome -- it documents
					// the refusal's exact wording the same way a successful
					// render documents its bytes.
					got = "ERROR: " + err.Error() + "\n"
				} else {
					got = renderPlanForGolden(plan)
				}
				goldenPath := filepath.Join(goldenDir, fixtureName+"_"+string(target)+".golden")

				if update {
					if err := os.MkdirAll(goldenDir, 0o755); err != nil {
						t.Fatalf("mkdir testdata/compile: %v", err)
					}
					if err := os.WriteFile(goldenPath, []byte(got), 0o644); err != nil {
						t.Fatalf("write golden %s: %v", goldenPath, err)
					}
					t.Logf("wrote golden: %s", goldenPath)
					return
				}

				wantBytes, err := os.ReadFile(goldenPath)
				if err != nil {
					t.Fatalf("golden file missing (%s); run with COMMANDEM_UPDATE_GOLDEN=1 to generate: %v", goldenPath, err)
				}
				want := string(wantBytes)
				if got != want {
					t.Errorf("output mismatch for %q (re-run with COMMANDEM_UPDATE_GOLDEN=1 to regenerate):\n--- want ---\n%s\n--- got ---\n%s", goldenPath, want, got)
				}
			})
		}
	}
}

// renderPlanForGolden flattens a Plan into one deterministic text block:
// each file's path + bytes, then every warning's field + message (sorted by
// nothing -- callers append in a fixed, deterministic order already, since
// every compiler builds its warning slice in fixed field order). This lets
// one golden file capture both "what got written" and "what got dropped and
// why" for a fixture/engine pair.
func renderPlanForGolden(plan Plan) string {
	out := "target: " + string(plan.Target) + "\n"
	for _, f := range plan.Files {
		out += "=== file: " + f.Path + " (hash " + f.MarkerHash + ") ===\n"
		out += string(f.Data)
		if len(f.Data) == 0 || f.Data[len(f.Data)-1] != '\n' {
			out += "\n"
		}
	}
	if len(plan.Files) == 0 {
		out += "(no files)\n"
	}
	for _, w := range plan.Warnings {
		out += "WARNING[" + w.Field + "]: " + w.Message + "\n"
	}
	return out
}
