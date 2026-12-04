package opencodepreflight

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type fixtureCase struct {
	Name           string   `json:"name"`
	Integrations   []string `json:"integrations"`
	Env            []string `json:"env"`
	Model          string   `json:"model"`
	OK             bool     `json:"ok"`
	ReasonContains string   `json:"reason_contains"`
}

func TestCheckAgainstFixtures(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "test", "fixtures", "opencode-preflight", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []fixtureCase `json:"cases"`
	}
	if err := json.Unmarshal(body, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) < 10 {
		t.Fatalf("fixture shrank to %d cases", len(f.Cases))
	}
	refused := 0
	for _, c := range f.Cases {
		got := Check(Input{Integrations: c.Integrations, Env: c.Env, Model: c.Model})
		if got.OK != c.OK {
			t.Errorf("%s: OK=%v want %v (reason %q)", c.Name, got.OK, c.OK, got.Reason)
			continue
		}
		if !c.OK {
			refused++
			if got.Reason == "" || !strings.Contains(got.Reason, c.ReasonContains) {
				t.Errorf("%s: reason %q lacks %q", c.Name, got.Reason, c.ReasonContains)
			}
		}
	}
	if refused == 0 {
		t.Fatal("no refusing case: the gate was never seen red")
	}
}

func TestReasonNeverEchoesEnvValues(t *testing.T) {
	got := Check(Input{Integrations: []string{"github-copilot"}, Env: []string{"OPENAI_API_KEY=sk-secret-value"}})
	if got.OK || strings.Contains(got.Reason, "sk-secret-value") {
		t.Fatalf("leaked or passed: %+v", got)
	}
}

// vocabShape is the Go half of the cross-language contract; the Swift half is
// OpenCodeQualificationContractTests.
type vocabShape struct {
	Q struct {
		Version     string   `json:"version"`
		DisplayName string   `json:"display_name"`
		Integration string   `json:"allowed_integration"`
		ModelPrefix string   `json:"model_prefix"`
		RefusedEnv  []string `json:"refused_env"`
	} `json:"opencode_qualification"`
}

func TestVocabMatchesPackage(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v vocabShape
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	if v.Q.Version != QualifiedVersion || v.Q.DisplayName != DisplayName ||
		v.Q.Integration != AllowedIntegration || v.Q.ModelPrefix != ModelPrefix ||
		!reflect.DeepEqual(v.Q.RefusedEnv, RefusedEnv) {
		t.Fatalf("vocab opencode_qualification drifted from package: %+v", v.Q)
	}
	ver, err := os.ReadFile(filepath.Join("..", "..", "test", "fixtures", "opencode-v2.4.4", "version.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(ver)) != "opencode "+QualifiedVersion {
		t.Fatalf("pinned fixture %q vs %q", ver, QualifiedVersion)
	}
}

func TestParseIntegrations(t *testing.T) {
	got := ParseIntegrations("github-copilot\n\nopenai\n")
	if !reflect.DeepEqual(got, []string{"github-copilot", "openai"}) {
		t.Fatalf("%v", got)
	}
}
