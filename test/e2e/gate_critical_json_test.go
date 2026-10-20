package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	gc "github.com/CommandemAI/commandem/internal/gatecontract"
)

func TestGateCriticalJSONActualPreflight(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"reviewed", "unreviewed", "future", "ambiguous"} {
		t.Run(kind, func(t *testing.T) {
			c, dir := propertyDisclosureProject(t)
			zero := 0
			hash := func(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }
			contract := gc.GateContract{Format: gc.ContractFormat, SchemaVersion: 1, ID: "private-selector", Title: "Private selector command", Project: "property-project", Goal: "Private real control dispatch", Aggregation: gc.AggregateAll, FailurePolicy: gc.FailureStop, Limitations: []string{"Synthetic private control, no production readiness proof."}, Provenance: gc.Provenance{Source: gc.ProvenanceUserAuthored, Reviewed: true}, Claims: []gc.CompletionClaim{{ID: "c", Statement: "Private command discriminates", Evidence: []gc.EvidenceRequirement{{ID: "e", Kind: gc.EvidenceTest, Description: "Private output"}}, Checks: []gc.GateCheck{{ID: "k", Kind: gc.CheckCommand, EvidenceIDs: []string{"e"}, Command: "./private-check.sh", WorkingDirectory: ".", TimeoutSeconds: 5, Expected: gc.CheckExpectation{ExitCode: &zero}, NegativeControl: &gc.ControlSpec{Fixture: "red.txt", FixtureSHA256: hash("red"), Expected: gc.ControlRed}, PositiveControl: &gc.ControlSpec{Fixture: "green.txt", FixtureSHA256: hash("green"), Expected: gc.ControlGreen}}}}}}
			if kind == "unreviewed" {
				contract.Provenance.Reviewed = false
			}
			if kind == "future" {
				contract.SchemaVersion = 2
			}
			raw, err := json.Marshal(contract)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "ambiguous" {
				if bytes.Count(raw, []byte(`"reviewed":true`)) != 1 {
					t.Fatal("INVALID_DUPLICATE_FIXTURE")
				}
				raw = bytes.Replace(raw, []byte(`"reviewed":true`), []byte(`"reviewed":false,"reviewed":true`), 1)
			}
			path := filepath.Join(dir, ".commandem", "gates", "private-selector.json")
			if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			writeF(t, filepath.Join(dir, "red.txt"), "red")
			writeF(t, filepath.Join(dir, "green.txt"), "green")
			script := filepath.Join(dir, "private-check.sh")
			writeF(t, script, "#!/bin/sh\nprintf '%s\\n' \"$COMMANDEM_GATE_CONTROL\" >> private-marker\ncase \"$(cat \"$COMMANDEM_GATE_FIXTURE\")\" in red) exit 1;; green) exit 0;; *) exit 99;; esac\n")
			if err = os.Chmod(script, 0700); err != nil {
				t.Fatal(err)
			}
			before := propertyDisclosureTree(t, dir)
			out, se, code := propertyDisclosureRun(c, nil, "gate", "preflight", "property-project", "--file", ".commandem/gates/private-selector.json", "--json")
			marker, e := os.ReadFile(filepath.Join(dir, "private-marker"))
			after := propertyDisclosureTree(t, dir)
			delete(after, "private-marker")
			if !reflect.DeepEqual(before, after) {
				t.Fatal("preflight changed more than owned marker")
			}
			if kind == "reviewed" {
				if code != 0 || e != nil || string(marker) != "negative\npositive\n" || !strings.Contains(out, `"status": "passed"`) {
					t.Fatal("INVALID_HEALTHY_CONTROL_DELIVERY", code, string(marker), e, out, se)
				}
				t.Log("REAL_PRIVATE_CONTROL_PROCESS delivered negative+positive; no apply/gate writes")
				return
			}
			if code == 0 || !os.IsNotExist(e) {
				t.Errorf("AMBIGUOUS_OR_UNADMITTED_REAL_CONTROL kind=%s exit=%d marker=%q marker_error=%v stdout=%s stderr=%s", kind, code, marker, e, out, se)
			}
		})
	}
}
