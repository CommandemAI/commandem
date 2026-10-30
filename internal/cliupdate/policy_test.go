package cliupdate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAutoUpdatePolicyDefaultAndOpposites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	got, err := ReadAutoUpdatePolicy(path)
	if err != nil || got.Enabled {
		t.Fatalf("missing policy not off: %+v %v", got, err)
	}
	for _, tc := range []struct {
		name, data       string
		enabled, invalid bool
	}{
		{"off", "cli_auto_update = false\n", false, false},
		{"all", "cli_auto_update = true\n", true, false},
		{"subset", "schema_version = 1\ncli_auto_update = true\ncli_auto_update_agents = \"codex,gemini\"\n", true, false},
		{"newer", "schema_version = 2\ncli_auto_update = true\n", false, true},
		{"wrong bool", "cli_auto_update = \"true\"\n", false, true},
		{"unknown target", "cli_auto_update = true\ncli_auto_update_agents = \"acp:any\"\n", false, true},
		{"duplicate", "cli_auto_update = false\ncli_auto_update = true\n", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadAutoUpdatePolicy(path)
			if (err != nil) != tc.invalid || got.Enabled != tc.enabled {
				t.Fatalf("policy=%+v error=%v", got, err)
			}
		})
	}
}

func TestAutoUpdatePolicyUnsafeInputDoesNotArm(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	path := filepath.Join(dir, "settings.toml")
	if err := os.WriteFile(real, []byte("cli_auto_update = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadAutoUpdatePolicy(path); err == nil || got.Enabled {
		t.Fatal("symlink armed auto-update")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("cli_auto_update = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadAutoUpdatePolicy(path); err == nil || got.Enabled {
		t.Fatal("world-writable policy armed auto-update")
	}
}
