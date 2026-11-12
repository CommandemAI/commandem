package agentdef

import (
	"strings"
	"testing"
)

const personaLoadoutDef = "schema = \"commandem.agent\"\nversion = 1\nname = \"Rev\"\nslug = \"rev\"\nsystem = \"s\"\n[persona]\nrole = \"reviewer\"\nloadout = \"Deep Research\"\n"

func TestPersonaLoadoutIsOptionalAndAdditive(t *testing.T) {
	def, err := Decode([]byte(personaLoadoutDef), FormatTOML)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(def); err != nil {
		t.Fatal(err)
	}
	if PersonaLoadoutOf(def) != "Deep Research" || PersonaRoleOf(def) != PersonaReviewer {
		t.Fatalf("got %q/%q", PersonaLoadoutOf(def), PersonaRoleOf(def))
	}
	without, err := Decode([]byte(strings.Replace(personaLoadoutDef, "loadout = \"Deep Research\"\n", "", 1)), FormatTOML)
	if err != nil || Validate(without) != nil || PersonaLoadoutOf(without) != "" {
		t.Fatalf("a definition without persona.loadout must stay valid and empty: %v", err)
	}
	if PersonaLoadoutOf(Definition{}) != "" {
		t.Fatal("no persona means no loadout")
	}
}

func TestPersonaLoadoutIsBounded(t *testing.T) {
	def, _ := Decode([]byte(personaLoadoutDef), FormatTOML)
	def.Persona.Loadout = strings.Repeat("x", MaxPersonaLoadoutChars+1)
	if Validate(def) == nil {
		t.Fatal("over-long loadout must be refused")
	}
	def.Persona.Loadout = "a\nb"
	if Validate(def) == nil {
		t.Fatal("multi-line loadout must be refused")
	}
}
