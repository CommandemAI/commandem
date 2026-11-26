package agentdef

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/asknote"
)

func TestDelegationOverLongRefusedNamingField(t *testing.T) {
	def := New("Delegation probe")
	def.Delegation = &asknote.AskNote{When: strings.Repeat("w", asknote.MaxWhenChars+1)}
	err := Validate(def)
	if err == nil || !strings.Contains(err.Error(), "delegation: when exceeds") {
		t.Fatalf("err = %v", err)
	}
	def.Delegation = &asknote.AskNote{When: "ok", NeverAsk: []string{strings.Repeat("n", asknote.MaxItemChars+1)}}
	if err := Validate(def); err == nil || !strings.Contains(err.Error(), "delegation: never_ask[0]") {
		t.Fatalf("err = %v", err)
	}
	def.Delegation = &asknote.AskNote{}
	if err := Validate(def); err == nil || !strings.Contains(err.Error(), "delegation: when is required") {
		t.Fatalf("err = %v", err)
	}
}

func TestDelegationRoundTripsAllEncodings(t *testing.T) {
	def := New("Delegation rt")
	def.Delegation = &asknote.AskNote{When: "audits", AskFor: []string{"second opinions"}, NeverAsk: []string{"write code"}}
	if err := Validate(def); err != nil {
		t.Fatal(err)
	}
	for _, f := range []Format{FormatTOML, FormatYAML, FormatJSON} {
		data, err := Encode(def, f)
		if err != nil {
			t.Fatalf("%s encode: %v", f, err)
		}
		back, err := Decode(data, f)
		if err != nil {
			t.Fatalf("%s decode: %v", f, err)
		}
		d := back.Delegation
		if d == nil || d.When != "audits" || len(d.AskFor) != 1 || d.NeverAsk[0] != "write code" {
			t.Errorf("%s round trip = %+v", f, d)
		}
	}
}

func TestDefinitionWithoutDelegationEncodesIdentically(t *testing.T) {
	for _, f := range []Format{FormatTOML, FormatYAML, FormatJSON} {
		data, _ := Encode(New("Plain"), f)
		if strings.Contains(string(data), "delegation") {
			t.Errorf("%s encoding mentions delegation:\n%s", f, data)
		}
	}
}

func TestDelegationSchemaCarriesCaps(t *testing.T) {
	data, err := GenerateSchema()
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, want := range []string{`"delegation"`, `"maxItems": 5`, `"maxLength": 200`, `"maxLength": 120`} {
		if !strings.Contains(s, want) {
			t.Errorf("schema lacks %s", want)
		}
	}
}
