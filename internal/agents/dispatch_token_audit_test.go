//go:build !windows

package agents

import (
	"context"
	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/grokbin"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const auditTokenPresence = `printf '%s:%s:%s:%s:%s\n' "${COMMANDEM_WEB_TOKEN+x}" "${POLARIS_WEB_TOKEN+x}" "${OPENAI_API_KEY+x}" "${COMMANDEM_POLICY_PIN_SHA256+x}" "$AUDIT_CHILD_MARKER"`

func auditTokenEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_WEB_TOKEN", "owned-placeholder")
	t.Setenv("POLARIS_WEB_TOKEN", "owned-legacy-placeholder")
	t.Setenv("OPENAI_API_KEY", "owned-provider-placeholder")
	t.Setenv("COMMANDEM_POLICY_PIN_SHA256", strings.Repeat("0", 64))
	t.Setenv("AUDIT_CHILD_MARKER", "kept")
}

type auditTokenAgent struct{ fakeAgent }

func (a *auditTokenAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", auditTokenPresence+` > "$AUDIT_ENV_RECEIPT"; printf 'MSG\nDONE\n'`)
	cmd.Dir = workingDir
	return cmd
}

func TestAuditGenericTurnDoesNotInheritDispatchToken(t *testing.T) {
	auditTokenEnvironment(t)
	receipt := filepath.Join(t.TempDir(), "presence")
	t.Setenv("AUDIT_ENV_RECEIPT", receipt)
	_, err := runAgentTurnPreflighted(t.Context(), &auditTokenAgent{}, ChatOpts{WorkingDir: t.TempDir()}, "", "fixture", func(ChatEvent) {})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "::x:x:kept\n" {
		t.Errorf("generic agent server credential presence=%q", got)
	}
}

func TestAuditCustomACPDoesNotInheritAmbientDispatchToken(t *testing.T) {
	auditTokenEnvironment(t)
	profile := acpagent.Profile{Name: "fixture", Command: "/bin/sh", Args: []string{"-c", auditTokenPresence}, Sandbox: acpagent.SandboxNone, Env: map[string]string{"AUDIT_CHILD_MARKER": "kept"}}
	cmd, cleanup, err := acpCustomCommand(profile)(t.Context(), ChatOpts{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if cmd.Path != "/bin/sh" {
		t.Fatal("fixture executable was not pinned")
	}
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "::x:x:kept\n" {
		t.Errorf("custom ACP server credential presence=%q", got)
	}
}

func TestAuditAntigravityApprovalDoesNotInheritDispatchToken(t *testing.T) {
	auditTokenEnvironment(t)
	bin := filepath.Join(t.TempDir(), "agy-fixture")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+auditTokenPresence+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	cmd := antigravityApprovalCommand(t.Context(), ChatOpts{WorkingDir: t.TempDir()}, "", "fixture", "fixture-socket")
	if cmd.Path != bin {
		t.Fatal("fixture executable was not pinned")
	}
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "::x:x:kept\n" {
		t.Errorf("approval agent server credential presence=%q", got)
	}
}

func TestAuditLocalShellDoesNotInheritDispatchToken(t *testing.T) {
	auditTokenEnvironment(t)
	t.Setenv("SHELL", "/bin/sh")
	result := localShell(t.Context(), t.TempDir(), auditTokenPresence)
	if result.IsError {
		t.Fatalf("owned shell failed: %s", result.Text)
	}
	if result.Text != "::x:x:kept\n" {
		t.Errorf("local shell server credential presence=%q", result.Text)
	}
}

func TestAuditGrokAlreadyExcludesAmbientDispatchToken(t *testing.T) {
	auditTokenEnvironment(t)
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	env, err := grokbin.EnvAt("/bin/sh", root)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", `printf '%s:%s' "${COMMANDEM_WEB_TOKEN+x}" "${POLARIS_WEB_TOKEN+x}"`)
	cmd.Env = env
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != ":" {
		t.Errorf("grok server credential presence=%q", got)
	}
}
