package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRolesManifestFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ManifestName)
	original := "name = \"RoleFixture\"\n# top-level guidance\n[custom]\nworker = \"untouched\"\n\n" + missionBlockStartPrefix + "\n[[phase]]\ntitle = \"Next\"\nstatus = \"next\"\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	fields, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	fields.Roles = map[string]string{"worker": "codex/model", "super": "claude/opus"}
	if err := WriteManifestFields(dir, fields); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadManifest(dir)
	if err != nil || cfg.Roles["worker"] != "codex/model" {
		t.Fatalf("manifest: %+v %v", cfg.Roles, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "# top-level guidance") || !strings.Contains(string(raw), "worker = \"untouched\"") || strings.Index(string(raw), "[roles]") > strings.Index(string(raw), missionBlockStartPrefix) {
		t.Fatalf("section placement: %s", raw)
	}
	fields.Roles = nil // Older structured editors must not erase role bindings.
	if err := WriteManifestFields(dir, fields); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(path)
	if err != nil || string(again) != string(raw) {
		t.Fatalf("nil roles changed manifest: %v", err)
	}
	fields.Roles = map[string]string{}
	if err := WriteManifestFields(dir, fields); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadManifest(dir)
	if err != nil || len(cfg.Roles) != 0 {
		t.Fatalf("clear roles: %+v %v", cfg.Roles, err)
	}
	// Registry TOML decoding carries the same table as manifest decoding.
	registryDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(registryDir, "fixture.toml"), []byte("name = \"RoleFixture\"\nworking_dir = \"/tmp/role-fixture\"\n[roles]\nworker = \"codex/model\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	configs, err := LoadFrom(registryDir)
	if err != nil || len(configs) != 1 || configs[0].Roles["worker"] != "codex/model" {
		t.Fatalf("registry roles: %+v %v", configs, err)
	}
}
