package agents

import (
	"context"
	"os"
	"path/filepath"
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
	if want := []string{"--sandbox", "workspace", "agent", "--no-leader", "--model", "grok-4.7", "stdio"}; !slices.Equal(cmd.Args[1:], want) {
		t.Fatalf("args = %q, want %q", cmd.Args[1:], want)
	}

	plain, _, err := grokACPCommand(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"--sandbox", "workspace", "agent", "--no-leader", "stdio"}; !slices.Equal(plain.Args[1:], want) {
		t.Fatalf("args without model = %q, want %q", plain.Args[1:], want)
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
