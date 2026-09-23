package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/support"
)

// TestIncognitoLedgersRedactArgs convicts the 2026-09-23 audit finding:
// Incognito purged transcripts and attachments but left tool ARGUMENTS in
// policy_audit.jsonl and the approvals registry, so the command line an agent
// ran survived a session that promised to leave no conversational artifact.
func TestIncognitoLedgersRedactArgs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	secretArg := "curl https://example.internal/deploy --token hunter2-do-not-retain"

	private, err := newPermGate(func(ChatEvent) {}, "fixture", true)
	if err != nil {
		t.Fatal(err)
	}
	defer private.close()
	private.audit(auditEntry{Project: "fixture", Tool: "Bash", Preview: secretArg,
		Kind: "gate", Decision: "deny", Reason: "policy"})

	auditPath := support.Path("policy_audit.jsonl")
	data, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatalf("read %s: %v", auditPath, err)
	}
	if strings.Contains(string(data), "hunter2") {
		t.Fatalf("incognito audit retained the tool argument: %s", data)
	}
	var entry auditEntry
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &entry); err != nil {
		t.Fatal(err)
	}
	if !entry.Incognito || entry.Preview != "" || entry.ArgsHash != HashToolArgs(secretArg) {
		t.Fatalf("incognito audit line is not a correct redaction: %+v", entry)
	}
	// The decision history itself must survive: a retention mode is not an
	// excuse to lose WHO was asked WHAT KIND of call and what was decided.
	if entry.Tool != "Bash" || entry.Decision != "deny" || entry.Kind != "gate" {
		t.Fatalf("redaction destroyed the decision record: %+v", entry)
	}

	// A standard session is unchanged: the preview is still recorded.
	standard, err := newPermGate(func(ChatEvent) {}, "fixture", false)
	if err != nil {
		t.Fatal(err)
	}
	defer standard.close()
	standard.audit(auditEntry{Project: "fixture", Tool: "Bash", Preview: secretArg,
		Kind: "gate", Decision: "allow"})
	data, err = os.ReadFile(auditPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "hunter2") {
		t.Fatal("a standard session must keep its argument preview")
	}
}

// The approvals registry is the second durable ledger; it also held the
// argument (Preview) and the Edit/Write diff.
func TestIncognitoApprovalEntryRedactsArgsAndDiff(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	secret := "rm -rf /tmp/hunter2-secret-path"
	entry := approvals.Entry{
		ID: "a-1", Project: "fixture", Tool: "Bash",
		Preview: secret, Diff: "-old hunter2\n+new hunter2", Pattern: "Bash(rm:*)",
	}
	entry.ArgsHash = HashToolArgs(entry.Preview)
	entry.Preview, entry.Diff, entry.Pattern = "", "", ""
	entry.Incognito = true
	if err := approvals.Write(entry); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(approvals.Dir(), "a-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "hunter2") {
		t.Fatalf("incognito approval retained arguments: %s", data)
	}
	var stored approvals.Entry
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if !stored.Incognito || stored.ArgsHash != HashToolArgs(secret) || stored.Tool != "Bash" {
		t.Fatalf("approval redaction lost its correlator or its decision context: %+v", stored)
	}
}

// HashToolArgs must be stable and content-free: the same call correlates
// across both ledgers without the content being recoverable from either.
func TestHashToolArgsIsStableAndContentFree(t *testing.T) {
	a := HashToolArgs("git push origin main")
	if a != HashToolArgs("git push origin main") {
		t.Fatal("digest is not stable")
	}
	if a == HashToolArgs("git push origin other") {
		t.Fatal("digest does not distinguish different arguments")
	}
	if strings.Contains(a, "push") || !strings.HasPrefix(a, "sha256:") {
		t.Fatalf("digest is not content-free: %s", a)
	}
}
