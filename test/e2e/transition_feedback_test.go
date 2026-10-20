package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTransitionFeedbackUsesDeliveredManifestAndSeparateLedger(t *testing.T) {
	t.Parallel()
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

func TestTransitionFeedbackRelationshipIsSeparateAndReachesMetrics(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "support")
	manifestPath := filepath.Join(supportDir, "context_manifests", "run-e2e-rel", "1.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o700); err != nil {
		t.Fatal(err)
	}
	secret := "must never enter relationship feedback"
	manifest := `{
  "schema_version": 1,
  "captured_at": "2026-09-27T12:00:00Z",
  "run_id": "run-e2e-rel",
  "session_id": "session-e2e-rel",
  "turn_seq": 1,
  "agent": "codex",
  "project": "Commandem",
  "account": "work",
  "request_bytes": 100,
  "token_estimate": 25,
  "entries": [{"id":"ctx:1","state":"delivered","kind":"session","identity":"candidate:e2e","project":"Commandem","provider":"claude","account":"default","permission":"allowed","precedence":"matrix","content":"` + secret + `"}],
  "unknown": [],
  "transition": {"transition_id":"transition:e2e-rel","plan_revision":"sha256:plan","preview_revision":"sha256:preview","payload_revision":"sha256:payload","matrix_revision":"sha256:matrix"}
}`
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_HOME=" + supportDir}

	// --relationship alone must not touch the bridge-outcome ledger.
	out, stderr, code := c.runEnv(env, "transition", "feedback", "--json", "--manifest-owner", "run-e2e-rel",
		"--manifest-turn", "1", "--candidate", "candidate:e2e", "--relationship", "related")
	if code != 0 || !strings.Contains(out, `"recorded": true`) || strings.Contains(out, secret) {
		t.Fatalf("feedback exit=%d stderr=%s out=%s", code, stderr, out)
	}
	if _, err := os.Stat(filepath.Join(supportDir, "matrix_bridge_feedback.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("relationship-only feedback touched the bridge outcome ledger: %v", err)
	}
	relLedger, err := os.ReadFile(filepath.Join(supportDir, "matrix_relationship_feedback.jsonl"))
	if err != nil || strings.Contains(string(relLedger), secret) {
		t.Fatalf("relationship ledger=%q err=%v", relLedger, err)
	}
	if _, err := os.Stat(filepath.Join(supportDir, "matrix_feedback.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("relationship feedback leaked into Mission 592's training corpus file: %v", err)
	}

	out, stderr, code = c.runEnv(env, "transition", "feedback-status", "--json")
	if code != 0 {
		t.Fatalf("status exit=%d stderr=%s out=%s", code, stderr, out)
	}
	var status struct {
		RelationshipSummary struct {
			Ratings int `json:"ratings"`
			Related int `json:"related"`
		} `json:"relationship_summary"`
		RelationshipLabelCorpus struct {
			Labels int `json:"labels"`
		} `json:"relationship_label_corpus"`
	}
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("decode status: %v out=%s", err, out)
	}
	if status.RelationshipSummary.Ratings != 1 || status.RelationshipSummary.Related != 1 {
		t.Fatalf("relationship summary wrong: %+v", status.RelationshipSummary)
	}
	if status.RelationshipLabelCorpus.Labels != 0 {
		t.Fatalf("Mission 592 training corpus was not independent: %+v", status.RelationshipLabelCorpus)
	}

	// The lightweight coverage event must reach commandem metrics --family
	// matrix, carrying only ids/enums -- never the manifest's secret text.
	out, stderr, code = c.runEnv(env, "metrics", "--family", "matrix", "--json")
	if code != 0 || strings.Contains(out, secret) {
		t.Fatalf("metrics exit=%d stderr=%s out=%s", code, stderr, out)
	}
	var metrics struct {
		Metrics struct {
			Matrix struct {
				RelationshipRatings int `json:"relationship_ratings"`
				RelationshipRelated int `json:"relationship_related"`
			} `json:"matrix"`
		} `json:"metrics"`
	}
	if err := json.Unmarshal([]byte(out), &metrics); err != nil {
		t.Fatalf("decode metrics: %v out=%s", err, out)
	}
	if metrics.Metrics.Matrix.RelationshipRatings != 1 || metrics.Metrics.Matrix.RelationshipRelated != 1 {
		t.Fatalf("metrics did not report the relationship signal: out=%s", out)
	}
}

func TestTransitionDeliverRequiresAVersionedRequestBoundaryArtifact(t *testing.T) {
	t.Parallel()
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
