package support

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditSupportDotenvRejectsEscalationAliases(t *testing.T) {
	suffixes := []string{"POWER_MODE", "CHAT_ALLOW_OVERRIDE", "CHAT_ALLOW_ELEVATED", "CHAT_AUTONOMY", "NO_SANDBOX", "AGENT_RUN", "PLUGIN", "ALLOW_STASH", "NO_STASH_GUARD", "CLAUDE_BIN"}
	var data strings.Builder
	for _, suffix := range suffixes {
		for _, prefix := range []string{"COMMANDEM_", "POLARIS_"} {
			key := prefix + suffix
			t.Setenv(key, "")
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
			data.WriteString(key + "=audit-fixture\n")
		}
	}
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(data.String()), 0600); err != nil {
		t.Fatal(err)
	}
	loadDotenvFileFiltered(path, escalationVars)
	AliasCommandemEnv()
	for _, suffix := range suffixes {
		for _, prefix := range []string{"COMMANDEM_", "POLARIS_"} {
			if _, set := os.LookupEnv(prefix + suffix); set {
				t.Errorf("support .env activated %s%s", prefix, suffix)
			}
		}
	}
}

func TestAuditSupportDotenvPreservesOwnerAndOrdinaryEnvironment(t *testing.T) {
	t.Setenv("COMMANDEM_CLAUDE_BIN", "/owner/explicit-cli")
	t.Setenv("POLARIS_NO_STASH_GUARD", "owner-explicit")
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "")
	_ = os.Unsetenv("COMMANDEM_NO_STASH_GUARD")
	for _, key := range []string{"OPENAI_API_KEY", "COMMANDEM_DOTENV_AUDIT_CONTEXT"} {
		t.Setenv(key, "")
		_ = os.Unsetenv(key)
	}
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("COMMANDEM_CLAUDE_BIN=/file/cli\nPOLARIS_NO_STASH_GUARD=file\nOPENAI_API_KEY=synthetic-fixture\nCOMMANDEM_DOTENV_AUDIT_CONTEXT=ordinary\n"), 0600); err != nil {
		t.Fatal(err)
	}
	loadDotenvFileFiltered(path, escalationVars)
	AliasCommandemEnv()
	if os.Getenv("COMMANDEM_CLAUDE_BIN") != "/owner/explicit-cli" {
		t.Error("explicit owner CLI lost")
	}
	if os.Getenv("COMMANDEM_NO_STASH_GUARD") != "owner-explicit" {
		t.Error("explicit owner legacy posture lost")
	}
	if os.Getenv("OPENAI_API_KEY") != "synthetic-fixture" || os.Getenv("COMMANDEM_DOTENV_AUDIT_CONTEXT") != "ordinary" {
		t.Error("ordinary configuration no longer loads")
	}
}

// COMMANDEM_RUN_ID is attribution: the agent-writable support .env must not be
// able to plant a parent run id.
func TestSupportDotenvCannotSetRunID(t *testing.T) {
	t.Setenv("COMMANDEM_RUN_ID", "")
	_ = os.Unsetenv("COMMANDEM_RUN_ID")
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("COMMANDEM_RUN_ID=forged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	loadDotenvFileFiltered(path, escalationVars)
	if v, set := os.LookupEnv("COMMANDEM_RUN_ID"); set {
		t.Fatalf("support .env set COMMANDEM_RUN_ID=%q", v)
	}
}
