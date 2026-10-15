package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Existing API, real gate and ordinary diff: sensitive bytes are delivered in
// the real --question argument only. No error text or synthetic Run shortcut
// stands in for the CLI/provider preflight or persisted artifact boundary.
func TestAuditPrivacySkipQuestionDoesNotLeakToJSONOrPersistence(t *testing.T) {
	project, marker, canary := auditPrivacyFixture(t, false)
	question := "Review this fixture token=" + canary
	code, output := execVerbStdout(t, "audit", project, "--agents", "claude", "--model", "sonnet",
		"--question", question, "--execute", "--json", "--min-confidence", "0")
	if code != 0 {
		t.Errorf("named question privacy skip exit=%d, want0", code)
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(output), &object); err != nil {
		t.Fatal("question privacy skip must emit machine-readable JSON")
	}
	requireAuditPrivacySkip(t, object)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("sensitive question must be refused before fake-provider launch")
	}
	if strings.Contains(output, canary) {
		t.Error("privacy-skipped JSON exposes synthetic sensitive question")
	}
	persisted := auditPrivacyPersisted(t, canary)
	requireAuditPrivacySkip(t, persisted)
	if field, ok := persisted["question"].(string); ok && strings.Contains(field, canary) {
		t.Error("privacy-skipped durable question retains synthetic sensitive input")
	}
}

func TestAuditPrivacySkipReportsPreparedMaterialWithoutClaimingSend(t *testing.T) {
	project, marker, _ := auditPrivacyFixture(t, true)
	code, output := execVerbStdout(t, "audit", project, "--agents", "claude", "--model", "sonnet", "--execute", "--json", "--min-confidence", "0")
	if code != 0 {
		t.Fatal("fixture skip did not complete")
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(output), &record); err != nil {
		t.Fatal(err)
	}
	requireAuditPrivacySkip(t, record)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("instrument_invalid: blocked fixture launched")
	}
	if _, exists := record["material_sent_chars"]; exists {
		t.Error("zero-launch skip incorrectly reports sent material")
	}
	if n, ok := record["material_prepared_chars"].(float64); !ok || n <= 0 {
		t.Error("prepared input count missing")
	}
}
