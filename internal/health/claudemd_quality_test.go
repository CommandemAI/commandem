package health

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// ---- checkCLAUDEMDQuality -----------------------------------------------
//
// The rubric logic itself (internal/claudemdaudit) has its own fixture
// corpus; these tests cover the thin health-check wiring: which file gets
// read, how the grade maps to pass/fail, that it is never Fixable (content
// judgment needs a human, like roadmap_current), and the skip case.

func TestCheckCLAUDEMDQuality_NoFile(t *testing.T) {
	dir := t.TempDir()
	r := checkCLAUDEMDQuality(dir)
	if r.Status != StatusSkip {
		t.Errorf("status = %s, want skip", r.Status)
	}
	if r.Message != "no CLAUDE.md/AGENTS.md" {
		t.Errorf("message = %q", r.Message)
	}
}

func TestCheckCLAUDEMDQuality_EmptyFile_FailsWithGradeF(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("# TODO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := checkCLAUDEMDQuality(dir)
	if r.Status != StatusFail {
		t.Errorf("status = %s, want fail", r.Status)
	}
	if !strings.Contains(r.Message, "grade F") {
		t.Errorf("message = %q, want it to name grade F", r.Message)
	}
	if r.Fixable {
		t.Error("claudemd_quality must never be Fixable: content judgment needs a human")
	}
}

func TestCheckCLAUDEMDQuality_RichDoc_Passes(t *testing.T) {
	dir := t.TempDir()
	for rel, content := range map[string]string{
		"go.mod":               "module example\n",
		"cmd/app/main.go":      "package main\n",
		"docs/ARCHITECTURE.md": "# Architecture\n",
	} {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	doc := "# Example\n\n## Build and test\n\n" +
		"Build with `go build ./...` and test with `go test ./...`.\n\n" +
		"## Architecture\n\nSee `docs/ARCHITECTURE.md`; entry point at `cmd/app/main.go`.\n\n" +
		"## Conventions\n\nConventional Commits; `gofmt` and `go vet` run in CI.\n"
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	r := checkCLAUDEMDQuality(dir)
	if r.Status != StatusPass {
		t.Errorf("status = %s (%s), want pass", r.Status, r.Message)
	}
	if !strings.Contains(r.Message, "CLAUDE.md: grade") {
		t.Errorf("message = %q, want it to name the audited file + grade", r.Message)
	}
}

// Registered in the full check list, and never auto-fixable even when
// --apply is in play (the cmd layer's Fixable gate already enforces this,
// but pin it here too since it's the behavioral contract the acceptance
// criteria depend on).
func TestRunProjectChecks_IncludesCLAUDEMDQuality(t *testing.T) {
	// RunProjectChecks includes policy_readable, which reads the owner's
	// policy.toml; isolate it so this test never touches the real one.
	policyFixture(t, "", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("# TODO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hp := RunProjectChecks(registry.ProjectConfig{Name: "fixture", WorkingDir: dir})
	var found bool
	for _, c := range hp.Checks {
		if c.Name == "claudemd_quality" {
			found = true
			if c.Fixable {
				t.Error("claudemd_quality must never be Fixable")
			}
		}
	}
	if !found {
		t.Error("expected claudemd_quality in RunProjectChecks' check list")
	}
}
