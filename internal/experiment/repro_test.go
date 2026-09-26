package experiment

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reproStatus(report ReproducibilityReport, name string) ReproducibilityCheck {
	for _, check := range report.Checks {
		if check.Name == name {
			return check
		}
	}
	return ReproducibilityCheck{}
}

func TestReproducibilityFailsWithCausalEvidenceAndPassesAfterCorrection(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"runner.py":         "print('run')\n",
		"results.jsonl":     "{}\n",
		"requirements.lock": "package==1.2.3 --hash=sha256:abc\n",
		"datasheet.md":      "# Synthetic fixtures\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	declaration := Declaration{Name: "study", Scripts: []string{"runner.py"}, Results: []string{"results.jsonl"}}
	report := CheckReproducibility(root, declaration)
	for _, name := range []string{"seed", "environment", "dataset", "regeneration", "protocol"} {
		if check := reproStatus(report, name); check.Status != ReproFail || len(check.Evidence) == 0 {
			t.Fatalf("%s = %+v", name, check)
		}
	}
	if check := reproStatus(report, "artifact_hygiene"); check.Status != ReproPass {
		t.Fatalf("artifact hygiene = %+v", check)
	}

	zero := int64(0)
	declaration.Seed = &zero
	declaration.Environment = []string{"requirements.lock"}
	declaration.Datasheet = "datasheet.md"
	declaration.Regenerate = "python3 runner.py"
	actual, err := ComputeProtocolHash(root, declaration)
	if err != nil {
		t.Fatal(err)
	}
	declaration.ProtocolHash = actual
	report = CheckReproducibility(root, declaration)
	if !report.Ready {
		t.Fatalf("report = %+v", report)
	}
	for _, check := range report.Checks {
		if check.Status != ReproPass || len(check.Evidence) == 0 {
			t.Fatalf("check = %+v", check)
		}
	}
}

func TestReproducibilityOptOutsAreExplicitSkips(t *testing.T) {
	reasons := map[string]string{
		"seed":             "exhaustive enumeration",
		"environment":      "no executable code",
		"dataset":          "no dataset",
		"regeneration":     "design-only suite",
		"protocol":         "design-only suite",
		"artifact_hygiene": "no artifacts",
	}
	report := CheckReproducibility(t.TempDir(), Declaration{Name: "design", ReproducibilityOptOut: reasons})
	if !report.Ready || len(report.Checks) != len(reasons) {
		t.Fatalf("report = %+v", report)
	}
	for _, check := range report.Checks {
		if check.Status != ReproSkip || len(check.Evidence) != 1 || !strings.Contains(check.Evidence[0], "declared not applicable") {
			t.Fatalf("check = %+v", check)
		}
	}
}

func TestReproducibilityArtifactScanNamesFindingsWithoutValues(t *testing.T) {
	root := t.TempDir()
	secret := "AKIA" + "1234567890ABCDEF" // assembled so the repository secret gate does not flag its own detector fixture
	if err := os.WriteFile(filepath.Join(root, "results.txt"), []byte("token="+secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report := CheckReproducibility(root, Declaration{
		Name: "leak", Results: []string{"results.txt"},
		ReproducibilityOptOut: map[string]string{
			"seed": "fixture", "environment": "fixture", "dataset": "fixture", "regeneration": "fixture", "protocol": "fixture",
		},
	})
	check := reproStatus(report, "artifact_hygiene")
	joined := strings.Join(check.Evidence, " ")
	if check.Status != ReproFail || !strings.Contains(joined, "credential/aws-access-key") || strings.Contains(joined, secret) {
		t.Fatalf("check = %+v", check)
	}
}

func TestCheckManifestReproducibilitySortsReports(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "commandem.toml")
	content := `[[experiment]]
name = "zeta"
[experiment.reproducibility_opt_out]
seed = "design"
environment = "design"
dataset = "design"
regeneration = "design"
protocol = "design"
artifact_hygiene = "design"
[[experiment]]
name = "alpha"
[experiment.reproducibility_opt_out]
seed = "design"
environment = "design"
dataset = "design"
regeneration = "design"
protocol = "design"
artifact_hygiene = "design"
`
	if err := os.WriteFile(manifest, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	reports, err := CheckManifestReproducibility(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 2 || reports[0].Experiment != "alpha" || reports[1].Experiment != "zeta" {
		t.Fatalf("reports = %+v", reports)
	}
}
