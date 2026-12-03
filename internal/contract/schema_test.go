package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// schemaDir is the checked-in artifact TestContractSchemasInSync guards.
// internal/contract's package directory is the test binary's working
// directory, so ../../contract/schema is the repo-root contract/schema/
// directory (one level deeper than internal/agentdef's ../../schema,
// since this package also lives two directories under the repo root).
const schemaDir = "../../contract/schema"

// fixtureDir is the checked-in conformance fixtures directory, read by
// TestFixturesValidateAgainstSchema and (via httptest against the real
// handlers) cmd/commandem/contract_schema_test.go.
const fixtureDir = "../../contract/fixtures"

// TestContractSchemasInSync is the drift gate: every committed
// contract/schema/<id>.v1.json must be byte-identical to what
// GenerateSchema produces from the CURRENT Go type. A field added to (or
// removed from, or retyped in) a covered type without regenerating fails
// this test -- proven by temporarily adding a field to
// contract.StatusProject locally, observing this test fail, then
// reverting (recorded in this unit's commit body; not left in the tree,
// since a real drift is never checked in on purpose).
func TestContractSchemasInSync(t *testing.T) {
	for _, spec := range Payloads() {
		spec := spec
		t.Run(spec.ID, func(t *testing.T) {
			generated, err := GenerateSchema(spec)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(schemaDir, spec.ID+".v1.json")
			committed, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v (run `go generate ./internal/contract/...`)", path, err)
			}
			if !bytes.Equal(generated, committed) {
				t.Fatalf("%s is stale against the current %s type graph; run `go generate ./internal/contract/...` (or `go run ./internal/contract/gen -out contract/schema` from the repo root) and commit the result", path, spec.Type)
			}
		})
	}
}

// fixtureCase is one checked-in conformance fixture and whether it is
// expected to validate.
type fixtureCase struct {
	payload string // Payloads() ID
	file    string
}

// validFixtures lists every fixture under contract/fixtures/ that MUST
// validate against its payload's generated schema. Each is grounded in a
// real Go code path -- see docs/design-api-contract.md section 6.1 for
// the evidence behind each one (missing_optionals and zero_time/
// oversized_string are not synthetic edge cases; they are shapes the real
// handlers produce today).
func validFixtures() []fixtureCase {
	return []fixtureCase{
		{"project_news", "normal.json"},
		{"project_news", "empty.json"},
		{"project_news", "duplicate_ids.json"},
		{"project_news", "unknown_fields.json"},
		{"project_news_unavailable", "normal.json"},
		{"status", "normal.json"},
		{"status", "unknown_fields.json"},
		{"status", "missing_optionals.json"},
		{"inbox", "zero_time.json"},
		{"inbox", "oversized_string.json"},
		{"stream_hello", "normal.json"},
		{"stream_hello", "unknown_fields.json"},
		{"stream_snapshot", "normal.json"},
		{"stream_snapshot", "unknown_fields.json"},
		{"stream_snapshot", "missing_optionals.json"},
		{"stream_snapshot", "oversized_string.json"},
		{"stream_attention_enter", "normal.json"},
		{"stream_attention_leave", "normal.json"},
		{"stream_error", "normal.json"},
		{"stream_approvals", "normal.json"},
		{"stream_approvals", "missing_optionals.json"},
		{"chat_event", "normal.json"},
		{"chat_event", "missing_optionals.json"},
		{"chat_event", "unknown_fields.json"},
		{"chat_event", "tool_result_failure.json"},
		{"chat_event", "capabilities_false.json"},
		{"chat_sessions", "normal.json"},
		{"chat_session_messages", "normal.json"},
		{"chat_options", "normal.json"},
		{"chat_turn_request", "normal.json"},
		{"approvals", "normal.json"},
		{"approval_decision_request", "normal.json"},
		{"approval_decision_response", "normal.json"},
		{"dispatch_request", "normal.json"},
		{"dispatch", "normal.json"},
		{"roadmap", "normal.json"},
		{"pair_response", "normal.json"},
		{"pair_devices", "normal.json"},
	}
}

