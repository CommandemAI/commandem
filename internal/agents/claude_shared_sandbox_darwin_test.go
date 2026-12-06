//go:build darwin

package agents

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

func TestClaudeSharedSandboxRestrictsNativeWrites(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("TMPDIR", filepath.Join(base, "tmp"))
	state := filepath.Join(base, "support")
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	var roots []string
	for _, name := range []string{"project", "support/announce_named", "worktrees", "tmp", "claude", "outside"} {
		path := filepath.Join(base, name)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		roots = append(roots, path)
	}
	policyPath := filepath.Join(state, "policy.toml")
	if err := os.WriteFile(policyPath, []byte("# untouched\n"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := roots[len(roots)-1]
	approved := roots[:4]
	fake := filepath.Join(base, "fake-claude")
	fakeScript := "#!/bin/sh\nset -e\n" +
		"for arg; do if test \"$arg\" = --settings; then gate=present; fi; done\n" +
		"printf 'gate %s\\n' \"${gate:-absent}\"\n"
	for _, dir := range approved {
		fakeScript += "printf fixture > " + shellQuote(filepath.Join(dir, "ok.lck")) + "\n"
	}
	fakeScript += fakeClaudeWriteCheck("/bin/echo fixture > "+shellQuote(filepath.Join(outside, "outside.lck")), "outside write")
	fakeScript += fakeClaudeWriteCheck("/bin/echo replaced > "+shellQuote(policyPath), "policy write")
	moved := filepath.Join(approved[2], "moved-support")
	fakeScript += "if /bin/mv " + shellQuote(state) + " " + shellQuote(moved) + " 2>/dev/null; then\n" +
		"  /bin/mv " + shellQuote(moved) + " " + shellQuote(state) + "\n" +
		"  printf 'support rename allowed\\n'\nelse\n  printf 'support rename denied\\n'\nfi\n"
	if err := os.WriteFile(fake, []byte(fakeScript), 0700); err != nil {
		t.Fatal(err)
	}

	for i, root := range approved {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			t.Fatal(err)
		}
		approved[i] = resolved
	}
	ctx := sandbox.WithApprovedSpawnRoots(context.Background(), approved)
	// Build the same hook settings the chat supplies after successfully
	// opening its approval socket. The fake exercises the process launch.
	gate, err := newPermGate(func(ChatEvent) {}, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.close()
	settings := gate.settingsJSON("/usr/bin/false", false)
	spawn := func(ctx context.Context, mode, settings string) (string, error) {
		var stderr strings.Builder
		resumeID := ""
		cmd, stdin, stdout, _, err := spawnClaudeAttempt(ctx,
			ChatOpts{WorkingDir: approved[0], AgentHome: roots[4], Mode: mode, InteractiveApproval: true},
			&resumeID, &stderr, fake, policy.Effective{}, settings, false, false, nil)
		if err != nil {
			return "", err
		}
		_ = stdin.Close()
		result, readErr := io.ReadAll(stdout)
		if waitErr := cmd.Wait(); waitErr != nil {
			t.Fatalf("fake Claude: %v, stderr %q", waitErr, stderr.String())
		}
		if readErr != nil {
			t.Fatal(readErr)
		}
		return strings.TrimSpace(string(result)), nil
	}
	t.Run("watched Ask enforces the write boundary", func(t *testing.T) {
		got, err := spawn(ctx, "default", settings)
		if err != nil {
			t.Fatal(err)
		}
		for _, dir := range approved {
			if _, err := os.Stat(filepath.Join(dir, "ok.lck")); err != nil {
				t.Fatalf("approved root did not permit the lock write at %q: %v", dir, err)
			}
		}
		if want := "gate present\noutside write denied\npolicy write denied\nsupport rename denied"; got != want {
			t.Fatalf("sandbox allow or gate mismatch: got %q, want %q", got, want)
		}
		if got, err := os.ReadFile(policyPath); err != nil || string(got) != "# untouched\n" {
			t.Fatalf("owner policy was changed: %q, %v", got, err)
		}
		if _, err := os.Stat(filepath.Join(outside, "outside.lck")); !os.IsNotExist(err) {
			t.Fatalf("unapproved marker stat = %v, want nonexistent", err)
		}
	})
	t.Run("active confinement refuses gate-less Full", func(t *testing.T) {
		got, err := spawn(ctx, "bypassPermissions", "")
		if err == nil || !strings.Contains(err.Error(), "approval hook") {
			t.Fatalf("gate-less Full spawn got %q, %v; want approval hook refusal", got, err)
		}
	})
	t.Run("no handoff preserves existing behavior", func(t *testing.T) {
		got, err := spawn(context.Background(), "bypassPermissions", "")
		if want := "gate absent\noutside write allowed\npolicy write allowed\nsupport rename allowed"; err != nil || got != want {
			t.Fatalf("legacy spawn got %q, %v; want %q", got, err, want)
		}
	})
}

func fakeClaudeWriteCheck(command, label string) string {
	return "if (" + command + ") 2>/dev/null; then\nprintf '" + label + " allowed\\n'\nelse\nprintf '" + label + " denied\\n'\nfi\n"
}
