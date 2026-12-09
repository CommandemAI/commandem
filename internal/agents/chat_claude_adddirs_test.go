package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mission m-7d8da19f task 5: --add-dir for Claude chat. Grok gets the support
// directory and the worktree pool (grokWorkspaceDirectories). Claude gets the
// same list MINUS the support directory: the owner's 2026-12-09 sandbox review
// decided the support folder is not a Claude chat root, and --add-dir would
// remove claude's own read prompt there. The sandbox grants are untouched, so
// an added directory is writable only if it already was.

func addDirEnv(t *testing.T) (home, support, pool string) {
	t.Helper()
	home, support = floorTestEnv(t)
	pool = filepath.Join(home, "Code", "worktrees")
	for _, d := range []string{pool, filepath.Join(home, "Code", "proj")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return home, support, pool
}

func TestClaudeAddDirsExcludeSupportDirectory(t *testing.T) {
	home, support, pool := addDirEnv(t)
	if !strings.HasPrefix(support, home) {
		// The fixture keeps support outside HOME; Grok then lists it, Claude must not.
		if grok := grokWorkspaceDirectories(); !containsString(grok, support) {
			t.Fatalf("fixture invalid: Grok should list the support dir %v", grok)
		}
	}
	args, notes := claudeAddDirExtras(ChatOpts{WorkingDir: filepath.Join(home, "Code", "proj")})
	if strings.Join(args, " ") != "--add-dir "+pool {
		t.Fatalf("args = %v, want only the worktree pool %s", args, pool)
	}
	for _, a := range args {
		if a == support {
			t.Fatal("support directory must never be added for Claude")
		}
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "~/Code/worktrees") || !strings.Contains(notes[0], "read") {
		t.Fatalf("notes = %v", notes)
	}
	// The web chat stream must not carry an absolute path (web_chat_error_leak_test).
	if strings.Contains(notes[0], home) {
		t.Fatalf("notice leaks an absolute path: %v", notes)
	}
}

func TestClaudeAddDirsSkipTheWorkspaceItself(t *testing.T) {
	_, _, pool := addDirEnv(t)
	if args, _ := claudeAddDirExtras(ChatOpts{WorkingDir: pool}); len(args) != 0 {
		t.Fatalf("a chat already running in the pool must not re-add it: %v", args)
	}
}

// The invariant that makes this safe: an added directory is never made
// writable by the OS floor, because the floor is built without reference to it.
func TestClaudeAddDirsNeverBecomeWriteRoots(t *testing.T) {
	home, _, _ := addDirEnv(t)
	work := filepath.Join(home, "Code", "proj")
	args, _ := claudeAddDirExtras(ChatOpts{WorkingDir: work})
	if len(args) == 0 {
		t.Fatal("expected an added directory")
	}
	profile := prepareFloor(t, ChatOpts{WorkingDir: work, Mode: "default"})
	for _, dir := range args[1:] {
		for _, root := range profile.roots {
			if root == dir || strings.HasPrefix(dir, root+string(filepath.Separator)) || strings.HasPrefix(root, dir+string(filepath.Separator)) {
				t.Errorf("write root %q overlaps added directory %q", root, dir)
			}
		}
	}
}

func TestSpawnPassesAddDirThrough(t *testing.T) {
	home, _, pool := addDirEnv(t)
	t.Setenv("HOME", home)
	got := spawnedClaudeArgvIn(t, home, ChatOpts{})
	if argAfter(got, "--add-dir") != pool {
		t.Fatalf("spawn argv lacks --add-dir %s: %v", pool, got)
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
