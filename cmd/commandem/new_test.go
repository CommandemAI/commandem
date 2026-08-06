package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewBareCreatesExpectedFiles(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "testproj")

	code, _ := execVerb(t, "new", "--template=bare", projDir)
	if code != 0 {
		t.Fatalf("cmdNew returned %d, want 0", code)
	}

	// commandem.toml must exist and contain the project name.
	tomlData, err := os.ReadFile(filepath.Join(projDir, "commandem.toml"))
	if err != nil {
		t.Fatalf("commandem.toml not created: %v", err)
	}
	if !strings.Contains(string(tomlData), `name = "testproj"`) {
		t.Errorf("commandem.toml missing project name; got:\n%s", tomlData)
	}

	// .gitignore must exist.
	if _, err := os.Stat(filepath.Join(projDir, ".gitignore")); err != nil {
		t.Errorf(".gitignore not created: %v", err)
	}

	// .git/ must exist (git init ran).
	if _, err := os.Stat(filepath.Join(projDir, ".git")); err != nil {
		t.Errorf(".git not created (git init failed?): %v", err)
	}

	// CLAUDE.md must exist.
	if _, err := os.Stat(filepath.Join(projDir, "CLAUDE.md")); err != nil {
		t.Errorf("CLAUDE.md not created: %v", err)
	}
}

func TestNewGoTemplateHasGoPatterns(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "goproj")

	code, _ := execVerb(t, "new", "--template=go", projDir)
	if code != 0 {
		t.Fatalf("cmdNew returned %d, want 0", code)
	}

	gi, err := os.ReadFile(filepath.Join(projDir, ".gitignore"))
	if err != nil {
		t.Fatalf(".gitignore not created: %v", err)
	}
	if !strings.Contains(string(gi), "vendor/") {
		t.Errorf(".gitignore missing Go patterns; got:\n%s", gi)
	}

	// go.mod must exist.
	if _, err := os.Stat(filepath.Join(projDir, "go.mod")); err != nil {
		t.Errorf("go.mod not created: %v", err)
	}

	// .pre-commit-config.yaml must exist with gofmt.
	pc, err := os.ReadFile(filepath.Join(projDir, ".pre-commit-config.yaml"))
	if err != nil {
		t.Fatalf(".pre-commit-config.yaml not created: %v", err)
	}
	if !strings.Contains(string(pc), "gofmt") {
		t.Errorf(".pre-commit-config.yaml missing gofmt hook")
	}
}

func TestNewListIncludesAllTemplates(t *testing.T) {
	// Just verify the list is complete and matches templateNames.
	expected := map[string]bool{
		"bare": true, "go": true, "python": true,
		"node": true, "swift": true, "rust": true,
	}
	// Every template must actually SCAFFOLD something -- a name in the list
	// with no builder produces an empty directory, which is the failure the
	// guided wizard was just fixed for.
	for _, n := range templateNames {
		if n == "bare" {
			continue // bare is deliberately minimal
		}
		if templates[n] == nil {
			t.Errorf("template %q has no scaffold function", n)
		}
	}
	for _, n := range templateNames {
		if !expected[n] {
			t.Errorf("unexpected template in templateNames: %s", n)
		}
		delete(expected, n)
	}
	for n := range expected {
		t.Errorf("missing template in templateNames: %s", n)
	}
	// Also verify each has an entry in the templates map.
	for _, n := range templateNames {
		if _, ok := templates[n]; !ok {
			t.Errorf("template %q in templateNames but not in templates map", n)
		}
	}
}

func TestNewExistingDirWithForce(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "existing")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	code, _ := execVerb(t, "new", "--force", "--template=bare", projDir)
	if code != 0 {
		t.Fatalf("cmdNew --force returned %d, want 0", code)
	}

	if _, err := os.Stat(filepath.Join(projDir, "commandem.toml")); err != nil {
		t.Errorf("commandem.toml not created with --force: %v", err)
	}
}

func TestNewExistingDirWithoutForceErrors(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "existing")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	code, _ := execVerb(t, "new", "--template=bare", projDir)
	if code != 1 {
		t.Fatalf("cmdNew without --force returned %d, want 1", code)
	}
}
