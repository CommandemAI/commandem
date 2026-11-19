package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// One malformed global policy.toml is reported once at fleet level; no
// project carries it as its own failing policy_readable check.
func TestHealthReportsAMalformedGlobalPolicyOnce(t *testing.T) {
	ownerEyeEligibilityFixture(t)
	if support.Dir() != os.Getenv("COMMANDEM_HOME") {
		t.Fatal("support dir escaped the private fixture")
	}
	if err := os.WriteFile(support.Path("policy.toml"), []byte("this is = = not toml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Fleet One", "Fleet Two", "Fleet Three"} {
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
	}
	_, raw, _ := healthOwnerEyeCaptureCLI(t, "health", "--json")
	var report struct {
		Projects []health.Project `json:"projects"`
		Fleet    []health.Result  `json:"fleet"`
	}
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		t.Fatalf("not JSON: %v: %s", err, raw)
	}
	if len(report.Projects) != 3 {
		t.Fatalf("projects = %d, want 3", len(report.Projects))
	}
	for _, p := range report.Projects {
		for _, c := range p.Checks {
			if c.Name == "policy_readable" && c.Status != health.StatusPass {
				t.Errorf("%s carries the global policy failure: %+v", p.ProjectName, c)
			}
		}
	}
	if len(report.Fleet) != 1 || report.Fleet[0].Status != health.StatusFail ||
		!strings.Contains(report.Fleet[0].Message, filepath.Base(support.Path("policy.toml"))) {
		t.Fatalf("want one failing fleet item naming policy.toml, got %+v", report.Fleet)
	}
}
