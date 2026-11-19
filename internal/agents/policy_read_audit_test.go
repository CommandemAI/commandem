package agents

import (
	"context"
	"github.com/CommandemAI/commandem/internal/policy"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditUnreadablePolicyRefusesBeforeProviderStarts(t *testing.T) {
	for _, scope := range []string{"global", "project", "healthy"} {
		t.Run(scope, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
			t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
			t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
			work := t.TempDir()
			path := policy.GlobalPath()
			raw := "deny = [\n"
			if scope == "project" {
				path = filepath.Join(work, "commandem.toml")
				raw = "name = \"fixture\"\n[policy]\ndeny = [\n"
			}
			if scope == "healthy" {
				raw = "deny = [\"fixture forbidden\"]\n"
			}
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(t.TempDir(), "started")
			bin := filepath.Join(t.TempDir(), "claude")
			script := "#!/bin/sh\nprintf ran > " + singleQuote(marker) + "\nprintf '%s\\n' '{\"type\":\"result\",\"result\":\"done\",\"total_cost_usd\":0.1}'\n"
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
			_, _, _, err := RunTurn(context.Background(), work, "fixture", "plan", "", "", "", 0, false, nil)
			_, started := os.Stat(marker)
			if scope == "healthy" {
				if err != nil || started != nil {
					t.Fatalf("healthy control refused: %v started=%v", err, started)
				}
			} else {
				if err == nil || !strings.Contains(strings.ToLower(err.Error()), "policy") || !os.IsNotExist(started) {
					t.Fatalf("corrupt %s policy silently lost guards: err=%v provider marker=%v", scope, err, started)
				}
			}
		})
	}
}

func TestAuditCorruptPolicyReadDisclosesUnavailableRules(t *testing.T) {
	for _, scope := range []string{"global", "project"} {
		t.Run(scope, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			work := t.TempDir()
			path := policy.GlobalPath()
			raw := "deny = [\n"
			if scope == "project" {
				path = filepath.Join(work, "commandem.toml")
				raw = "[policy]\ndeny = [\n"
			}
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			disclosure := strings.Join(policy.EffectiveFor(work).DisclosureLines(), "\n")
			if !strings.Contains(disclosure, "unavailable") {
				t.Fatalf("%s policy read silently lost custom rules: %q", scope, disclosure)
			}
		})
	}
}
