package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestExperimentSealRoundTrip drives the real binary: dry run writes
// nothing, --apply seals into <support>/sealed, --seal-verify passes, a
// tampered kept file fails verify, and --seal-drop refuses.
func TestExperimentSealRoundTrip(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	study := supportPath(c.home, "research-archive", "s1")
	files := map[string]string{
		"PREREGISTRATION.md":     "# p\n",
		"RESULTS.md":             "# r\n",
		"plan.json":              `{"cells":[{"id":"u1"},{"id":"u2"}]}`,
		"u1/result.json":         `{"status":"observed"}`,
		"u1/request.json":        `{}`,
		"u2/result.infra-1.json": `{"status":"infrastructure_failure"}`,
	}
	past := time.Now().Add(-100 * time.Hour)
	for rel, body := range files {
		p := filepath.Join(study, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, past, past)
	}
	anchor := filepath.Join(c.home, "anchors")

	out, errs, code := c.run("experiment", "--seal", "s1", "--seal-anchor", anchor, "--json")
	if code != 0 {
		t.Fatalf("dry run exit %d: %s %s", code, out, errs)
	}
	var dry struct {
		Seal struct {
			Applied bool `json:"applied"`
			Units   struct {
				Planned, Attempts int
			} `json:"units"`
		} `json:"seal"`
	}
	if err := json.Unmarshal([]byte(out), &dry); err != nil || dry.Seal.Applied || dry.Seal.Units.Planned != 2 || dry.Seal.Units.Attempts != 2 {
		t.Fatalf("dry run json: %v %s", err, out)
	}
	if _, err := os.Stat(supportPath(c.home, "sealed")); err == nil {
		t.Fatal("dry run created the sealed directory")
	}

	if _, errs, code = c.run("experiment", "--seal", "s1", "--seal-anchor", anchor, "--apply"); code != 0 {
		t.Fatalf("apply exit %d: %s", code, errs)
	}
	if out, errs, code = c.run("experiment", "--seal-verify", "s1", "--seal-anchor", anchor, "--json"); code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("verify exit %d: %s %s", code, out, errs)
	}
	tamper := supportPath(c.home, "sealed", "s1", "kept", "u1", "result.json")
	if err := os.WriteFile(tamper, []byte(`{"status":"failed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _, code = c.run("experiment", "--seal-verify", "s1", "--seal-anchor", anchor); code != 1 || !strings.Contains(out, "hash mismatch") {
		t.Fatalf("tamper not caught: exit %d %s", code, out)
	}
	if _, errs, code = c.run("experiment", "--seal-drop", "s1"); code != 1 || !strings.Contains(errs, "not enabled") {
		t.Fatalf("drop must refuse: exit %d %s", code, errs)
	}
	if _, err := os.Stat(filepath.Join(study, "u1", "result.json")); err != nil {
		t.Fatal("sealing removed a source file")
	}
}
