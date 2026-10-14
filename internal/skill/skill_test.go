package skill

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadBuiltinParsesNameAndDescription(t *testing.T) {
	skills, err := LoadBuiltin()
	if err != nil {
		t.Fatalf("LoadBuiltin: %v", err)
	}
	if len(skills) < 3 {
		t.Fatalf("want >=3 builtin skills, got %d", len(skills))
	}
	var fleet *Skill
	for i := range skills {
		if skills[i].Name == "commandem-fleet" {
			fleet = &skills[i]
		}
		if skills[i].Description == "" {
			t.Errorf("skill %q has no description (frontmatter parse failed)", skills[i].Name)
		}
	}
	if fleet == nil {
		t.Fatal("commandem-fleet builtin not found")
	}
	if len(fleet.Description) < 20 {
		t.Errorf("folded description not assembled: %q", fleet.Description)
	}
}

func TestValidName(t *testing.T) {
	valid := []string{"deploy-checklist", "a", "a1", "my-skill-2"}
	invalid := []string{"", "-leading-dash", "Has-Capital", "has space", "has_underscore", "../etc"}
	for _, n := range valid {
		if !ValidName(n) {
			t.Errorf("ValidName(%q) = false, want true", n)
		}
	}
	for _, n := range invalid {
		if ValidName(n) {
			t.Errorf("ValidName(%q) = true, want false", n)
		}
	}
}

func TestIsBuiltin(t *testing.T) {
	if !IsBuiltin("causal-debugging") {
		t.Error("causal-debugging should be a builtin")
	}
	if IsBuiltin("does-not-exist") || IsBuiltin("../etc") || IsBuiltin("Bad Name") {
		t.Error("non-builtin / unsafe names must be rejected")
	}
}

func TestMaterializeWritesPackage(t *testing.T) {
	dir := t.TempDir()
	pkg, err := Materialize("swiftui-render-doctrine", dir)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	md := filepath.Join(pkg, "SKILL.md")
	b, err := os.ReadFile(md)
	if err != nil {
		t.Fatalf("SKILL.md not written: %v", err)
	}
	if len(b) < 100 {
		t.Errorf("SKILL.md suspiciously small (%d bytes)", len(b))
	}
	if _, err := Materialize("nope", dir); err == nil {
		t.Error("Materialize of a non-builtin should error")
	}
}
