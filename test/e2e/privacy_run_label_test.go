package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An unattended run that sends personal data is admitted (log only) and its
// Debrief says so. Driven through the real binary with a fake provider: the
// run is one process, each `debrief` is a later one. The second half removes
// the run receipt, standing in for a receipt written by a process that did
// not run the gate: the label must still be there, from its own record.
func TestUnattendedRunLabelReachesDebriefAfterTheProcessExits(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("runlabel")
	bin := c.fakeClaude(`{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"s","total_cost_usd":0}`)
	_, stderr, code := c.runEnv([]string{"COMMANDEM_CLAUDE_BIN=" + bin, "COMMANDEM_AGENT_MEM_MB=0"},
		"autopilot", "runlabel", "mail jane.doe@gmail.com the summary, card 4242424242424242", "--yes", "--force", "--max-turns", "1")
	if code != 0 {
		t.Fatalf("autopilot exited %d: %s", code, stderr)
	}
	rows := linkReceiptRows(t, c)
	if len(rows) != 1 {
		t.Fatalf("want one receipt, got %d", len(rows))
	}
	runID, _ := rows[0]["run_id"].(string)
	if runID == "" {
		t.Fatalf("receipt has no run id: %v", rows[0])
	}
	sent := func(when string) {
		t.Helper()
		out, errb, code := c.run("debrief", runID, "--json")
		if code != 0 {
			t.Fatalf("%s: debrief exited %d: %s", when, code, errb)
		}
		var v struct {
			Debrief struct {
				PersonalDataSent []string `json:"personal_data_sent"`
			}
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("%s: %v\n%s", when, err, out)
		}
		if strings.Join(v.Debrief.PersonalDataSent, ",") != "email_address,payment_card" {
			t.Fatalf("%s: debrief must name the kinds the run sent, got %v", when, v.Debrief.PersonalDataSent)
		}
		for _, leak := range []string{"jane.doe", "4242424242424242"} {
			if strings.Contains(strings.Join(v.Debrief.PersonalDataSent, ","), leak) {
				t.Fatalf("%s: a value reached the label", when)
			}
		}
		text, _, _ := c.run("debrief", runID)
		if strings.Count(text, "Personal data sent: email_address, payment_card") != 1 {
			t.Fatalf("%s: the rendered debrief must say it once:\n%s", when, text)
		}
	}
	sent("with the run receipt")
	if err := os.Remove(filepath.Join(supportPath(c.home), "receipts.jsonl")); err != nil {
		t.Fatal(err)
	}
	sent("without the run receipt")
	// The record holds kinds only.
	raw, err := os.ReadFile(filepath.Join(supportPath(c.home), "privacy_run_labels.jsonl"))
	if err != nil {
		t.Fatalf("no durable label record: %v", err)
	}
	if strings.Contains(string(raw), "jane.doe") || strings.Contains(string(raw), "4242424242424242") {
		t.Fatalf("a value reached the label record: %s", raw)
	}
}
