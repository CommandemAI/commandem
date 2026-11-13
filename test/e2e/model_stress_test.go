package e2e

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// `model --stress` is audit-shaped: without --execute it lists the scenarios
// and starts nothing.
func TestModelStressDryRunListsScenariosAndRunsNothing(t *testing.T) {
	c := newCLI(t)
	out, errb, code := c.run("model", "--stress", "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb)
	}
	var got struct {
		Stress struct {
			Mode      string `json:"mode"`
			Scenarios []struct {
				ID string `json:"id"`
			} `json:"scenarios"`
		} `json:"stress"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	if got.Stress.Mode != "dry-run" || len(got.Stress.Scenarios) < 42 {
		t.Fatalf("stress = %+v, want a dry run listing at least the 42 scenarios", got.Stress)
	}
	// Plain output lists them too and exits 0.
	plain, _, code := c.run("model", "--stress")
	if code != 0 || !strings.Contains(plain, "dry run") || !strings.Contains(plain, "G8") {
		t.Fatalf("plain dry run: exit %d\n%s", code, plain)
	}
	// Nothing was started: no support dir state was created by a dry run.
	if _, err := os.Stat(supportPath(c.home, "model_stress.json")); err == nil {
		t.Fatal("a dry run wrote model_stress.json")
	}
}

// --execute is refused inside an agent run or a plugin: the child must run
// without that marker or tools are never sent.
func TestModelStressExecuteRefusedInsideAgentRun(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		c := newCLI(t)
		out, errb, code := c.runEnv([]string{marker}, "model", "--stress", "--execute", "--arm", "fake", "--scenario", "L1")
		if code == 0 {
			t.Fatalf("%s: --execute was not refused", marker)
		}
		if strings.TrimSpace(out) != "" || !strings.HasPrefix(errb, "commandem:") {
			t.Fatalf("%s: stdout %q stderr %q, want clean stdout and a commandem: line", marker, out, errb)
		}
	}
}

// The fake arm end to end through the real binary: it runs the child with a
// scripted server and reports the verdicts as {"stress":{...}}.
func TestModelStressExecuteFakeArmJSON(t *testing.T) {
	c := newCLI(t)
	out, errb, code := c.run("model", "--stress", "--execute", "--arm", "fake", "--scenario", "L1,G8", "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errb)
	}
	var got struct {
		Stress struct {
			Mode string `json:"mode"`
			Fake struct {
				Harness struct {
					Pass  int `json:"pass"`
					Fail  int `json:"fail"`
					Infra int `json:"infra"`
				} `json:"harness"`
				Scenarios []struct {
					ID      string `json:"id"`
					Harness string `json:"harness"`
				} `json:"scenarios"`
			} `json:"fake"`
		} `json:"stress"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	if got.Stress.Mode != "executed" || len(got.Stress.Fake.Scenarios) != 2 {
		t.Fatalf("stress = %+v", got.Stress)
	}
	for _, s := range got.Stress.Fake.Scenarios {
		if s.Harness != "pass" {
			t.Errorf("%s harness = %s, want pass on main", s.ID, s.Harness)
		}
	}
	// The run was isolated: the verb's own HOME (c.home) holds no chat state for the fixture.
	if _, err := os.Stat(supportPath(c.home, "model_stress.json")); err == nil {
		t.Fatal("the fake arm wrote model_stress.json")
	}
}
