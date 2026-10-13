package agentcapabilities

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/providerparity"
)

func decodeFixtureBytes(t *testing.T, d Declaration) []byte {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal("synthetic declaration encoding failed")
	}
	return raw
}

func decodeRefuses(t *testing.T, raw []byte, reason string) {
	t.Helper()
	d, err := Decode(raw)
	if !errors.Is(err, ErrDecode) || (reason != "" && !strings.Contains(err.Error(), reason)) {
		t.Fatalf("strict declaration refusal missing: reason=%s err=%v", reason, err)
	}
	if !reflect.DeepEqual(d, Declaration{}) {
		t.Fatal("refusal returned a partial declaration")
	}
}

func decodeObject(t *testing.T, root map[string]any, name string) map[string]any {
	t.Helper()
	switch name {
	case "declaration":
		return root
	case "scope":
		return root["scope"].(map[string]any)
	case "claim":
		return root["claims"].([]any)[0].(map[string]any)
	case "evidence":
		return root["claims"].([]any)[0].(map[string]any)["evidence"].(map[string]any)
	default:
		t.Fatal("unknown synthetic object selector")
		return nil
	}
}

func decodeFixtureObject(t *testing.T) map[string]any {
	t.Helper()
	var root map[string]any
	if json.Unmarshal(decodeFixtureBytes(t, fixtureDeclaration()), &root) != nil {
		t.Fatal("synthetic declaration preparation failed")
	}
	return root
}

func decodeObjectBytes(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("synthetic object preparation failed")
	}
	return raw
}

func decodeDuplicateObject(t *testing.T, name, field string, escaped bool) []byte {
	t.Helper()
	root := decodeFixtureObject(t)
	object := decodeObject(t, root, name)
	key := string(decodeObjectBytes(t, field))
	if escaped {
		// Every current field starts with an ASCII letter. JSON decodes this
		// alternative spelling to the same key before duplicate comparison.
		key = fmt.Sprintf("\"\\u%04x%s\"", field[0], field[1:])
	}
	value := decodeObjectBytes(t, object[field])
	normal := decodeObjectBytes(t, object)
	duplicate := json.RawMessage("{" + key + ":" + string(value) + "," + string(normal[1:]))
	switch name {
	case "declaration":
		return duplicate
	case "scope":
		root["scope"] = duplicate
	case "claim":
		root["claims"].([]any)[0] = duplicate
	case "evidence":
		root["claims"].([]any)[0].(map[string]any)["evidence"] = duplicate
	}
	return decodeObjectBytes(t, root)
}

func TestDecodeDeclarationHealthyExactScope(t *testing.T) {
	want := fixtureDeclaration()
	raw := decodeFixtureBytes(t, want)
	got, err := Decode(raw)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("healthy exact declaration did not round trip: %v", err)
	}
	if _, err := got.Require(want.Scope, Streaming, FixtureQualification); err != nil {
		t.Fatalf("decoded exact fixture admission refused: %v", err)
	}
	fields := []struct {
		name string
		edit func(*Scope)
	}{
		{"engine", func(s *Scope) { s.Engine = "other-engine" }},
		{"vendor_version", func(s *Scope) { s.VendorVersion = "fixture-2" }},
		{"transport", func(s *Scope) { s.Transport = "other-transport" }},
		{"protocol_version", func(s *Scope) { s.ProtocolVersion = "2" }},
		{"adapter_revision", func(s *Scope) { s.AdapterRevision = "fixture-2" }},
		{"profile", func(s *Scope) { s.Profile = "other-profile" }},
		{"platform", func(s *Scope) { s.Platform = "other-platform" }},
	}
	for _, field := range fields {
		t.Run(field.name, func(t *testing.T) {
			scope := want.Scope
			field.edit(&scope)
			if _, err := got.Require(scope, Streaming, FixtureQualification); !errors.Is(err, ErrScopeMismatch) {
				t.Fatalf("decoded record admitted a foreign scope: %v", err)
			}
		})
	}
	if _, err := got.Require(want.Scope, Streaming, LiveQualification); !errors.Is(err, ErrNotQualified) {
		t.Fatalf("decoded fixture evidence promoted to live: %v", err)
	}
}

