package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBudgetTokensWeekManifestRoundTripPreservesRoadmap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commandem.toml")
	original := "name = \"alpha\"\nworking_dir = \".\"\n# keep this\n\n[[mission]]\ntitle = \"Keep me\"\nstatus = \"now\"\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	fields, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	fields.BudgetTokensWeek = 1_500_000
	if err := WriteManifestFields(dir, fields); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	text := string(raw)
	if !strings.Contains(text, "budget_tokens_week = 1500000") || !strings.Contains(text, "# keep this") || !strings.Contains(text, "[[mission]]") {
		t.Fatalf("unexpected manifest:\n%s", text)
	}
	got, err := ReadManifestFields(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.BudgetTokensWeek != 1_500_000 {
		t.Fatalf("budget = %d", got.BudgetTokensWeek)
	}
}

func TestBudgetTokensWeekRejectsNegative(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commandem.toml")
	if err := os.WriteFile(path, []byte("name = \"alpha\"\nworking_dir = \".\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fields, _ := ReadManifestFields(dir)
	fields.BudgetTokensWeek = -1
	if err := WriteManifestFields(dir, fields); err == nil {
		t.Fatal("negative budget accepted")
	}
}
