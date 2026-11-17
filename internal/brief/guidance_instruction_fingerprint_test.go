package brief

import (
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/instructions"
)

// Commandem's own guidance write must refresh the instruction fingerprint so
// the outside-edit alert never fires on `brief --apply` (spec test 7).
func TestGuidanceApplyRecordsOwnWriteFingerprint(t *testing.T) {
	root := guidanceCoreFixture(t, false)
	plan, err := PlanGuidance(root, "new directives", true, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.Apply(WriteOrigin{Writer: "brief_apply", Trigger: "explicit"}); err != nil {
		t.Fatal(err)
	}
	sf, err := instructions.LoadStore(instructions.DefaultPaths())
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(root)
	fp := sf.Files[filepath.Join(real, "CLAUDE.md")]
	if fp == nil || fp.Origin != instructions.OriginCommandemWrite {
		t.Fatalf("no commandem_write fingerprint for CLAUDE.md: %+v", sf.Files)
	}
}
