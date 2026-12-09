package agents

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// A supplied model id reaches the ACP peer as one argument. Effort remains
// unsupported.
func TestGrokACPModelSelection(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "grok")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GROK_BIN", bin)
	t.Setenv("HOME", dir)
	state := filepath.Join(dir, "Commandem Support")
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	state, err := filepath.EvalSymlinks(state)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	home := filepath.Join(dir, "state")
	base := ChatOpts{WorkingDir: work, AgentHome: home, InteractiveApproval: true, approvalDecisions: make(chan decisionLine, 1)}

	ok := base
	ok.Model = "grok-4.7"
	if err := grokACPAdmission(ok); err != nil {
		t.Fatalf("a reported model id is refused: %v", err)
	}
	cmd, cleanup, err := grokACPCommand(context.Background(), ok)
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	want := []string{"--sandbox", grokSandboxProfile}
	for _, name := range []string{"announce", "announce_acks", "announce_named", "squadrons", "slots", "workbench-reservations", "workbenches", "roadmap_locks"} {
		want = append(want, "--add-dir", filepath.Join(state, name))
	}
	realHome, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, "--add-dir", filepath.Join(realHome, "Code", "worktrees"))
	want = append(want, "agent", "--no-leader", "--model", "grok-4.7", "stdio")
	if !slices.Equal(cmd.Args[1:], want) {
		t.Fatalf("args = %q, want %q", cmd.Args[1:], want)
	}

	plain, _, err := grokACPCommand(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	plainWant := append(append([]string{}, want[:len(want)-5]...), "agent", "--no-leader", "stdio")
	if !slices.Equal(plain.Args[1:], plainWant) {
		t.Fatalf("args without model = %q, want %q", plain.Args[1:], plainWant)
	}

	for _, bad := range []string{"--always-approve", "grok 4", "-m", "x;y"} {
		o := base
		o.Model = bad
		if err := grokACPAdmission(o); err == nil {
			t.Fatalf("model %q must be refused", bad)
		}
	}
	eff := base
	eff.Effort = "high"
	if err := grokACPAdmission(eff); err == nil {
		t.Fatal("effort must stay refused")
	}
}

func TestGrokWorkspaceRejectsRedirectedWorktreeRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX symbolic links")
	}
	home := t.TempDir()
	state := t.TempDir()
	other := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	if err := os.Mkdir(filepath.Join(home, "Code"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(home, "Code", "worktrees")); err != nil {
		t.Fatal(err)
	}
	state, err := filepath.EvalSymlinks(state)
	if err != nil {
		t.Fatal(err)
	}
	if dirs := grokWorkspaceDirectories(); !slices.Equal(dirs, []string{state}) {
		t.Fatalf("roots = %q, want only the Commandem support directory %q", dirs, state)
	}
}
