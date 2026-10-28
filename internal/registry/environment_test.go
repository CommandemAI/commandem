package registry

import (
	"os"
	"path/filepath"
	"testing"
)

// writeAndLoadManifest is a small test helper: write a commandem.toml into
// dir and return it loaded + validated via LoadManifest.
func writeAndLoadManifest(t *testing.T, dir, toml string) (ProjectConfig, error) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadManifest(dir)
}

// TestLoadManifest_NoEnvironments_Unchanged pins the back-compat invariant:
// a project declaring no [[environment]] blocks loads with an empty
// Environments slice and its legacy fields untouched. This is the
// regression test DESIGN.md's Phase A1 calls for, written FIRST.
func TestLoadManifest_NoEnvironments_Unchanged(t *testing.T) {
	dir := t.TempDir()
	cfg, err := writeAndLoadManifest(t, dir, "name = \"Legacy\"\ncheck_command = \"true\"\ndeploy_command = \"echo ship\"\nhealth_url = \"https://example.com\"\n")
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if len(cfg.Environments) != 0 {
		t.Errorf("Environments = %#v, want empty for a legacy manifest", cfg.Environments)
	}
	if cfg.DeployCommand != "echo ship" {
		t.Errorf("DeployCommand = %q, want %q (legacy field must survive LoadManifest)", cfg.DeployCommand, "echo ship")
	}
	if cfg.HealthURL != "https://example.com" {
		t.Errorf("HealthURL = %q, want unchanged", cfg.HealthURL)
	}
}

// TestLoadManifest_Environments parses a project declaring two named
// environments, including the new optional fields.
func TestLoadManifest_Environments(t *testing.T) {
	dir := t.TempDir()
	toml := `name = "MultiEnv"

[[environment]]
name = "staging"
deploy_command = "./deploy-staging.sh"
url = "https://staging.example.com"

  [[environment.check]]
  url = "https://staging.example.com/health"
  expect_status = 200

[[environment]]
name = "production"
deploy_command = "./deploy-prod.sh"
rollback_command = "./rollback-prod.sh"
rollback_copy_files = [".env.production", "secrets.json"]
promote_window = "48h"
url = "https://example.com"
`
	cfg, err := writeAndLoadManifest(t, dir, toml)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if len(cfg.Environments) != 2 {
		t.Fatalf("Environments = %d, want 2", len(cfg.Environments))
	}
	staging, prod := cfg.Environments[0], cfg.Environments[1]
	if staging.Name != "staging" || staging.DeployCommand != "./deploy-staging.sh" {
		t.Errorf("staging = %#v", staging)
	}
	if len(staging.Checks) != 1 || staging.Checks[0].URL != "https://staging.example.com/health" {
		t.Errorf("staging.Checks = %#v", staging.Checks)
	}
	if prod.Name != "production" || prod.RollbackCommand != "./rollback-prod.sh" {
		t.Errorf("production = %#v", prod)
	}
	if len(prod.RollbackCopyFiles) != 2 || prod.RollbackCopyFiles[0] != ".env.production" {
		t.Errorf("production.RollbackCopyFiles = %#v", prod.RollbackCopyFiles)
	}
	if prod.PromoteWindow != "48h" {
		t.Errorf("production.PromoteWindow = %q, want 48h", prod.PromoteWindow)
	}
	if prod.URL != "https://example.com" {
		t.Errorf("production.URL = %q", prod.URL)
	}
}

// TestValidate_DeployCommandAndEnvironments_Mutex pins the ambiguity
// refusal: a project may not declare both the legacy top-level
// deploy_command AND any [[environment]] block.
func TestValidate_DeployCommandAndEnvironments_Mutex(t *testing.T) {
	dir := t.TempDir()
	toml := `name = "Ambiguous"
deploy_command = "echo legacy"

[[environment]]
name = "staging"
deploy_command = "./deploy-staging.sh"
`
	if _, err := writeAndLoadManifest(t, dir, toml); err == nil {
		t.Error("expected a validation error for both deploy_command and [[environment]]")
	}
}

// TestValidate_EnvironmentNames pins the environment `name` validation
// rules: required, unique case-insensitively, and never containing "->"
// (reserved for `deploy --promote A->B`).
func TestValidate_EnvironmentNames(t *testing.T) {
	cases := []struct {
		name string
		envs []Environment
		ok   bool
	}{
		{"valid", []Environment{{Name: "staging"}, {Name: "production"}}, true},
		{"empty name", []Environment{{Name: ""}}, false},
		{"duplicate case-insensitive", []Environment{{Name: "Staging"}, {Name: "staging"}}, false},
		{"arrow reserved", []Environment{{Name: "a->b"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := ProjectConfig{Name: "P", WorkingDir: "/tmp", Environments: tc.envs}
			err := Validate(cfg)
			if tc.ok && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if !tc.ok && err == nil {
				t.Error("expected a validation error, got nil")
			}
		})
	}
}

// TestRegisterRoundTrips_Environments pins Register()'s half of the
// round-trip: without this, [[environment]] blocks are silently dropped
// from the registry's materialized copy every time `commandem add` re-syncs
// (the same missing-field class as deploy_command's pre-existing bug, fixed
// alongside this change).
func TestRegisterRoundTrips_Environments(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	cfg := ProjectConfig{
		Name:       "RoundTrip",
		WorkingDir: dir,
		Environments: []Environment{
			{Name: "staging", DeployCommand: "echo staging"},
			{Name: "production", DeployCommand: "echo prod", RollbackCommand: "echo rollback",
				RollbackCopyFiles: []string{".env"}, PromoteWindow: "12h"},
		},
	}
	if _, err := Register(cfg); err != nil {
		t.Fatalf("Register: %v", err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("Load() returned %d projects, want 1", len(loaded))
	}
	got := loaded[0]
	if len(got.Environments) != 2 {
		t.Fatalf("round-tripped Environments = %d, want 2: %#v", len(got.Environments), got.Environments)
	}
	if got.Environments[1].RollbackCommand != "echo rollback" || got.Environments[1].PromoteWindow != "12h" {
		t.Errorf("round-tripped production environment = %#v", got.Environments[1])
	}
}

// TestLoadManifest_DeployCommandSurvivesAdd is the RED-first regression test
// for the pre-existing bug found while building environments: LoadManifest's
// ProjectConfig literal never copied tp.DeployCommand, so `commandem add`
// silently wiped deploy_command from the registry's materialized copy on
// every re-sync (reproduced manually against the unmodified binary, 2026-10-28).
// Environments would have shipped with the identical bug if LoadManifest's
// construction weren't fixed in the same change.
func TestLoadManifest_DeployCommandSurvivesAdd(t *testing.T) {
	dir := t.TempDir()
	cfg, err := writeAndLoadManifest(t, dir, "name = \"D\"\ndeploy_command = \"echo shipped\"\n")
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if cfg.DeployCommand != "echo shipped" {
		t.Errorf("DeployCommand = %q, want %q", cfg.DeployCommand, "echo shipped")
	}
}
