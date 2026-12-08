package agents

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The launcher must refuse to start, not run unconfined, when the Seatbelt
// backend is missing.
func TestPrepareClaudeChatSandboxFailsClosedWithoutBackend(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the Claude chat sandbox is macOS-only")
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	old := claudeSandboxAvailable
	claudeSandboxAvailable = func() bool { return false }
	t.Cleanup(func() { claudeSandboxAvailable = old })
	ctx, cleanup, err := PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: t.TempDir(), Mode: "default"})
	if err == nil {
		if cleanup != nil {
			cleanup()
		}
		t.Fatal("expected a refusal when the sandbox backend is missing")
	}
	if _, ok := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox); ok {
		t.Fatal("a refused launch must not carry a sandbox profile")
	}
}

// A GOCACHE outside the standard cache base must not refuse the chat.
func TestPrepareClaudeChatSandboxCacheFallback(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the Claude chat sandbox is macOS-only")
	}
	home, _ := filepath.EvalSymlinks(t.TempDir())
	support, _ := filepath.EvalSymlinks(t.TempDir())
	work, _ := filepath.EvalSymlinks(t.TempDir())
	foreign, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("GOCACHE", foreign)
	t.Setenv("GOMODCACHE", foreign)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	ctx, cleanup, err := PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: work, Mode: "default"})
	if err != nil {
		t.Fatalf("a foreign GOCACHE refused the chat: %v", err)
	}
	defer cleanup()
	profile := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox)
	if filepath.Dir(profile.goCache) != profile.temp || len(profile.notes) != 2 {
		t.Fatalf("expected private caches under scratch with a disclosure, got %q notes=%v", profile.goCache, profile.notes)
	}
	for _, root := range profile.roots {
		if root == foreign {
			t.Fatal("the foreign cache must not become writable")
		}
	}
	if _, err := os.Stat(profile.goCache); err != nil {
		t.Fatal(err)
	}
}