func TestDecodeDeclarationStrictObjects(t *testing.T) {
	for _, name := range []string{"declaration", "scope", "claim", "evidence"} {
		t.Run(name, func(t *testing.T) {
			object := decodeObject(t, decodeFixtureObject(t), name)
			var fields []string
			for field := range object {
				fields = append(fields, field)
			}
			sort.Strings(fields)
			for _, field := range fields {
				t.Run(field, func(t *testing.T) {
					t.Run("duplicate", func(t *testing.T) {
						decodeRefuses(t, decodeDuplicateObject(t, name, field, false), "duplicate field")
					})
					t.Run("escaped_duplicate", func(t *testing.T) {
						decodeRefuses(t, decodeDuplicateObject(t, name, field, true), "duplicate field")
					})
					for _, treatment := range []string{"missing", "case", "null", "type"} {
						t.Run(treatment, func(t *testing.T) {
							root := decodeFixtureObject(t)
							object := decodeObject(t, root, name)
							want := "type"
							switch treatment {
							case "missing":
								delete(object, field)
								want = "missing field"
							case "case":
								object[strings.ToUpper(field)] = object[field]
								delete(object, field)
								want = "unknown field"
							case "null":
								object[field] = nil
							case "type":
								if _, ok := object[field].(string); ok {
									object[field] = true
								} else {
									object[field] = "wrong synthetic type"
								}
							}
							decodeRefuses(t, decodeObjectBytes(t, root), want)
						})
					}
				})
			}
			root := decodeFixtureObject(t)
			decodeObject(t, root, name)["synthetic_unknown_field_canary"] = "private synthetic metadata canary"
			raw := decodeObjectBytes(t, root)
			decodeRefuses(t, raw, "unknown field")
			_, err := Decode(raw)
			if strings.Contains(err.Error(), "canary") {
				t.Fatal("refusal exposed caller-supplied field or value")
			}
		})
	}
}

func TestDecodeDeclarationJSONAndContainerTypes(t *testing.T) {
	good := string(decodeFixtureBytes(t, fixtureDeclaration()))
	cases := []struct{ name, raw string }{
		{"root_null", "null"}, {"root_array", "[" + good + "]"}, {"root_string", `"synthetic"`},
		{"second_object", good + good}, {"trailing_scalar", good + "true"}, {"trailing_garbage", good + "x"},
		{"unterminated", good[:len(good)-1]}, {"whitespace", " \n\t "},
		{"fractional_schema", strings.Replace(good, `"schema_version":1`, `"schema_version":1.0`, 1)},
		{"exponent_schema", strings.Replace(good, `"schema_version":1`, `"schema_version":1e0`, 1)},
		{"oversized_integer", strings.Replace(good, `"schema_version":1`, `"schema_version":999999999999999999999999`, 1)},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) { decodeRefuses(t, []byte(item.raw), "") })
	}
	for _, value := range []any{nil, []any{}, true, "synthetic"} {
		root := decodeFixtureObject(t)
		root["claims"].([]any)[0] = value
		decodeRefuses(t, decodeObjectBytes(t, root), "type")
	}
	root := decodeFixtureObject(t)
	root["claims"] = []any{}
	if _, err := Decode(decodeObjectBytes(t, root)); err != nil {
		t.Fatalf("explicit empty claim array refused: %v", err)
	}
}

func TestDecodeDeclarationUnicode(t *testing.T) {
	good := string(decodeFixtureBytes(t, fixtureDeclaration()))
	detail := string(decodeObjectBytes(t, fixtureDeclaration().Claims[0].Detail))
	for _, item := range []struct{ name, encoded, want string }{
		{"pair", `"\ud83d\ude80"`, "🚀"},
		{"pair_uppercase", `"\uD83D\uDE80"`, "🚀"},
		{"literal_backslash", `"\\ud800"`, `\ud800`},
		{"escaped_quote", `"synthetic \"quote\""`, `synthetic "quote"`},
		{"replacement_literal", `"�"`, "�"},
	} {
		t.Run(item.name, func(t *testing.T) {
			raw := []byte(strings.Replace(good, detail, item.encoded, 1))
			d, err := Decode(raw)
			if err != nil || len(d.Claims) != 1 || d.Claims[0].Detail != item.want {
				t.Fatalf("valid synthetic Unicode was changed/refused: %v", err)
			}
		})
	}
	for _, item := range []struct{ name, encoded string }{
		{"lone_high", `"\ud800"`}, {"lone_low", `"\udc00"`},
		{"high_then_ascii", `"\ud800\u0041"`}, {"reversed", `"\udc00\ud800"`},
		{"missing_low_escape", `"\ud800x"`}, {"broken_hex", `"\ud80g"`},
		{"broken_low_hex", `"\ud800\udc0g"`},
	} {
		t.Run(item.name, func(t *testing.T) {
			decodeRefuses(t, []byte(strings.Replace(good, detail, item.encoded, 1)), "unicode")
		})
	}
	decodeRefuses(t, []byte(strings.Replace(good, detail, "\"synthetic \xff\"", 1)), "unicode")
	escapedKey := strings.Replace(good, `"engine":`, `"\u0065ngine":`, 1)
	if _, err := Decode([]byte(escapedKey)); err != nil {
		t.Fatalf("valid escaped schema key refused: %v", err)
	}
	decodeRefuses(t, []byte(strings.Replace(good, `"engine":`, `"\ud800":`, 1)), "unicode")
}

