package agents

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func TestAntigravityWorkerSeatbelt(t *testing.T) {
	if !sandbox.Available() {
		t.Skip("requires macOS seatbelt")
	}
	home, workspace := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	outside := filepath.Join(t.TempDir(), "outside")
	t.Setenv("FAKE_AGY_OUTSIDE", outside)
	bin := filepath.Join(t.TempDir(), "agy")
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	const script = `#!/bin/sh
printf inside > inside || :
/bin/sh -c 'printf outside > "$FAKE_AGY_OUTSIDE"' || :
printf ready > "$HOME/.gemini/worker-state" || exit 1
printf scratch > "$TMPDIR/worker-temp" || exit 1
printf '%s\n' '{"event":"result","result":{"conversation_id":"seatbelt-fixture","status":"SUCCESS"}}'
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := UnattendedTurn(t.Context(), &antigravityAgent{}, "fixture", workspace, "", "", "fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(workspace, "inside")); err != nil || string(got) != "inside" {
		t.Fatalf("workspace positive control: %q, %v", got, err)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("the unattended worker was able to write outside the workspace: %v", err)
	}

	// A Plan subprocess can keep its provider bookkeeping but must have
	// no workspace write access, even if it does not call the tool hook.
	plan := t.TempDir()
	if _, _, _, err := PlanAgentTurn(t.Context(), &antigravityAgent{}, "fixture", plan, "", "", "fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(plan, "inside")); !os.IsNotExist(err) {
		t.Fatalf("Plan worker was able to write inside the workspace: %v", err)
	}
}
