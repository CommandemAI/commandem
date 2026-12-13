package agents

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// The launcher must refuse to start, not run unconfined, when the Seatbelt
// backend is missing.
func TestPrepareClaudeChatSandboxFailsClosedWithoutBackend(t *testing.T) {
	skipUnlessDarwin(t, "the macOS sandbox-exec chat floor (PrepareClaudeChatSandbox builds no sandbox context off darwin)")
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
	skipUnlessDarwin(t, "the macOS sandbox-exec chat floor (PrepareClaudeChatSandbox builds no sandbox context off darwin)")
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

// The spawn disclosure must describe a launcher-confined chat (no approved
// handoff in the context) as confined, including in the Custom auto notice,
// and a lifted chat as unconfined.
func TestClaudeSandboxSpawnNoticesLauncherConfined(t *testing.T) {
	profile := claudeChatSandbox{roots: []string{"/work/root"}, network: "off", setting: policy.ClaudeSandbox{Mode: "on", Source: "default", Network: "off"}}
	full := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull}
	confinedCtx := context.WithValue(context.Background(), claudeChatSandboxKey{}, profile)

	notices := claudeSandboxSpawnNotices(confinedCtx, full, true)
	if len(notices) != 2 {
		t.Fatalf("want a Custom auto notice and a confinement notice, got %q", notices)
	}
	if !strings.Contains(notices[0], "Sandbox: seatbelt.") || strings.Contains(notices[0], "Sandbox: "+sandbox.NoSandbox) {
		t.Fatalf("Custom auto notice must name the seatbelt for a launcher-confined chat: %q", notices[0])
	}
	if !strings.Contains(notices[1], "seatbelt-write-confined") || !strings.Contains(notices[1], "/work/root") {
		t.Fatalf("confinement notice missing profile or root: %q", notices[1])
	}

	owner := profile
	owner.lifted = true
	owner.setting = policy.ClaudeSandbox{Mode: "off", Source: "global"}
	notices = claudeSandboxSpawnNotices(context.WithValue(context.Background(), claudeChatSandboxKey{}, owner), full, true)
	if len(notices) != 2 || !strings.Contains(notices[0], "Sandbox: "+sandbox.NoSandbox+".") || !strings.Contains(notices[1], "lifted by the owner") {
		t.Fatalf("a lifted chat must say there is no sandbox and name the lift: %q", notices)
	}

	if got := claudeSandboxSpawnNotices(confinedCtx, ChatOpts{Mode: "default"}, false); len(got) != 1 || strings.Contains(got[0], "Custom auto") {
		t.Fatalf("a normal confined chat gets the confinement notice only: %q", got)
	}
	if got := claudeSandboxSpawnNotices(context.Background(), ChatOpts{Mode: "default"}, false); len(got) != 0 {
		t.Fatalf("an unconfined launch with no lift has nothing to disclose: %q", got)
	}
}

// An owner lift whose audit row cannot be written is refused, not honored:
// the chat does not start and carries no lifted profile.
func TestPrepareClaudeChatSandboxRefusesLiftWithoutAuditRow(t *testing.T) {
	skipUnlessDarwin(t, "the macOS sandbox-exec chat floor (PrepareClaudeChatSandbox builds no sandbox context off darwin)")
	if runtime.GOOS != "darwin" {
		t.Skip("the Claude chat sandbox is macOS-only")
	}
	support, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if err := os.WriteFile(policy.GlobalPath(), []byte("[claude_sandbox]\nmode = \"off\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	work, _ := filepath.EvalSymlinks(t.TempDir())

	// Control: with a writable audit log the lift is honored and audited.
	ctx, cleanup, err := PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: work, Mode: "default"})
	if err != nil {
		t.Fatalf("control: the lift should be honored with a writable audit log: %v", err)
	}
	cleanup()
	if p, ok := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox); !ok || !p.lifted {
		t.Fatal("control: expected a lifted profile")
	}

	// A directory where the audit log should be makes the append fail.
	audit := filepath.Join(support, "policy_audit.jsonl")
	if err := os.Remove(audit); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(audit, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cleanup, err = PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: work, Mode: "default"})
	if err == nil {
		if cleanup != nil {
			cleanup()
		}
		t.Fatal("a lift with no audit row must be refused")
	}
	if !strings.Contains(err.Error(), "audit") {
		t.Fatalf("the refusal should name the audit row: %v", err)
	}
	if _, ok := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox); ok {
		t.Fatal("a refused lift must not carry a sandbox profile")
	}
}

// With TMPDIR unset, Go's temp directory is the shared /tmp, which the root
// validator refuses as too broad. That must not stop the chat from starting
// (it did: "approved writable root 5: the directory is too broad or
// reserved"); the shared folder just stays unwritable.
func TestPrepareClaudeChatSandboxUnsetTMPDIRDoesNotRefuse(t *testing.T) {
	skipUnlessDarwin(t, "the macOS sandbox-exec chat floor (PrepareClaudeChatSandbox builds no sandbox context off darwin)")
	if runtime.GOOS != "darwin" {
		t.Skip("the Claude chat sandbox is macOS-only")
	}
	home, _ := filepath.EvalSymlinks(t.TempDir())
	support, _ := filepath.EvalSymlinks(t.TempDir())
	work, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("TMPDIR", "")
	ctx, cleanup, err := PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: work, Mode: "default"})
	if err != nil {
		t.Fatalf("an unset TMPDIR refused the chat: %v", err)
	}
	defer cleanup()
	profile := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox)
	for _, root := range profile.roots {
		if root == "/tmp" || root == "/private/tmp" {
			t.Fatalf("the shared temp folder became writable: %v", profile.roots)
		}
	}
}
