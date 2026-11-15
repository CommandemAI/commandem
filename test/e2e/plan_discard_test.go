package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestStoredPlanDiscardCLI(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("PlanDiscardDemo")
	path := supportPath(c.home, "agents.json")
	fixture := []byte(`{"schema_version":2,"agents":{"PlanDiscardDemo":{"project":"PlanDiscardDemo","agent":"claude","task":"Read-only fixture question","plan":"# Answer\nNo changes requested.","phase":"planned","created_at":"2026-11-15T12:00:00Z"}},"runs":[]}`)
	if err := os.WriteFile(path, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	out, diagnostic, code := c.run("approve", "--discard", "--json", "PlanDiscardDemo")
	if code != 0 || diagnostic != "" {
		t.Fatalf("preview exit=%d stdout=%q stderr=%q", code, out, diagnostic)
	}
	var preview struct {
		Plan struct {
			Revision string `json:"revision"`
			Plan     string `json:"plan"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &preview); err != nil || preview.Plan.Revision == "" || preview.Plan.Plan == "" {
		t.Fatalf("bad named preview: %v %q", err, out)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, fixture) {
		t.Fatal("read-only preview rewrote the store")
	}
	for _, environment := range [][]string{{"COMMANDEM_AGENT_RUN=1"}, {"COMMANDEM_PLUGIN=1"}} {
		out, diagnostic, code = c.runEnv(environment, "approve", "--discard", "--yes", "--expect-plan", preview.Plan.Revision, "PlanDiscardDemo")
		expected := "`approve` is refused inside an unattended agent run"
		if strings.HasPrefix(environment[0], "COMMANDEM_PLUGIN=") {
			expected = "`approve` is refused for a plugin-invoked commandem"
		}
		if code == 0 || out != "" || !strings.Contains(diagnostic, expected) {
			t.Fatalf("context refusal: exit=%d stdout=%q stderr=%q", code, out, diagnostic)
		}
		unchanged, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(unchanged, fixture) {
			t.Fatal("context refusal changed the stored plan")
		}
	}
	out, diagnostic, code = c.run("approve", "--discard", "PlanDiscardDemo")
	if code == 0 || out != "" || !strings.Contains(diagnostic, "requires confirmation") {
		t.Fatalf("non-terminal confirmation: exit=%d stdout=%q stderr=%q", code, out, diagnostic)
	}
	out, diagnostic, code = c.run("approve", "--discard", "--yes", "--expect-plan", preview.Plan.Revision, "PlanDiscardDemo")
	if code != 0 || !strings.Contains(out, "Discarded") || diagnostic != "" {
		t.Fatalf("discard: exit=%d stdout=%q stderr=%q", code, out, diagnostic)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Agents map[string]struct {
			Phase string `json:"phase"`
			Plan  string `json:"plan"`
		} `json:"agents"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	st := saved.Agents["PlanDiscardDemo"]
	if st.Phase != "dismissed" || st.Plan != preview.Plan.Plan {
		t.Fatalf("plan lost or remains executable: %#v", st)
	}
}