// TestFixturesValidateAgainstSchema is the conformance-suite acceptance
// bar for Deliverable 2: every valid fixture validates against the
// generated schema for its payload, AND (the "validate discrimination,
// not plumbing" standing directive from CLAUDE.md) two deliberately
// broken instances -- built inline, mirroring
// internal/agentdef/schema_test.go's own negative controls rather than
// adding more checked-in files -- are proven to FAIL: a missing required
// field, and a field with the wrong JSON type.
func TestFixturesValidateAgainstSchema(t *testing.T) {
	schemas := map[string]map[string]any{}
	for _, spec := range Payloads() {
		data, err := GenerateSchema(spec)
		if err != nil {
			t.Fatal(err)
		}
		var schema map[string]any
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatal(err)
		}
		schemas[spec.ID] = schema
	}

	var statusGood map[string]any
	for _, fc := range validFixtures() {
		fc := fc
		t.Run(fc.payload+"/"+fc.file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(fixtureDir, fc.payload, fc.file))
			if err != nil {
				t.Fatal(err)
			}
			var instance any
			if err := json.Unmarshal(data, &instance); err != nil {
				t.Fatalf("fixture is not valid JSON: %v", err)
			}
			schema, ok := schemas[fc.payload]
			if !ok {
				t.Fatalf("no generated schema registered for payload %q", fc.payload)
			}
			if err := validateJSONSchema(instance, schema); err != nil {
				t.Fatalf("fixture failed its own generated schema: %v", err)
			}
			if fc.payload == "status" && fc.file == "normal.json" {
				statusGood, _ = instance.(map[string]any)
			}
		})
	}

	if statusGood == nil {
		t.Fatal("status/normal.json fixture did not load (test wiring bug)")
	}
	statusSchema := schemas["status"]

	t.Run("control/missing_required_field", func(t *testing.T) {
		bad := map[string]any{}
		for k, v := range statusGood {
			bad[k] = v
		}
		delete(bad, "ts")
		if err := validateJSONSchema(bad, statusSchema); err == nil {
			t.Fatal("instance missing the required \"ts\" field passed schema validation")
		}
	})

	t.Run("control/wrong_type", func(t *testing.T) {
		wrongType := map[string]any{}
		for k, v := range statusGood {
			wrongType[k] = v
		}
		wrongType["refresh_ms"] = "soon"
		if err := validateJSONSchema(wrongType, statusSchema); err == nil {
			t.Fatal("instance with refresh_ms as a string passed schema validation")
		}
	})
}

// --- minimal JSON Schema validator ------------------------------------
//
// Deliberately duplicated from internal/agentdef/schema_test.go's
// identical validator rather than extracted into a shared package -- see
// docs/design-api-contract.md section 1 ("Honest duplication, named
// rather than hidden") for why that extraction is deferred, not skipped.
// It implements exactly the subset GenerateSchema emits ("type",
// "properties", "required", "items"; "format" is informational and not
// checked, matching this generator's own output); it is test-only by
// design.

func validateJSONSchema(instance any, schema map[string]any) error {
	return validateSchemaNode(instance, schema, "$")
}

func validateSchemaNode(instance any, schema map[string]any, path string) error {
	if err := checkSchemaTypeUnion(instance, schema["type"], path); err != nil {
		return err
	}
	switch v := instance.(type) {
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		for _, required := range asStringSlice(schema["required"]) {
			if _, present := v[required]; !present {
				return fmt.Errorf("%s: missing required field %q", path, required)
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
			if err := validateSchemaNode(value, sub, path+"."+key); err != nil {
				return err
			}
		}
	case []any:
		itemsRaw, ok := schema["items"]
		if !ok {
			return nil
		}
		items, ok := itemsRaw.(map[string]any)
		if !ok {
			return nil
		}
		for i, el := range v {
			if err := validateSchemaNode(el, items, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkSchemaTypeUnion handles both this generator's plain single-string
// "type" AND the array form makeNullable (schema.go) emits for a
// no-omitempty pointer field, e.g. {"type": ["integer", "null"]} for
// project.Project's RunningPID/CheckOK/ProgressDone/ProgressTotal. A
// missing "type" keyword (typeVal is nil, e.g. the reflect.Interface leaf
// case) constrains nothing, matching the prior behavior.
func checkSchemaTypeUnion(instance any, typeVal any, path string) error {
	switch t := typeVal.(type) {
	case string:
		return checkSchemaType(instance, t, path)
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
			if err := checkSchemaType(instance, name, path); err == nil {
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

func checkSchemaType(instance any, want, path string) error {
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
		switch n := instance.(type) {
		case float64:
			if n != math.Trunc(n) {
				return fmt.Errorf("%s: want integer, got non-integral %v", path, n)
			}
		case json.Number:
			if _, err := n.Int64(); err != nil {
				return fmt.Errorf("%s: want integer, got %v", path, n)
			}
		default:
			return fmt.Errorf("%s: want integer, got %T", path, instance)
		}
	case "number":
		switch instance.(type) {
		case float64, json.Number:
		default:
			return fmt.Errorf("%s: want number, got %T", path, instance)
		}
	}
	return nil
}

func asStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, el := range arr {
		if s, ok := el.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// Sanity check on the generated files' location, so a future repo-layout
// move fails loudly here instead of as a silent "file not found" above.
func TestSchemaDirResolvesUnderRepoRoot(t *testing.T) {
	abs, err := filepath.Abs(schemaDir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(abs) != "schema" || filepath.Base(filepath.Dir(abs)) != "contract" {
		t.Fatalf("unexpected resolved schema dir: %s", abs)
	}
}
