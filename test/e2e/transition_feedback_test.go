package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransitionFeedbackUsesDeliveredManifestAndSeparateLedger(t *testing.T) {
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "support")
	manifestPath := filepath.Join(supportDir, "context_manifests", "run-e2e", "1.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schema_version": 1,
  "captured_at": "2026-09-27T12:00:00Z",
  "run_id": "run-e2e",
  "session_id": "session-e2e",
  "turn_seq": 1,
  "agent": "codex",
  "project": "Commandem",
  "account": "work",
  "request_bytes": 100,
  "token_estimate": 25,
  "entries": [{"id":"ctx:1","state":"delivered","kind":"session","identity":"candidate:e2e","project":"Commandem","provider":"claude","account":"default","permission":"allowed","precedence":"matrix","content":"must never enter feedback"}],
  "unknown": [],
  "transition": {"transition_id":"transition:e2e","plan_revision":"sha256:plan","preview_revision":"sha256:preview","payload_revision":"sha256:payload","matrix_revision":"sha256:matrix"}
}`
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_HOME=" + supportDir}
	out, stderr, code := c.runEnv(env, "transition", "feedback", "--json", "--manifest-owner", "run-e2e",
		"--manifest-turn", "1", "--candidate", "candidate:e2e", "--rating", "useful")
	if code != 0 || !strings.Contains(out, `"recorded": true`) || !strings.Contains(out, `"relationship_training": "separate"`) {
		t.Fatalf("feedback exit=%d stderr=%s out=%s", code, stderr, out)
	}
	ledger, err := os.ReadFile(filepath.Join(supportDir, "matrix_bridge_feedback.jsonl"))
	if err != nil || strings.Contains(string(ledger), "must never enter feedback") || strings.Contains(string(ledger), "related") {
		t.Fatalf("bridge ledger=%q err=%v", ledger, err)
	}
	if _, err := os.Stat(filepath.Join(supportDir, "matrix_feedback.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("relationship ledger was touched: %v", err)
	}

	out, stderr, code = c.runEnv(env, "transition", "feedback-status", "--json")
	if code != 0 || !strings.Contains(out, `"ratings": 1`) || !strings.Contains(out, `"useful": 1`) {
		t.Fatalf("status exit=%d stderr=%s out=%s", code, stderr, out)
	}
}

func TestTransitionDeliverRequiresAVersionedRequestBoundaryArtifact(t *testing.T) {
	c := newCLI(t)
	out, stderr, code := c.run("transition", "deliver", "--json")
	if code != 2 || stderr != "" || !strings.Contains(out, `"code": "delivery_file_required"`) {
		t.Fatalf("missing delivery artifact exit=%d stderr=%q out=%q", code, stderr, out)
	}

	secret := "private-reviewed-payload"
	out, stderr, code = c.runStdin(secret, "transition", "deliver", "--json", "--delivery-file", "-")
	if code != 2 || stderr != "" || !strings.Contains(out, `"code": "delivery_invalid"`) ||
		strings.Contains(out, secret) {
		t.Fatalf("malformed delivery artifact exit=%d stderr=%q out=%q", code, stderr, out)
	}
}
