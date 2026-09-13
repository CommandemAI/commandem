package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

func TestCodexGuardedDecision(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	root := t.TempDir()
	opts := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyGuarded, WorkingDir: root}
	for _, tc := range []struct {
		command        string
		expanded, want bool
	}{
		{"go test ./...", false, true}, {"swift build", false, true}, {"git commit -m fix", false, true},
		{"git push origin main", false, false}, {"git reset --hard", false, false}, {"ssh host", false, false},
		{"go test ./... && git push", false, false}, {"bash script.sh", false, false}, {"go test ./...", true, false},
		{"/bin/bash script.sh", false, false}, {"python3 script.py", false, false}, {"git -c alias.x=push x", false, false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			a, _ := policy.GrantCommand(root, root, tc.command)
			if got := codexGuardedAllows(opts, "Bash", tc.command, a, tc.expanded); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
	a, _ := policy.GrantCommand(root, root, "go test ./...")
	if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte("[policy]\nask=['Bash(go test:*)']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if codexGuardedAllows(opts, "Bash", "go test ./...", a, false) {
		t.Fatal("ask bypassed")
	}
	if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte("[policy]\ndeny=['Bash(go test:*)']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if codexGuardedAllows(opts, "Bash", "go test ./...", a, false) {
		t.Fatal("deny bypassed")
	}
	opts.Mode = "default"
	if codexGuardedAllows(opts, "Bash", "go test ./...", a, false) {
		t.Fatal("default mode auto approved")
	}
}

func TestCodexGuardedLocalRequestWithoutCard(t *testing.T) {
	codexApprovalFixture(t)
	t.Setenv("COMMANDEM_TEST_EXPECT_EFFORT", "ultra")
	root := t.TempDir()
	t.Setenv("COMMANDEM_SHARED_FIXTURE_ROOT", root)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Effort: "ultra", Mode: "bypassPermissions", Autonomy: AutonomyGuarded, InteractiveApproval: true}
	accepted := false
	_, err := runCodexApprovalTurn(ctx, opts, "owned-thread", "local", func(e ChatEvent) {
		if e.Event == "confirm" {
			t.Error("local guarded request prompted")
		}
		if strings.Contains(e.Text, "decision=accept") {
			accepted = true
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !accepted {
		t.Fatal("no native acceptance")
	}
}
