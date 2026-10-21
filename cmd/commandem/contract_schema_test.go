package main

// TestRealHandlerOutputValidatesAgainstContractSchema is Deliverable 2's
// "a Go test that the real handlers' output validates against the
// schema" acceptance item (docs/design-api-contract.md, "Deliverable 2:
// the first slice"). It drives the ACTUAL handleStatus/handleInbox HTTP
// handlers through httptest (reusing newTestWebServer/webReq from
// web_test.go, the existing harness), not a fixture file, so it proves
// what the SERVER emits today conforms to the generated schema -- a
// fixture only proves a hand-written JSON blob is schema-shaped.

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
)

// validateAgainstContractSchema implements the SAME restricted JSON
// Schema subset internal/contract/schema_test.go's validator does
// (type/properties/required/items; an unset additionalProperties is
// always allowed). It is reimplemented here, a third time in the repo
// (internal/agentdef, internal/contract, and now this package), rather
// than exported from internal/contract because the acceptance bar only
// asks for "a Go test that the real handlers' output validates against
// the schema," not a reusable validation library. This third copy IS the
// case docs/design-api-contract.md section 1 names as the trigger for
// extracting a shared internal/jsonschema -- recorded as a real,
// now-doubly-fired trigger rather than a hypothetical one, still
// deferred for this slice to avoid a cross-cutting refactor while other
// parallel units are actively editing internal/agentdef (see this unit's
// commit body and final report for the conflict-risk note).
func validateAgainstContractSchema(instance any, schemaBytes []byte) error {
	var schema map[string]any
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		return fmt.Errorf("generated schema is not valid JSON: %w", err)
	}
	return validateContractNode(instance, schema, "$")
}

func validateContractNode(instance any, schema map[string]any, path string) error {
	if err := checkContractTypeUnion(instance, schema["type"], path); err != nil {
		return err
	}
	switch v := instance.(type) {
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		if requiredRaw, ok := schema["required"].([]any); ok {
			for _, r := range requiredRaw {
				name, _ := r.(string)
				if _, present := v[name]; !present {
					return fmt.Errorf("%s: missing required field %q", path, name)
				}
			}
		}
		for key, value := range v {
			subRaw, ok := props[key]
			if !ok {
				continue // additionalProperties unset: unknown keys are allowed
			}
			sub, ok := subRaw.(map[string]any)
			if !ok {
				continue
			}
			if err := validateContractNode(value, sub, path+"."+key); err != nil {
				return err
			}
		}
	case []any:
		itemsRaw, ok := schema["items"].(map[string]any)
		if !ok {
			return nil
		}
		for i, el := range v {
			if err := validateContractNode(el, itemsRaw, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkContractTypeUnion handles both this generator's plain single-string
// "type" AND the array form internal/contract's makeNullable (schema.go)
// emits for a no-omitempty pointer/slice/map field, e.g.
// {"type": ["array", "null"]} for project.Project's CheckResults. See
// internal/contract/schema_test.go's identical checkSchemaTypeUnion for
// the full rationale (this is the third copy of the minimal validator in
// the repo -- internal/agentdef, internal/contract, and this package --
// the deliberately-deferred extraction docs/design-api-contract.md
// section 1 already names).
func checkContractTypeUnion(instance any, typeVal any, path string) error {
	switch t := typeVal.(type) {
	case string:
		return checkContractType(instance, t, path)
	case []any:
		if instance == nil {
			for _, v := range t {
				if v == "null" {
					return nil
				}
			}
			return fmt.Errorf("%s: want one of %v, got null", path, t)
		}
		var lastErr error
		for _, v := range t {
			name, _ := v.(string)
			if name == "null" {
				continue
			}
			if err := checkContractType(instance, name, path); err == nil {
				return nil
			} else {
				lastErr = err
			}
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("%s: no matching type among %v", path, t)
		}
		return lastErr
	default:
		return nil
	}
}

func checkContractType(instance any, want, path string) error {
	switch want {
	case "object":
		if _, ok := instance.(map[string]any); !ok {
			return fmt.Errorf("%s: want object, got %T", path, instance)
		}
	case "array":
		if _, ok := instance.([]any); !ok {
			return fmt.Errorf("%s: want array, got %T", path, instance)
		}
	case "string":
		if _, ok := instance.(string); !ok {
			return fmt.Errorf("%s: want string, got %T", path, instance)
		}
	case "boolean":
		if _, ok := instance.(bool); !ok {
			return fmt.Errorf("%s: want boolean, got %T", path, instance)
		}
	case "integer":
		n, ok := instance.(float64)
		if !ok {
			return fmt.Errorf("%s: want integer, got %T", path, instance)
		}
		if n != math.Trunc(n) {
			return fmt.Errorf("%s: want integer, got non-integral %v", path, n)
		}
	case "number":
		if _, ok := instance.(float64); !ok {
			return fmt.Errorf("%s: want number, got %T", path, instance)
		}
	}
	return nil
}

func TestRealHandlerOutputValidatesAgainstContractSchema(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	// /api/status errors (no synthesizable empty-registry response) with
	// zero registered projects -- registry.Register needs no git repo (a
	// Git-less project is itself the realistic "missing optionals" shape
	// contract/fixtures/status/missing_optionals.json exercises), just an
	// existing directory and a name, mirroring the registration pattern
	// web_test.go's other handler tests already use.
	repo := filepath.Join(home, "fixture-project")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "fixture-project", WorkingDir: repo}); err != nil {
		t.Fatalf("register: %v", err)
	}

	s := newTestWebServer(t)

	schemas := map[string][]byte{}
	for _, spec := range contract.Payloads() {
		data, err := contract.GenerateSchema(spec)
		if err != nil {
			t.Fatal(err)
		}
		schemas[spec.ID] = data
	}

	cases := []struct {
		payload string
		path    string
	}{
		{"status", "/api/status"},
		{"inbox", "/api/inbox"},
		{"project_diff", "/api/project/diff?name=fixture-project"},
	}

	for _, c := range cases {
		c := c
		t.Run(c.payload, func(t *testing.T) {
			w := webReq(t, s, http.MethodGet, c.path, "test-web-token", "")
			if w.Code != http.StatusOK {
				t.Fatalf("%s = %d, want 200: %s", c.path, w.Code, w.Body.String())
			}
			var instance any
			if err := json.Unmarshal(w.Body.Bytes(), &instance); err != nil {
				t.Fatalf("%s: handler output is not valid JSON: %v", c.path, err)
			}
			schemaBytes, ok := schemas[c.payload]
			if !ok {
				t.Fatalf("no generated schema registered for payload %q", c.payload)
			}
			if err := validateAgainstContractSchema(instance, schemaBytes); err != nil {
				t.Fatalf("live %s output failed its generated schema: %v\nbody: %s", c.path, err, w.Body.String())
			}
		})
	}
}
