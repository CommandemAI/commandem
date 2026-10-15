package experiment

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLifecycleLegacyIndexJSONInvalidMoneyAdvisory(t *testing.T) {
	finite := lifecycleLegacyMoneyIndex(t, "cap_usd=100\nspend_usd=1\n")
	invalid := lifecycleLegacyMoneyIndex(t, "cap_usd=nan\nspend_usd=inf\n")
	finiteJSON, finiteErr := json.Marshal(finite)
	invalidJSON, invalidErr := json.Marshal(invalid)
	t.Logf("LIFECYCLE_LEGACY_MONEY_CONTROL finite_json=%t nonfinite_json=%t", finiteErr == nil, invalidErr == nil)
	if finiteErr != nil || !json.Valid(finiteJSON) {
		t.Fatalf("finite scientific healthy opposite did not encode: %v", finiteErr)
	}
	if len(finite.Suites) != 1 || len(invalid.Suites) != 1 || len(finite.Suites[0].Cells) != 2 || len(invalid.Suites[0].Cells) != 2 {
		t.Fatal("valid scientific result treatment was not delivered to both indexes")
	}
	if finite.Suites[0].ProtocolHashActual == "" || finite.Suites[0].ProtocolHashActual != invalid.Suites[0].ProtocolHashActual {
		t.Fatal("administrative money changed statistical protocol hash")
	}
	if invalidErr != nil {
		t.Fatalf("invalid lifecycle money escaped through legacy Index JSON: %v", invalidErr)
	}
	var decoded struct {
		SchemaVersion int `json:"schema_version"`
		Suites        []struct {
			Name    string            `json:"name"`
			Metric  string            `json:"metric"`
			Arms    []string          `json:"arms"`
			Cells   []json.RawMessage `json:"cells"`
			CostUSD *float64          `json:"cost_usd"`
		} `json:"suites"`
	}
	if err := json.Unmarshal(invalidJSON, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.SchemaVersion != 1 || len(decoded.Suites) != 1 || decoded.Suites[0].Name != "scientific-money" || decoded.Suites[0].Metric != "pass" || len(decoded.Suites[0].Arms) != 2 || len(decoded.Suites[0].Cells) != 2 || decoded.Suites[0].CostUSD == nil {
		t.Fatalf("legacy native fields changed while handling invalid lifecycle money: %s", invalidJSON)
	}
}

func lifecycleLegacyMoneyIndex(t *testing.T, money string) Index {
	t.Helper()
	root := t.TempDir()
	rows := "{\"run_id\":\"run-a\",\"unit\":\"u-a\",\"arm\":\"a\",\"model\":\"synthetic-model\",\"metric\":\"pass\",\"value\":1,\"status\":\"observed\"}\n" +
		"{\"run_id\":\"run-b\",\"unit\":\"u-b\",\"arm\":\"b\",\"model\":\"synthetic-model\",\"metric\":\"pass\",\"value\":0,\"status\":\"observed\"}\n"
	if err := os.WriteFile(filepath.Join(root, "results.jsonl"), []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "commandem.toml")
	body := "[[experiment]]\nname='scientific-money'\nmetric='pass'\narms=['a','b']\nresults=['results.jsonl']\nstatus='running'\nbilling_route='local'\nspend_source='reported'\nspend_evidence=['synthetic fixture']\n" + money
	if err := os.WriteFile(manifest, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := List(manifest, nil)
	if err != nil {
		t.Fatalf("scientific result fixture failed before JSON: %v", err)
	}
	if len(got.Suites) != 1 || got.Suites[0].Report == nil || got.Suites[0].ReportError != "" {
		t.Fatalf("scientific fixture not accepted before encoding: %+v", got)
	}
	return got
}
