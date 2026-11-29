package agents

import (
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// A Claude-gate audit row stored the raw Bash command as its preview, so a
// token on the command line landed in policy_audit.jsonl (mission m-196ed80f).
// The token is built at runtime so no literal lands in the repo.
func TestClaudeGateAuditRowRedactsSecrets(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	token := "sk-ant-" + strings.Repeat("abcDEF0123", 4)
	g, err := newPermGate(func(ChatEvent) {}, "fixture", false)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	g.audit(auditEntry{Project: "fixture", Tool: "Bash", Preview: "curl -H 'x-api-key: " + token + "' https://example.internal",
		Kind: "gate", Decision: "allow", Reason: "token " + token})
	data, err := os.ReadFile(support.Path("policy_audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), token) || strings.Contains(string(data), "abcDEF0123") {
		t.Fatalf("the audit row carries a planted token: %s", data)
	}
	if !strings.Contains(string(data), "example.internal") {
		t.Fatalf("redaction must keep the rest of the command: %s", data)
	}
	long := strings.Repeat("x", auditPreviewMaxRunes*2)
	g.audit(auditEntry{Project: "fixture", Tool: "Bash", Preview: long, Kind: "gate", Decision: "allow"})
	data, _ = os.ReadFile(support.Path("policy_audit.jsonl"))
	if strings.Contains(string(data), strings.Repeat("x", auditPreviewMaxRunes+1)) {
		t.Fatal("the preview must be capped like the approval journal")
	}
}