func TestDecodeDeclarationBounds(t *testing.T) {
	d := fixtureDeclaration()
	d.Scope = Scope{Engine: strings.Repeat("e", 128), VendorVersion: strings.Repeat("v", 128),
		Transport: strings.Repeat("t", 128), ProtocolVersion: strings.Repeat("p", 128),
		AdapterRevision: strings.Repeat("a", 128), Profile: strings.Repeat("r", 128), Platform: strings.Repeat("f", 128)}
	claim := d.Claims[0]
	claim.Detail = strings.Repeat("<", 1024)
	claim.Evidence.Reference = strings.Repeat("<", 2048)
	d.Claims = nil
	for _, capability := range Capabilities() {
		claim.Capability = capability
		d.Claims = append(d.Claims, claim)
	}
	raw := decodeFixtureBytes(t, d)
	if len(raw) <= 64*1024 || len(raw) > MaxDeclarationBytes {
		t.Fatal("maximal legal escaped metadata did not validate the selected cap")
	}
	got, err := Decode(raw)
	if err != nil || !reflect.DeepEqual(got, d) {
		t.Fatalf("maximal legal canonical metadata refused: %v", err)
	}
	t.Logf("maximal_canonical_bytes=%d claim_count=%d container_depth=4", len(raw), len(d.Claims))
	boundary := append([]byte(strings.Repeat(" ", MaxDeclarationBytes-len(raw))), raw...)
	if _, err := Decode(boundary); err != nil {
		t.Fatalf("exact byte boundary refused: %v", err)
	}
	decodeRefuses(t, append(boundary, ' '), "byte limit")
	decodeRefuses(t, nil, "byte limit")
	d.Claims = append(d.Claims, claim)
	decodeRefuses(t, decodeFixtureBytes(t, d), "claim limit")
	root := decodeFixtureObject(t)
	decodeObject(t, root, "evidence")["basis"] = map[string]any{}
	decodeRefuses(t, decodeObjectBytes(t, root), "depth limit")
}

func TestDecodeDeclarationExistingValidationAndIsolation(t *testing.T) {
	for _, item := range []struct {
		name string
		edit func(*Declaration)
	}{
		{"future_schema", func(d *Declaration) { d.SchemaVersion++ }},
		{"foreign_capability", func(d *Declaration) { d.Claims[0].Capability = "execute_everything" }},
		{"duplicate_claim", func(d *Declaration) { d.Claims = append(d.Claims, d.Claims[0]) }},
		{"undelivered", func(d *Declaration) { d.Claims[0].Evidence.Delivered = false }},
		{"invalid_digest", func(d *Declaration) { d.Claims[0].Evidence.ArtifactSHA256 = "bad" }},
		{"oversized_detail", func(d *Declaration) { d.Claims[0].Detail = strings.Repeat("x", 1025) }},
		{"unknown_scope", func(d *Declaration) { d.Scope.VendorVersion = "unknown" }},
	} {
		t.Run(item.name, func(t *testing.T) {
			d := fixtureDeclaration()
			item.edit(&d)
			raw := decodeFixtureBytes(t, d)
			decodeRefuses(t, raw, "typed declaration")
			if _, err := Decode(raw); !errors.Is(err, ErrInvalidDeclaration) {
				t.Fatalf("typed validation category lost: %v", err)
			}
		})
	}
	for _, level := range []providerparity.Level{providerparity.Unknown, providerparity.Unavailable, providerparity.Degraded} {
		d := fixtureDeclaration()
		d.Claims[0].Level = level
		got, err := Decode(decodeFixtureBytes(t, d))
		if err != nil {
			t.Fatalf("descriptive grade refused: %v", err)
		}
		if _, err := got.Require(d.Scope, Streaming, FixtureQualification); !errors.Is(err, ErrNotQualified) {
			t.Fatalf("non-supported decoded grade admitted: %v", err)
		}
	}
	d := fixtureDeclaration()
	d.Claims[0].Capability = ExternalArchiveView
	got, err := Decode(decodeFixtureBytes(t, d))
	if err != nil {
		t.Fatal(err)
	}
	for _, capability := range []Capability{NativeResume, HistoryList, HistoryView, Incognito, StrictPrivacy, UsageReport} {
		if _, err := got.Require(d.Scope, capability, FixtureQualification); !errors.Is(err, ErrCapabilityUndeclared) {
			t.Fatalf("decoded archive implied another capability: %v", err)
		}
	}
	d.Claims[0].Level = providerparity.Unknown
	d.Claims[0].Evidence = Evidence{}
	if _, err := Decode(decodeFixtureBytes(t, d)); err != nil {
		t.Fatalf("explicit descriptive zero evidence refused: %v", err)
	}
}

func TestDecodeDeclarationOwnsReturnedData(t *testing.T) {
	want := fixtureDeclaration()
	raw := decodeFixtureBytes(t, want)
	got, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	for i := range raw {
		raw[i] = 'x'
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("mutating caller bytes changed decoded metadata")
	}
	got.Claims[0].Detail = "changed synthetic output"
	again, err := Decode(decodeFixtureBytes(t, want))
	if err != nil || !reflect.DeepEqual(again, want) {
		t.Fatalf("mutating a decoded record changed a later decode: %v", err)
	}
}
