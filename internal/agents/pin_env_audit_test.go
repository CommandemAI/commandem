package agents

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/CommandemAI/commandem/internal/policy"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAuditProviderChildInheritsOriginalPolicyPin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	policy.PinGlobal()
	defer policy.UnpinGlobal()
	want := fmt.Sprintf("%x", sha256.Sum256(nil))
	if err := os.WriteFile(policy.GlobalPath(), []byte("floor_mode = \"disclosed\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
printf '{"type":"result","result":"%s","total_cost_usd":0.01}\n' "$COMMANDEM_POLICY_PIN_SHA256"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	got, _, _, err := RunTurn(context.Background(), t.TempDir(), "task", "plan", "", "", "", 0, false, nil)
	if err != nil || got != want {
		t.Fatalf("child pin=%q want=%q err=%v", got, want, err)
	}
}

func TestAuditProviderChildInheritsProjectPolicyPin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name = 'pinfix'\n[policy]\ndeny = ['terraform']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	policy.PinGlobal()
	defer policy.UnpinGlobal()
	policy.PinProject(dir)
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
printf '{"type":"result","result":"%s","total_cost_usd":0.01}\n' "$COMMANDEM_PROJECT_POLICY_PINS"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	got, _, _, err := RunTurn(context.Background(), dir, "task", "plan", "", "", "", 0, false, nil)
	want := policy.PinnedProjectEnvironment()[len("COMMANDEM_PROJECT_POLICY_PINS="):]
	if err != nil || got == "" || got != want {
		t.Fatalf("child project pins=%q want=%q err=%v", got, want, err)
	}
}

type pinEnvAgent struct {
	fakeAgent
	out string
}

func (p *pinEnvAgent) Command(ctx context.Context, workingDir, resumeID, prompt, model, mode, effort string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", `printf '%s' "$COMMANDEM_PROJECT_POLICY_PINS" > "$0"; echo MSG`, p.out)
}

// An unattended non-Claude child (Codex, Gemini, Grok share this path) must
// receive the project policy pins, or its nested policy reads refuse.
func TestAuditNonClaudeUnattendedChildInheritsProjectPolicyPin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name = 'pinfix'\n[policy]\ndeny = ['terraform']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	policy.PinGlobal()
	defer policy.UnpinGlobal()
	policy.PinProject(dir)
	out := filepath.Join(t.TempDir(), "pins")
	_, _ = runAgentTurn(t.Context(), &pinEnvAgent{out: out}, ChatOpts{Project: "fixture", WorkingDir: dir, Unattended: true}, "", "hello", func(ChatEvent) {})
	got, _ := os.ReadFile(out)
	want := policy.PinnedProjectEnvironment()[len("COMMANDEM_PROJECT_POLICY_PINS="):]
	if want == "" || string(got) != want {
		t.Fatalf("child project pins=%q want=%q", got, want)
	}
}
