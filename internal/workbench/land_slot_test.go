package workbench

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `workbench land claude-4 Commandem` said "no workbench for" while `ls`
// listed the slot: land looked up by the agent/<slot> branch only, and a
// reused slot sits on a task branch (agent/claude-4-ui-fixes). Land must
// resolve a pool slot by its folder exactly as ls does.
func TestLandAndReportResolvesReusedPoolSlotByFolder(t *testing.T) {
	repo := newRepo(t)
	dir := DirFor(repo, "Proj", "claude-4")
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "worktree", "add", dir, "-b", "agent/claude-4-ui-fixes")

	var out bytes.Buffer
	if err := LandAndReport(&out, "Proj", repo, "claude-4", false, nil, nil, nil, nil); err != nil {
		t.Fatalf("land of a reused slot must resolve it: %v", err)
	}
	if !strings.Contains(out.String(), "agent/claude-4-ui-fixes") {
		t.Fatalf("land output must name the slot's real branch: %q", out.String())
	}

	// Control: a name that is not a pool slot of this project still misses.
	if err := LandAndReport(&out, "Proj", repo, "claude-9", false, nil, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "no workbench for") {
		t.Fatalf("unknown slot must still be refused: %v", err)
	}
}
