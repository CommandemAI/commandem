package support

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInspectionPathHonorsOverridesWithoutCreatingState(t *testing.T) {
	root := t.TempDir()
	for _, override := range []string{"COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Run(override, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", "")
			t.Setenv("POLARIS_HOME", "")
			base := filepath.Join(root, override)
			t.Setenv(override, base)
			if got := InspectionPath("collaboration-operations.json"); got != filepath.Join(base, "collaboration-operations.json") {
				t.Fatal("inspection ignored support override", got)
			}
			if _, err := os.Stat(base); !os.IsNotExist(err) {
				t.Fatal("inspection created support directory", err)
			}
		})
	}
}

func TestInspectionPathPreservesLegacyDirectory(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("legacy support migration is macOS-only")
	}
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	base := filepath.Join(home, "Library", "Application Support")
	legacy := filepath.Join(base, "polaris")
	current := filepath.Join(base, "commandem")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(legacy, "collaboration-operations.json")
	if err := os.WriteFile(path, []byte("legacy bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := InspectionPath("collaboration-operations.json"); got != path {
		t.Fatal("inspection did not read legacy state in place", got)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "legacy bytes" {
		t.Fatal("inspection moved legacy state", err)
	}
	if _, err := os.Stat(current); !os.IsNotExist(err) {
		t.Fatal("inspection created current directory", err)
	}
	// Negative control: current support always takes precedence over legacy.
	if err := os.Mkdir(current, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := InspectionPath("collaboration-operations.json"); got != filepath.Join(current, "collaboration-operations.json") {
		t.Fatal("current state did not take precedence", got)
	}
}
