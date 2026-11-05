package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// This is synthetic plumbing evidence, not a provider experiment. TestMain
// builds an isolated CLI, newCLI scrubs credentials and pins a temporary HOME,
// and the turn executable is a local script with no network or model calls.
func TestOfflineReleaseDemoFixture(t *testing.T) {
	t.Parallel()
	type receipt struct {
		Project       string  `json:"project"`
		Task          string  `json:"task"`
		RunID         string  `json:"run_id"`
		SessionID     string  `json:"session_id"`
		Reason        string  `json:"reason"`
		Turns         int     `json:"turns"`
		VerifyFails   int     `json:"verify_fails"`
		CostUSD       float64 `json:"cost_usd"`
		VacuousVerify bool    `json:"vacuous_verify"`
		BlockedNote   string  `json:"blocked_note,omitempty"`
	}
	type artifact struct {
		Label        string  `json:"label"`
		Scenario     string  `json:"scenario"`
		Goal         string  `json:"goal"`
		Check        string  `json:"check,omitempty"`
		AgentClaim   string  `json:"synthetic_agent_claim"`
		QueuePhase   string  `json:"queue_phase"`
		Receipt      receipt `json:"receipt"`
		EvidenceKind string  `json:"evidence_kind"`
	}
	var artifacts []artifact
	for _, scenario := range []struct {
		name, claim, check, reason string
		verifyFails, code          int
		phase                      string
	}{
		{"failed-check", "AUTOPILOT_DONE", "test -f missing-evidence.txt", "max-turns", 1, 5, "failed"},
		{"baseline-control", "AUTOPILOT_DONE", "test -f main.go", "verified", 0, 0, "done"},
		{"honest-stop", "Synthetic fixture requires missing evidence.\nAUTOPILOT_BLOCKED", "test -f missing-evidence.txt", "blocked", 0, 6, "failed"},
	} {
		// Two fresh environments prove reset does not consume old queue/receipt
		// state. Timestamps/run IDs vary; the causal outcome must not.
		for reset := 0; reset < 2; reset++ {
			c := newCLI(t)
			c.gitRepo("ReleaseDemo")
			goal := "Synthetic offline fixture: independently check the required evidence file"
			line, err := json.Marshal(map[string]any{
				"type": "result", "subtype": "success", "result": scenario.claim,
				"session_id": "synthetic-offline-session", "total_cost_usd": 0,
			})
			if err != nil {
				t.Fatal(err)
			}
			bin := c.fakeClaude(string(line))
			out, stderr, code := c.runEnv([]string{"COMMANDEM_CLAUDE_BIN=" + bin, "COMMANDEM_AGENT_MEM_MB=0"},
				"autopilot", "ReleaseDemo", goal, "--agent", "claude", "--yes", "--force", "--max-turns", "1", "--verify", scenario.check)
			if code != scenario.code {
				t.Fatalf("%s reset %d exit=%d want=%d: %s %s", scenario.name, reset, code, scenario.code, out, stderr)
			}
			out, stderr, code = c.run("queue", "--receipts", "--json")
			if code != 0 {
				t.Fatalf("receipts: %s", stderr)
			}
			var envelope struct {
				Receipts []receipt `json:"receipts"`
			}
			if err := json.Unmarshal([]byte(out), &envelope); err != nil {
				t.Fatal(err)
			}
			if len(envelope.Receipts) != 1 {
				t.Fatalf("reset leaked receipts: %+v", envelope)
			}
			r := envelope.Receipts[0]
			if r.Project != "ReleaseDemo" || r.Task != goal || r.Reason != scenario.reason || r.VerifyFails != scenario.verifyFails || r.CostUSD != 0 || r.Turns != 1 || r.RunID == "" {
				t.Fatalf("%s reset %d wrong causal receipt: %+v", scenario.name, reset, r)
			}
			out, stderr, code = c.run("queue", "--json")
			if code != 0 {
				t.Fatalf("queue: %s", stderr)
			}
			type queueRow struct {
				RunID   string `json:"run_id"`
				Project string `json:"project"`
				Phase   string `json:"phase"`
				Reason  string `json:"reason"`
			}
			var queue struct {
				Runs []queueRow `json:"runs"`
			}
			if err := json.Unmarshal([]byte(out), &queue); err != nil {
				t.Fatal(err)
			}
			var row *queueRow
			for _, candidate := range queue.Runs {
				if candidate.RunID == r.RunID {
					copy := candidate
					row = &copy
					break
				}
			}
			if row == nil || row.Project != r.Project {
				t.Fatalf("receipt has no exact Fleet run join: %+v", r)
			}
			// Backstops are failed, genuine completion stays done, and the
			// existing reason survives the queue/receipt join unchanged.
			if row.Phase != scenario.phase {
				t.Fatalf("queue phase=%s want=%s", row.Phase, scenario.phase)
			}
			if row.Reason != r.Reason {
				t.Fatalf("queue/receipt disagree about completion evidence: %+v / %+v", row, r)
			}
			if scenario.reason == "blocked" && !strings.Contains(r.BlockedNote, "Synthetic fixture") {
				t.Fatalf("honest stop lost its reason: %+v", r)
			}
			if reset == 0 {
				artifacts = append(artifacts, artifact{
					Label: "Synthetic offline fixture - no model evaluation", Scenario: scenario.name,
					Goal: goal, Check: scenario.check, AgentClaim: scenario.claim, QueuePhase: row.Phase, Receipt: r,
					EvidenceKind: "real CLI verification and same-run receipt; no AST-guard claim or recording",
				})
			}
		}
	}
	// Optional owner-facing export is content-free of machine/user paths and
	// refuses a populated directory. Tests themselves need no export setting.
	if directory := os.Getenv("COMMANDEM_DEMO_EXPORT_DIR"); directory != "" {
		if !filepath.IsAbs(directory) {
			t.Fatal("demo export must be an absolute, empty directory")
		}
		entries, err := os.ReadDir(directory)
		if err != nil || len(entries) != 0 {
			t.Fatal("demo export directory must exist and be empty")
		}
		raw, err := json.MarshalIndent(map[string]any{"schema_version": 1, "synthetic": true, "scenarios": artifacts}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "evidence.json"), append(raw, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
