package agents

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Mission m-7d8da19f task 4: --fallback-model for Claude chat. Default off; a
// per-spawn value or the owner's policy.toml preference turns it on; it is
// disclosed at spawn.

func TestClaudeFallbackExtras(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	if args, notes := claudeFallbackExtras(ChatOpts{}); len(args) != 0 || len(notes) != 0 {
		t.Fatalf("default must be off and silent: %v %v", args, notes)
	}
	args, notes := claudeFallbackExtras(ChatOpts{FallbackModel: "sonnet", Model: "opus"})
	if strings.Join(args, " ") != "--fallback-model sonnet" || len(notes) != 1 ||
		!strings.Contains(notes[0], "sonnet") || !strings.Contains(notes[0], "fallback") {
		t.Fatalf("on: %v %v", args, notes)
	}
	// Claude refuses a fallback equal to the main model: skip it, say so.
	args, notes = claudeFallbackExtras(ChatOpts{FallbackModel: "opus", Model: "opus"})
	if len(args) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "same") {
		t.Fatalf("same model: %v %v", args, notes)
	}
	// An unsafe value never reaches argv.
	args, notes = claudeFallbackExtras(ChatOpts{FallbackModel: "x --dangerously-skip-permissions"})
	if len(args) != 0 || len(notes) != 1 {
		t.Fatalf("unsafe: %v %v", args, notes)
	}
}

func TestClaudeFallbackExtrasFromOwnerPreference(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	if err := os.WriteFile(policy.GlobalPath(), []byte("[claude_chat]\nfallback_model = \"haiku\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args, _ := claudeFallbackExtras(ChatOpts{})
	if strings.Join(args, " ") != "--fallback-model haiku" {
		t.Fatalf("pref not applied: %v", args)
	}
	args, _ = claudeFallbackExtras(ChatOpts{FallbackModel: "sonnet"})
	if strings.Join(args, " ") != "--fallback-model sonnet" {
		t.Fatalf("a per-spawn value must win over the preference: %v", args)
	}
}

// spawnedClaudeArgv runs a real spawnClaudeAttempt against a fake claude that
// records its argv.
func spawnedClaudeArgv(t *testing.T, opts ChatOpts) []string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return spawnedClaudeArgvIn(t, home, opts)
}

func spawnedClaudeArgvIn(t *testing.T, home string, opts ChatOpts) []string {
	t.Helper()
	root := filepath.Join(home, "proj")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	opts.WorkingDir, opts.Project = root, "ExtrasFixture"
	if opts.Mode == "" {
		opts.Mode = "default"
	}
	output := filepath.Join(home, "actual-argv")
	fake := filepath.Join(home, "claude-fixture")
	program := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + shellQuote(output) + "\nexit 0\n"
	if err := os.WriteFile(fake, []byte(program), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	resume := ""
	var stderr strings.Builder
	cmd, stdin, stdout, _, err := spawnClaudeAttempt(ctx, opts, &resume, &stderr, fake, policy.EffectiveFor(root), "", false, false, nil)
	if err != nil {
		t.Fatal("fake claude did not start: ", err)
	}
	_ = stdin.Close()
	_, _ = io.ReadAll(io.LimitReader(stdout, 1024))
	_ = cmd.Wait()
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func argAfter(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func TestSpawnPassesFallbackModelThrough(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	if got := argAfter(spawnedClaudeArgv(t, ChatOpts{}), "--fallback-model"); got != "" {
		t.Fatalf("default spawn carried --fallback-model %q", got)
	}
	if got := argAfter(spawnedClaudeArgv(t, ChatOpts{FallbackModel: "sonnet"}), "--fallback-model"); got != "sonnet" {
		t.Fatalf("spawn --fallback-model = %q", got)
	}
}
