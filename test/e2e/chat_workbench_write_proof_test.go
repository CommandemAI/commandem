package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFullChatWorkbenchWriteRequiresCreationProof(t *testing.T) {
	e := newSecEnv(t)
	e.project = filepath.Join(e.home, "Code", "fixture")
	if err := os.MkdirAll(e.project, 0o700); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(e.project, "commandem.toml"), "name = \"sec-proj\"\n")
	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com", "commit", "-q", "--allow-empty", "-m", "fixture"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = e.project, e.env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git test fixture: %v: %s", err, out)
		}
	}
	if _, stderr, code := e.run(nil, "add", e.project); code != 0 {
		t.Fatalf("register test project: exit %d: %s", code, stderr)
	}
	if _, stderr, code := e.run(nil, "workbench", "new", "codex-1", "sec-proj"); code != 0 {
		t.Fatalf("create test workbench: exit %d: %s", code, stderr)
	}
	path := filepath.Join(e.home, "Code", "worktrees", "sec-proj-codex-1", "note.txt")
	command := "printf fixture > '" + strings.ReplaceAll(path, "'", "'\\''") + "'"
	e.writeScript(step{Op: "bash", Command: command})
	e.chat("absent", 300*time.Millisecond, "--agent", "claude", "--approve", "--mode", "bypassPermissions", "--autonomy", "full")
	if !e.delivered(command) || e.hookDecision(command) != "allow" {
		t.Fatalf("live permission hook did not allow the proven literal write: %v", e.fakeLog())
	}
	records, err := filepath.Glob(filepath.Join(e.support, "projects", "own-workbench-*.json"))
	if err != nil || len(records) != 1 {
		t.Fatalf("expected exactly one creation proof: %v, %v", records, err)
	}
	if err := os.Remove(records[0]); err != nil {
		t.Fatal(err)
	}
	// Use a distinct inert destination so the first hook receipt cannot be
	// reused as the negative control.
	unproven := strings.Replace(command, "note.txt", "second-note.txt", 1)
	e.writeScript(step{Op: "bash", Command: unproven})
	result := e.chat("absent", 300*time.Millisecond, "--agent", "claude", "--approve", "--mode", "bypassPermissions", "--autonomy", "full")
	if !e.delivered(unproven) || e.hookDecision(unproven) != "deny" || len(result.confirmIDs) == 0 {
		t.Fatalf("live permission hook did not ask for the unproven write: %v", e.fakeLog())
	}
}
