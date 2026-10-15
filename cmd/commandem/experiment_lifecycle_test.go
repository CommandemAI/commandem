package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Literal TOML and the real command tree compile before lifecycle Go types or
// flags exist. These assertions discriminate the absent feature semantically.
func TestExperimentLifecycleListJSONKeepsLegacyAndAddsNamedLedger(t *testing.T) {
	manifest := lifecycleCLIFixture(t)
	code, out := execVerbStdout(t, "experiment", "--list", "--manifest", manifest, "--json")
	if code != 0 {
		t.Fatalf("list exit=%d, stdout=%s", code, out)
	}
	var got struct {
		SchemaVersion int               `json:"schema_version"`
		Suites        []json.RawMessage `json:"suites"`
		Experiments   []struct {
			Name     string   `json:"name"`
			Status   string   `json:"status"`
			CapUSD   *float64 `json:"cap_usd"`
			SpendUSD *float64 `json:"spend_usd"`
		} `json:"experiments"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != 1 || got.Suites == nil || len(got.Suites) != 0 {
		t.Errorf("legacy statistical index must remain schema1 and exclude documentary entries: %s", out)
	}
	if len(got.Experiments) != 1 {
		t.Fatalf("named lifecycle ledger must include the explicit manifest: %s", out)
	}
	row := got.Experiments[0]
	if row.Name != "documentary" || row.Status != "running" || row.CapUSD == nil || *row.CapUSD != 10 || row.SpendUSD == nil || *row.SpendUSD != 8 {
		t.Fatalf("lifecycle metadata lost or invented: %s", out)
	}
}

func TestExperimentLifecycleShowUsesNamedObjectWithoutStatisticalIngestion(t *testing.T) {
	manifest := lifecycleCLIFixture(t)
	code, out := execVerbStdout(t, "experiment", "--show", "documentary", "--manifest", manifest, "--json")
	if code != 0 {
		t.Fatalf("show exit=%d; lifecycle show must not ingest the missing documentary result: %s", code, out)
	}
	var got struct {
		Experiment struct {
			Name string `json:"name"`
		} `json:"experiment"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Experiment.Name != "documentary" {
		t.Fatalf("named experiment object missing: err=%v stdout=%s", err, out)
	}
}

func TestExperimentLifecycleGlobalListOutsideProjectKeepsArrayShape(t *testing.T) {
	lifecycleCLIIsolate(t)
	t.Chdir(t.TempDir())
	code, out := execVerbStdout(t, "experiment", "--list", "--json")
	if code != 0 {
		t.Fatalf("global list outside a project exit=%d stdout=%s", code, out)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"suites", "experiments"} {
		if string(got[key]) != "[]" {
			t.Errorf("empty %s must be a named array: %s", key, out)
		}
	}
}

func lifecycleCLIIsolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CFFIXED_USER_HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
}

func lifecycleCLIFixture(t *testing.T) string {
	t.Helper()
	lifecycleCLIIsolate(t)
	manifest := filepath.Join(t.TempDir(), "commandem.toml")
	data := `name = "LifecycleFixture"
[[experiment]]
name = "documentary"
lifecycle_only = true
status = "running"
billing_route = "api_credits"
cap_usd = 10.0
spend_usd = 8.0
spend_source = "reported"
results_paths = ["not-a-statistical-input.md"]
`
	if err := os.WriteFile(manifest, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return manifest
}
