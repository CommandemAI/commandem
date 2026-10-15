package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestExperimentLifecycleInvalidMoneyKeepsLegacyJSON(t *testing.T) {
	lifecycleCLIIsolate(t)
	t.Chdir(t.TempDir())
	finiteCode, finiteOut := lifecycleScientificMoneyCLI(t, "cap_usd=100\nspend_usd=1\n")
	invalidCode, invalidOut := lifecycleScientificMoneyCLI(t, "cap_usd=nan\nspend_usd=inf\n")
	t.Logf("LIFECYCLE_MONEY_CONTROL finite_exit=%d nonfinite_exit=%d", finiteCode, invalidCode)
	if finiteCode != 0 {
		t.Fatalf("valid scientific/finite metadata opposite failed: exit=%d stdout=%s", finiteCode, finiteOut)
	}
	finite := decodeLifecycleScientificMoney(t, finiteOut)
	assertLifecycleLegacyMoneySuite(t, finite)
	if len(finite.Experiments) != 1 || finite.Experiments[0].CapUSD == nil || *finite.Experiments[0].CapUSD != 100 || finite.Experiments[0].SpendUSD == nil || *finite.Experiments[0].SpendUSD != 1 {
		t.Fatalf("finite lifecycle opposite not delivered: %s", finiteOut)
	}
	if invalidCode != 0 {
		t.Fatalf("nonfinite lifecycle metadata blocked valid scientific list JSON: exit=%d stdout=%s", invalidCode, invalidOut)
	}
	invalid := decodeLifecycleScientificMoney(t, invalidOut)
	assertLifecycleLegacyMoneySuite(t, invalid)
	if len(invalid.Experiments) != 1 {
		t.Fatalf("named lifecycle ledger missing: %s", invalidOut)
	}
	row := invalid.Experiments[0]
	if row.CapUSD != nil || row.SpendUSD != nil {
		t.Errorf("invalid lifecycle money was not projected as null: %s", invalidOut)
	}
	codes := map[string]bool{}
	for _, finding := range row.Findings {
		codes[finding.Code] = true
	}
	for _, code := range []string{"invalid_cap_usd", "invalid_spend_usd"} {
		if !codes[code] {
			t.Errorf("invalid money omitted advisory finding %s: %s", code, invalidOut)
		}
	}
}

type lifecycleScientificMoneyEnvelope struct {
	SchemaVersion int `json:"schema_version"`
	Suites        []struct {
		Name    string            `json:"name"`
		Metric  string            `json:"metric"`
		Arms    []string          `json:"arms"`
		Cells   []json.RawMessage `json:"cells"`
		CostUSD *float64          `json:"cost_usd"`
		Claim   string            `json:"claim"`
	} `json:"suites"`
	Experiments []struct {
		CapUSD   *float64 `json:"cap_usd"`
		SpendUSD *float64 `json:"spend_usd"`
		Findings []struct {
			Code string `json:"code"`
		} `json:"findings"`
	} `json:"experiments"`
}

func decodeLifecycleScientificMoney(t *testing.T, output string) lifecycleScientificMoneyEnvelope {
	t.Helper()
	var got lifecycleScientificMoneyEnvelope
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("list did not emit clean JSON: %v stdout=%s", err, output)
	}
	return got
}

func assertLifecycleLegacyMoneySuite(t *testing.T, got lifecycleScientificMoneyEnvelope) {
	t.Helper()
	if got.SchemaVersion != 1 || len(got.Suites) != 1 {
		t.Fatalf("legacy index envelope changed: %+v", got)
	}
	suite := got.Suites[0]
	if suite.Name != "scientific-money" || suite.Metric != "pass" || len(suite.Arms) != 2 || suite.Arms[0] != "a" || suite.Arms[1] != "b" || len(suite.Cells) != 2 || suite.CostUSD == nil || suite.Claim == "" {
		t.Fatalf("native-required scientific Suite fields lost: %+v", suite)
	}
}

func lifecycleScientificMoneyCLI(t *testing.T, money string) (int, string) {
	t.Helper()
	root := t.TempDir()
	rows := "{\"run_id\":\"run-a\",\"unit\":\"u-a\",\"arm\":\"a\",\"model\":\"synthetic-model\",\"metric\":\"pass\",\"value\":1,\"status\":\"observed\"}\n" +
		"{\"run_id\":\"run-b\",\"unit\":\"u-b\",\"arm\":\"b\",\"model\":\"synthetic-model\",\"metric\":\"pass\",\"value\":0,\"status\":\"observed\"}\n"
	if err := os.WriteFile(filepath.Join(root, "results.jsonl"), []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "commandem.toml")
	body := "name='MoneyFixture'\n[[experiment]]\nname='scientific-money'\nmetric='pass'\narms=['a','b']\nresults=['results.jsonl']\nstatus='running'\nbilling_route='local'\nspend_source='reported'\nspend_evidence=['synthetic fixture']\n" + money
	if err := os.WriteFile(manifest, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return execVerbStdout(t, "experiment", "--list", "--manifest", manifest, "--json")
}
