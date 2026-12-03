package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestPolicyAuditJournalFieldsAndCountMode drives the real binary over a
// planted policy_audit.jsonl: an old-shape row and journal rows. It proves the
// frozen `audit` shape keeps working, the new keys appear additively, and
// `--by cause --agent antigravity` counts only the matching agent.
func TestPolicyAuditJournalFieldsAndCountMode(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	support := filepath.Join(home, "support")
	if err := os.MkdirAll(support, 0o700); err != nil {
		t.Fatal(err)
	}
	rows := `{"ts":"2026-11-27T00:00:00Z","project":"p","tool":"Bash","kind":"gate","decision":"allow"}
{"ts":"2026-11-27T00:00:01Z","project":"p","tool":"Bash","kind":"gate","decision":"allow","v":2,"agent":"antigravity","mode":"bypassPermissions","cause":"unclassifiable_shell","causes":["unclassifiable_shell"],"prompted":true,"resolution":"owner_decision"}
{"ts":"2026-11-27T00:00:02Z","project":"p","tool":"Read","kind":"gate","decision":"allow","v":2,"agent":"antigravity","mode":"default","cause":"read_only_tool","prompted":false,"resolution":"auto"}
{"ts":"2026-11-27T00:00:03Z","project":"p","tool":"Read","kind":"gate","decision":"allow","v":2,"agent":"claude","cause":"mode_full","prompted":false,"resolution":"auto"}
{"ts":"2026-11-27T00:00:04Z","project":"p","tool":"Bash","kind":"gate","decision":"pending","v":2,"agent":"antigravity","cause":"gate_control","prompted":true,"stage":"presented","approval_source":"gate","approval_reason":"Protected gate review"}
`
	if err := os.WriteFile(filepath.Join(support, "policy_audit.jsonl"), []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binPath, args...)
		cmd.Env = append(baseEnv(home), "COMMANDEM_HOME="+support)
		cmd.WaitDelay = time.Second
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("%v: %v stderr=%q", args, err, stderr.String())
		}
		return out.Bytes()
	}

	var list struct {
		Audit []map[string]any `json:"audit"`
	}
	if err := json.Unmarshal(run("policy", "audit", "--json"), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Audit) != 5 || list.Audit[0]["cause"] != nil || list.Audit[1]["cause"] != "unclassifiable_shell" || list.Audit[1]["prompted"] != true {
		t.Fatalf("audit = %v", list.Audit)
	}
	if pending := list.Audit[4]; pending["stage"] != "presented" ||
		pending["approval_source"] != "gate" || pending["approval_reason"] != "Protected gate review" {
		t.Fatalf("pending prompt provenance missing from policy audit: %v", pending)
	}

	var counts struct {
		C struct {
			By     string         `json:"by"`
			Agent  string         `json:"agent"`
			Total  int            `json:"total"`
			Counts map[string]int `json:"counts"`
		} `json:"audit_counts"`
	}
	if err := json.Unmarshal(run("policy", "audit", "--json", "--by", "cause", "--agent", "antigravity"), &counts); err != nil {
		t.Fatal(err)
	}
	if counts.C.Total != 2 || counts.C.Counts["unclassifiable_shell"] != 1 || counts.C.Counts["read_only_tool"] != 1 || len(counts.C.Counts) != 2 {
		t.Fatalf("counts = %+v", counts.C)
	}
}
