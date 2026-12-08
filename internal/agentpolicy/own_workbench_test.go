package agentpolicy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// A lane's chat runs as its base project (the primary checkout) while the
// coordination rules send it to work in its own registered workbench under
// ~/Code/worktrees. personalWrite (9046f9d15) read every truncating write
// there as a write to the owner's own work and asked (2026-12-08: a heredoc
// writing a Swift test in the lane's workbench timed out at the gate). The
// base project's own registered workbenches now count as its workspace for
// personalWrite only. Controls: another project's tree, another project's
// workbench, and a symlink or .. that escapes the workbench still ask.
func TestOwnWorkbenchIsWorkspaceForPersonalWrite(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	primary := filepath.Join(home, "Code", "Commandem")
	own := filepath.Join(home, "Code", "worktrees", "commandem-claude-4")
	otherProject := filepath.Join(home, "Code", "Pathem")
	otherBench := filepath.Join(home, "Code", "worktrees", "pathem-claude-1")
	for _, d := range []string{primary, filepath.Join(own, "Tests"), otherProject, otherBench} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// A symlink inside the own workbench that points at another project.
	if err := os.Symlink(otherProject, filepath.Join(own, "escape")); err != nil {
		t.Fatal(err)
	}
	classify := func(benches []string, c string) []Hit {
		return ClassifyProtected(ProtectedQuery{
			PostureQuery:   PostureQuery{Home: home, Cwd: primary, Tool: "Bash", Command: c},
			ProjectRoot:    primary,
			OwnWorkbenches: benches,
		})
	}
	wipe := func(hits []Hit) bool {
		for _, h := range hits {
			if h.Entry == policy.EntryApprovalWipe {
				return true
			}
		}
		return false
	}
	heredoc := "cd " + own + " && cat > Tests/MeterTests.swift <<'EOF'\n@testable import X\nEOF"

	// The instrument discriminates: with no own workbench named, the same write asks.
	if !wipe(classify(nil, heredoc)) {
		t.Fatal("INVALID_INSTRUMENT: without OwnWorkbenches the workbench write must still ask")
	}
	// (a) its own workbench: allowed.
	if hits := classify([]string{own}, heredoc); wipe(hits) {
		t.Errorf("(a) a write into the chat's own workbench still asks: %+v", hits)
	}
	if hits := classify([]string{own}, "echo x > "+filepath.Join(own, "notes.txt")); wipe(hits) {
		t.Errorf("(a) an absolute write into the own workbench still asks: %+v", hits)
	}
	for name, c := range map[string]string{
		"(b) another project's tree":      "echo x > " + filepath.Join(otherProject, "notes.txt"),
		"(c) another project's workbench": "cd " + otherBench + " && cat > x.swift <<'EOF'\nx\nEOF",
		"(d) a symlink out of the bench":  "cd " + own + " && echo x > escape/notes.txt",
		"(d) a .. out of the bench":       "cd " + own + " && echo x > ../pathem-claude-1/notes.txt",
		"(d) an absolute .. escape":       "echo x > " + own + "/../../Pathem/notes.txt",
	} {
		if !wipe(classify([]string{own}, c)) {
			t.Errorf("%s: no longer asks: %q", name, c)
		}
	}
}
