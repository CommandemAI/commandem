package polaris

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/checks"
	"github.com/example-org/private-repo/internal/registry"
)

// TestAssemble_IntegratesRegistryAndCheckStore exercises the real
// primary read path end-to-end: a fixture registry + a fixture check
// store flow through assemble into the merged project view. This is
// the integration test that would have caught the phase-11e
// stale-check regression (a passing-but-old check must stay quiet,
// not synthesize a failure).
func TestAssemble_IntegratesRegistryAndCheckStore(t *testing.T) {
	dir := t.TempDir()

	regDir := filepath.Join(dir, "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(regDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("alpha.toml", `name = "Alpha"
working_dir = "/tmp/alpha"
check_command = "true"
check_interval_minutes = 15
`)
	write("bravo.toml", `name = "Bravo"
working_dir = "/tmp/bravo"
check_command = "false"
check_interval_minutes = 15
`)

	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if len(configs) != 2 {
		t.Fatalf("expected 2 configs, got %d", len(configs))
	}

	storePath := filepath.Join(dir, "check_state.json")
	store, err := checks.LoadStoreAt(storePath)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}
	// Alpha: passing check recorded a while ago (stale by wall clock).
	// Must remain a non-error, CheckOK=true project — the regression.
	if err := store.Set("Alpha", &checks.Report{
		ProjectName: "Alpha",
		Results:     []checks.Result{{Name: "build", OK: true}},
		ExitCode:    0,
		StartedAt:   time.Now().Add(-72 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	// Bravo: a genuinely failing check.
	if err := store.Set("Bravo", &checks.Report{
		ProjectName: "Bravo",
		Results:     []checks.Result{{Name: "build", OK: false}},
		ExitCode:    1,
		StartedAt:   time.Now().Add(-10 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	projects := assemble(context.Background(), configs, store)
	if len(projects) != 2 {
		t.Fatalf("assemble returned %d projects, want 2", len(projects))
	}

	byName := map[string]int{}
	for i, p := range projects {
		byName[p.Name] = i
	}

	alpha := projects[byName["Alpha"]]
	if alpha.Error != "" {
		t.Errorf("Alpha.Error = %q, want empty (stale must not synthesize error)", alpha.Error)
	}
	if alpha.CheckOK == nil || !*alpha.CheckOK {
		t.Errorf("Alpha.CheckOK = %v, want true (passing check, even if old)", alpha.CheckOK)
	}

	bravo := projects[byName["Bravo"]]
	if bravo.CheckOK == nil || *bravo.CheckOK {
		t.Errorf("Bravo.CheckOK = %v, want false (failing check)", bravo.CheckOK)
	}
	if len(bravo.CheckResults) != 1 || bravo.CheckResults[0].OK {
		t.Errorf("Bravo.CheckResults unexpected: %+v", bravo.CheckResults)
	}
}

// TestAssemble_NoStoreYet: registry has projects but no check has run.
// Projects should enumerate with CheckOK nil (renders "(no check yet)"),
// not error.
func TestAssemble_NoStoreYet(t *testing.T) {
	dir := t.TempDir()
	regDir := filepath.Join(dir, "projects")
	if err := os.MkdirAll(regDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(regDir, "solo.toml"),
		[]byte("name = \"Solo\"\nworking_dir = \"/tmp/solo\"\ncheck_command = \"true\"\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.LoadFrom(regDir)
	if err != nil {
		t.Fatal(err)
	}

	projects := assemble(context.Background(), configs, nil)
	if len(projects) != 1 {
		t.Fatalf("want 1 project, got %d", len(projects))
	}
	if projects[0].CheckOK != nil {
		t.Errorf("CheckOK = %v, want nil (no check has run)", projects[0].CheckOK)
	}
	if projects[0].Error != "" {
		t.Errorf("Error = %q, want empty", projects[0].Error)
	}
}
