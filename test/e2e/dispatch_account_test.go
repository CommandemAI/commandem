package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeClaude writes an executable that prints the given stream-json lines and
// exits 0, pinned via COMMANDEM_CLAUDE_BIN. No quota is spent.
func (c *cli) fakeClaude(lines ...string) string {
	c.t.Helper()
	bin := filepath.Join(c.home, "fake-claude")
	script := "#!/bin/sh\n"
	for _, line := range lines {
		script += "printf '%s\\n' '" + strings.ReplaceAll(line, "'", `'\''`) + "'\n"
	}
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		c.t.Fatal(err)
	}
	return bin
}

type e2eRun struct {
	RunID         string `json:"run_id"`
	Project       string `json:"project"`
	Account       string `json:"account"`
	AccountSource string `json:"account_source"`
	Phase         string `json:"phase"`
	InTokens      int64  `json:"in_tokens"`
	OutTokens     int64  `json:"out_tokens"`
}

type e2eReceipt struct {
	Project       string `json:"project"`
	Account       string `json:"account"`
	AccountSource string `json:"account_source"`
	Agent         string `json:"agent"`
	Effort        string `json:"effort"`
	Reason        string `json:"reason"`
	QuotaResetAt  string `json:"quota_reset_at"`
	InTokens      int64  `json:"in_tokens"`
	OutTokens     int64  `json:"out_tokens"`
}

func (c *cli) queueRuns() []e2eRun {
	c.t.Helper()
	out, stderr, code := c.run("queue", "--json")
	if code != 0 {
		c.t.Fatalf("queue --json exited %d: %s", code, stderr)
	}
	var payload struct {
		Runs []e2eRun `json:"runs"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		c.t.Fatalf("queue --json: %v (%s)", err, out)
	}
	return payload.Runs
}

func (c *cli) receipts() []e2eReceipt {
	c.t.Helper()
	out, stderr, code := c.run("queue", "--receipts", "--json")
	if code != 0 {
		c.t.Fatalf("queue --receipts --json exited %d: %s", code, stderr)
	}
	var payload struct {
		Receipts []e2eReceipt `json:"receipts"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		c.t.Fatalf("queue --receipts --json: %v (%s)", err, out)
	}
	return payload.Receipts
}

// TestAutopilotRecordsAccountAndTokens is the blackbox half of mission 546:
// it drives the REAL binary end to end and asserts that the durable records a
// reviewer actually reads -- the queue row and the receipt -- answer "whose
// quota paid for this, chosen how, and how big was it". Unit tests pin each
// seam; only this proves the seams are wired together in the shipped binary.
func TestAutopilotRecordsAccountAndTokens(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("acct")

	if _, stderr, code := c.run("account", "--agent", "claude", "add", "work"); code != 0 {
		t.Skipf("claude profile creation unavailable in this environment: %s", stderr)
	}

	bin := c.fakeClaude(
		`{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"sess-e2e","total_cost_usd":0,"usage":{"input_tokens":120,"cache_read_input_tokens":80,"output_tokens":40}}`,
	)
	_, stderr, code := c.runEnv([]string{"COMMANDEM_CLAUDE_BIN=" + bin, "COMMANDEM_AGENT_MEM_MB=0"},
		"autopilot", "acct", "say done", "--yes", "--force", "--account", "work", "--max-turns", "1")
	if code != 0 {
		t.Fatalf("autopilot exited %d: %s", code, stderr)
	}
	_ = dir

	runs := c.queueRuns()
	var run *e2eRun
	for i := range runs {
		if runs[i].Project == "acct" {
			run = &runs[i]
		}
	}
	if run == nil {
		t.Fatalf("autopilot registered no queue-visible run: %+v", runs)
	}
	if run.Account != "work" || run.AccountSource != "flag" {
		t.Fatalf("run identity = %q via %q, want work via flag", run.Account, run.AccountSource)
	}
	if run.InTokens != 200 || run.OutTokens != 40 {
		t.Fatalf("run tokens = %d/%d, want 200/40 (cached prefix counts as input)", run.InTokens, run.OutTokens)
	}

	var rec *e2eReceipt
	for _, r := range c.receipts() {
		if r.Project == "acct" {
			r := r
			rec = &r
		}
	}
	if rec == nil {
		t.Fatal("no receipt written for the run")
	}
	if rec.Account != "work" || rec.AccountSource != "flag" {
		t.Fatalf("receipt identity = %q via %q", rec.Account, rec.AccountSource)
	}
	if rec.InTokens != 200 || rec.OutTokens != 40 {
		t.Fatalf("receipt tokens = %d/%d", rec.InTokens, rec.OutTokens)
	}
	// mission 564: Agent/Effort mirror AgentRun's fields (roles.Worker's
	// default binding is claude/sonnet -- internal/roles/roles.go).
	if rec.Agent != "claude" {
		t.Fatalf("receipt agent = %q, want claude (the default Worker-role agent)", rec.Agent)
	}
}

// TestAutopilotReceiptsQuotaExhaustion proves the gap-(4) conversion survives
// to the durable record: claude reports a spent window on a rate_limit_event
// and then ends the turn with NO error result, so without the conversion this
// run would receipt as an ordinary completion with empty output.
func TestAutopilotReceiptsQuotaExhaustion(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("spent")

	// resetsAt 1790000000 = 2026-09-21T14:13:20Z.
	bin := c.fakeClaude(
		`{"type":"rate_limit_event","rate_limit_info":{"status":"blocked","rateLimitType":"seven_day","resetsAt":1790000000}}`,
		`{"type":"result","subtype":"success","result":"","session_id":"sess-spent","total_cost_usd":0}`,
	)
	c.runEnv([]string{"COMMANDEM_CLAUDE_BIN=" + bin, "COMMANDEM_AGENT_MEM_MB=0"},
		"autopilot", "spent", "do work", "--yes", "--force", "--max-turns", "2")

	var rec *e2eReceipt
	for _, r := range c.receipts() {
		if r.Project == "spent" {
			r := r
			rec = &r
		}
	}
	if rec == nil {
		t.Fatal("no receipt written for the exhausted run")
	}
	if rec.Reason != "quota_exhausted" {
		t.Fatalf("receipt reason = %q, want quota_exhausted", rec.Reason)
	}
	if rec.QuotaResetAt != "2026-09-21T14:13:20Z" {
		t.Fatalf("receipt quota_reset_at = %q, want the window the provider reported", rec.QuotaResetAt)
	}
}
