package main

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/support"
	"os"
	"strings"
	"testing"
)

func TestAuditInboxReportsUnreadableLocalSources(t *testing.T) {
	roleFixture(t, "")
	if err := os.WriteFile(approvals.Dir(), []byte("not-a-directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(support.Path("agents.json"), 0700); err != nil {
		t.Fatal(err)
	}
	code, out, diag := roleVerb(t, "inbox", "--no-prs", "--json")
	if code == 0 {
		t.Errorf("unavailable inbox falsely succeeds: %s %s", out, diag)
	}
	var wire struct {
		SourceErrors map[string]string `json:"source_errors"`
	}
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"approvals", "runs"} {
		if wire.SourceErrors[source] == "" {
			t.Errorf("missing %s failure: %s", source, out)
		}
	}
	code, out, diag = roleVerb(t, "inbox", "--no-prs")
	if code == 0 || strings.Contains(out, "inbox is clear") || !strings.Contains(out+diag, "unavailable") {
		t.Errorf("false empty text: code=%d out=%s diag=%s", code, out, diag)
	}
}

func TestAuditInboxHealthyEmptyRemainsSuccess(t *testing.T) {
	roleFixture(t, "")
	code, out, diag := roleVerb(t, "inbox", "--no-prs")
	if code != 0 || !strings.Contains(out, "inbox is clear") {
		t.Fatalf("healthy empty code=%d out=%s diag=%s", code, out, diag)
	}
}

func TestAuditInboxPreservesReadableApprovalPlanDuringOtherSourceFailure(t *testing.T) {
	roleFixture(t, "")
	if err := os.WriteFile(approvals.Dir(), []byte("not-a-directory"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{RunID: "approval-fixture", Project: "role-fixture", Task: "review me", Phase: agents.AwaitingApproval}); err != nil {
		t.Fatal(err)
	}
	code, out, diag := roleVerb(t, "inbox", "--no-prs", "--json")
	if code == 0 || !strings.Contains(out, "approval-fixture") || !strings.Contains(out, "source_errors") {
		t.Fatalf("readable plan lost: code=%d out=%s diag=%s", code, out, diag)
	}
}
