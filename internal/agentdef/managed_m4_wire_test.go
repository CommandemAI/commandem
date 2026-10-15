package agentdef

import (
	"reflect"
	"strings"
	"testing"
)

// These controls use only the current public import/export/origination APIs.
// The rejection strings transcribed in data-managed-sample.md section 2.3
// require configs[].name == type and a concrete, bare advisor.model string.
// The new criteria explicitly allow role-only origination to refuse locally.
func m4WireDefinition() Definition {
	def := New("M4 wire control")
	def.Model = Model{ID: "claude-opus-5-5", Effort: "low"}
	return def
}

func TestManagedM4WireToolConfigNames(t *testing.T) {
	def := m4WireDefinition()
	def.Tools.Allow = []string{"read", "web_fetch", "web_search"}
	object, err := OriginateManaged(def)
	if err != nil {
		t.Fatalf("declared capabilities never reached wire assertion: %v", err)
	}
	tools, ok := object["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools: want one toolset, got %#v", object["tools"])
	}
	toolset, ok := tools[0].(map[string]any)
	if !ok {
		t.Fatalf("toolset must be an object, got %#v", tools[0])
	}
	configs, ok := toolset["configs"].([]any)
	want := map[string]bool{
		"bash": false, "read": true, "write": false, "edit": false,
		"glob": false, "grep": false, "web_fetch": true, "web_search": true,
	}
	if !ok || len(configs) != len(want) {
		t.Fatalf("configs must declare each known capability, got %#v", toolset["configs"])
	}
	seen := map[string]bool{}
	for i, value := range configs {
		config, ok := value.(map[string]any)
		if !ok {
			t.Errorf("configs[%d] must be an object, got %#v", i, value)
			continue
		}
		kind, ok := config["type"].(string)
		allowed, known := want[kind]
		if !ok || !known || seen[kind] {
			t.Errorf("configs[%d] must name one distinct known type, got %#v", i, config)
			continue
		}
		seen[kind] = true
		if name, ok := config["name"].(string); !ok || name != kind {
			t.Errorf("configs[%d].name: got %#v; API requires the type %q", i, config["name"], kind)
		}
		if enabled, ok := config["enabled"].(bool); !ok || enabled != allowed {
			t.Errorf("configs[%d].enabled: got %#v, want %t", i, config["enabled"], allowed)
		}
	}
}

func TestManagedM4WireEnabledAdvisorRequiresConcreteModel(t *testing.T) {
	for _, tc := range []struct {
		name, role, model string
	}{
		{name: "role-only-super", role: "super"},
		{name: "missing-role-and-model"},
		{name: "whitespace-is-not-a-model", role: "super", model: " \t "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			def := m4WireDefinition()
			def.Multiagent = &Multiagent{Advisor: &Advisor{Enabled: true, Role: tc.role, Model: tc.model}}
			if err := Validate(def); err != nil {
				t.Fatalf("fixture never reached origination boundary: %v", err)
			}
			object, err := OriginateManaged(def)
			if err == nil {
				t.Fatalf("enabled advisor with no concrete model must refuse before a request, got %#v", object)
			}
			if object != nil {
				t.Errorf("refusal returned a sendable request body: %#v", object)
			}
			if !strings.Contains(err.Error(), "multiagent.advisor.model") || !strings.Contains(err.Error(), "role") {
				t.Errorf("refusal must identify missing multiagent.advisor.model and role resolution, got %v", err)
			}
		})
	}
}

func TestManagedM4WireEnabledAdvisorUsesBareModelString(t *testing.T) {
	def := m4WireDefinition()
	def.Multiagent = &Multiagent{Advisor: &Advisor{Enabled: true, Role: "super", Model: "fixture-advisor-model"}}
	object, err := OriginateManaged(def)
	if err != nil {
		t.Fatalf("explicit advisor model must originate: %v", err)
	}
	block, ok := object["multiagent"].(map[string]any)
	if !ok {
		t.Fatalf("multiagent must be an object, got %#v", object["multiagent"])
	}
	advisor, ok := block["advisor"].(map[string]any)
	if !ok {
		t.Fatalf("advisor must be an object, got %#v", block["advisor"])
	}
	if model, ok := advisor["model"].(string); !ok || model != def.Multiagent.Advisor.Model {
		t.Fatalf("multiagent.advisor.model must be the bare explicit model string, got %#v", advisor["model"])
	}
	if advisor["type"] != "enabled" {
		t.Fatalf("advisor.type: got %#v, want enabled", advisor["type"])
	}
}

func TestManagedM4WireDisabledAndAbsentAdvisor(t *testing.T) {
	for _, tc := range []struct {
		name       string
		multiagent *Multiagent
	}{
		{name: "absent"},
		{name: "disabled-role-only", multiagent: &Multiagent{Advisor: &Advisor{Enabled: false, Role: "super"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			def := m4WireDefinition()
			def.Multiagent = tc.multiagent
			object, err := OriginateManaged(def)
			if err != nil {
				t.Fatalf("absent/disabled advisor needs no model resolution: %v", err)
			}
			if tc.multiagent == nil {
				if _, present := object["multiagent"]; present {
					t.Fatalf("absent multiagent was invented: %#v", object["multiagent"])
				}
				return
			}
			block, _ := object["multiagent"].(map[string]any)
			advisor, _ := block["advisor"].(map[string]any)
			if advisor["type"] != "disabled" {
				t.Fatalf("disabled advisor changed: %#v", advisor)
			}
			if _, present := advisor["model"]; present {
				t.Fatalf("disabled role-only advisor acquired a model: %#v", advisor)
			}
		})
	}
}

func TestManagedM4WireImportedAdvisorPassthrough(t *testing.T) {
	for _, fixture := range []string{
		`{"name":"Imported disabled","model":"claude-opus-5-5","future_root":{"retained":true},"multiagent":{"type":"multiagent_20261001","advisor":{"type":"disabled","future_advisor":[null,1]},"future_multiagent":false}}`,
		`{"name":"Imported absent model","model":"claude-opus-5-5","multiagent":{"type":"multiagent_20261001","advisor":{"type":"enabled","future_advisor":true}}}`,
		`{"name":"Imported object model","model":"claude-opus-5-5","multiagent":{"type":"multiagent_20261001","advisor":{"type":"enabled","model":{"id":"fixture-advisor-model","future_model":true},"future_advisor":[]}}}`,
	} {
		before, err := DecodeObject([]byte(fixture), FormatJSON)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(before["name"].(string), func(t *testing.T) {
			def, err := ImportManaged([]byte(fixture), FormatJSON)
			if err != nil {
				t.Fatalf("recorded/import-compatible fixture must import: %v", err)
			}
			retained := def.Managed.Raw
			out, err := ExportManaged(def, FormatJSON)
			if err != nil {
				t.Fatalf("unchanged imported advisor must remain exportable: %v", err)
			}
			after, err := DecodeObject(out, FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("origination repair rewrote imported fields: before=%#v after=%#v", before, after)
			}
			if def.Managed.Raw != retained {
				t.Fatal("export changed retained imported source")
			}
		})
	}
}
