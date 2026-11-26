package agentdef

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/asknote"
)

//go:generate go run ./gen -out ../../schema/commandem.agent.v1.json

const (
	// SchemaDraft is the JSON Schema dialect schema/commandem.agent.v1.json
	// conforms to.
	SchemaDraft = "https://json-schema.org/draft/2020-12/schema"

	// SchemaURL is where the generated schema is published; it is what every
	// emitted definition's schema reference points at (JSON's "$schema" key,
	// YAML's "# yaml-language-server: $schema=" modeline, TOML's "#:schema"
	// directive -- see EncodeWithSchemaRef and section 1.1).
	//
	// HONEST LIMIT: this URL is the schema's frozen $id, so it cannot change
	// even if the repository that serves it moves. An editor that can't
	// reach it degrades to no completion, never an error (Taplo and yaml-language-server both treat
	// an unreachable schema URL as "skip validation", not "reject the
	// file" -- confirmed against their directive docs 2026-10-13).
	SchemaURL = "https://raw.githubusercontent.com/CommandemAI/commandem/main/schema/commandem.agent.v1.json"

	// yamlSchemaDirective and tomlSchemaDirective are the exact magic-comment
	// forms yaml-language-server (the Red Hat YAML VS Code extension /
	// IntelliJ) and Taplo (the "Even Better TOML" extension) read from the
	// top of a file, verified against their own docs 2026-10-13 (see the
	// design doc's Appendix B and the F3 unit's commit body for sources).
	yamlSchemaDirective = "# yaml-language-server: $schema="
	tomlSchemaDirective = "#:schema "
)

// definitionType is computed once; schemaForTypeRec compares against it to
// attach the hand-known character limits (agentdef.go's MaxNameChars and
// friends) that live in Validate(), not in a struct tag reflection alone
// can discover.
var definitionType = reflect.TypeOf(Definition{})

var askNoteType = reflect.TypeOf(asknote.AskNote{})

// capAskNoteSchema attaches the asknote caps (the same constants its
// Validate enforces) to the generated delegation properties.
func capAskNoteSchema(props map[string]any) {
	if w, ok := props["when"].(map[string]any); ok {
		w["maxLength"] = asknote.MaxWhenChars
	}
	for _, k := range []string{"ask_for", "never_ask"} {
		if a, ok := props[k].(map[string]any); ok {
			a["maxItems"] = asknote.MaxItems
			if it, ok := a["items"].(map[string]any); ok {
				it["maxLength"] = asknote.MaxItemChars
			}
		}
	}
}

// maxLengthByField names the Definition root fields whose JSON Schema
// "maxLength" comes straight from the same constants Validate() enforces,
// so an editor can flag an over-long name/description/system/slug before a
// save ever reaches Validate. Keyed by the field's json tag name.
var maxLengthByField = map[string]int{
	"name":        MaxNameChars,
	"description": MaxDescriptionChars,
	"system":      MaxSystemChars,
	"slug":        MaxSlugBytes,
}

// enumTypes maps a Go type that stores its allowed values behind an
// exported List()-style function (Engines, PermissionModes, ArtifactKinds)
// to that function's result turned into plain strings, so the schema's enum
// is sourced from the same list Validate() checks against -- never a second,
// separately maintained copy that can drift from it.
func enumTypes() map[reflect.Type][]string {
	return map[reflect.Type][]string{
		reflect.TypeOf(Engine("")):         schemaEnumStrings(Engines()),
		reflect.TypeOf(PermissionMode("")): schemaEnumStrings(PermissionModes()),
		reflect.TypeOf(ArtifactKind("")):   schemaEnumStrings(ArtifactKinds()),
		reflect.TypeOf(PersonaRole("")):    schemaEnumStrings(PersonaRoles()),
	}
}

func schemaEnumStrings[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

func toAnySlice(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

// GenerateSchema reflects over the Definition type graph (agentdef.go) and
// builds the published JSON Schema document. TestAgentSchemaInSync compares
// this output against the checked-in schema/commandem.agent.v1.json byte
// for byte, so the committed file can never silently drift behind a type
// change -- regenerate it with `go generate ./internal/agentdef/...`.
//
// The schema describes SHAPE (types, known enums, the four root fields
// Validate() actually requires, and the four character limits it enforces),
// not every business rule Validate() checks (an accepted tool name, a
// cross-field constraint like permissions.policy always being "fleet").
// Go's Validate() remains the single source of full semantic truth; the
// schema exists so an editor can catch a typo or a wrong shape before a
// save ever reaches it, not to replace it.
func GenerateSchema() ([]byte, error) {
	root, err := schemaForType(definitionType)
	if err != nil {
		return nil, err
	}
	root["$schema"] = SchemaDraft
	root["$id"] = SchemaURL
	root["title"] = "commandem.agent v1"
	root["description"] = "Portable Commandem agent definition (schema \"commandem.agent\", version 1). Generated from internal/agentdef Go types by `go generate ./internal/agentdef/...`; do not hand-edit."
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal agent schema: %w", err)
	}
	return append(data, '\n'), nil
}

func schemaForType(t reflect.Type) (map[string]any, error) {
	return schemaForTypeRec(t, enumTypes(), map[reflect.Type]bool{})
}

func schemaForTypeRec(t reflect.Type, enums map[reflect.Type][]string, seen map[reflect.Type]bool) (map[string]any, error) {
	if t.Kind() == reflect.Pointer {
		return schemaForTypeRec(t.Elem(), enums, seen)
	}
	if values, ok := enums[t]; ok {
		return map[string]any{"type": "string", "enum": toAnySlice(values)}, nil
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}, nil
	case reflect.Bool:
		return map[string]any{"type": "boolean"}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}, nil
	case reflect.Slice, reflect.Array:
		items, err := schemaForTypeRec(t.Elem(), enums, seen)
		if err != nil {
			return nil, err
		}
		return map[string]any{"type": "array", "items": items}, nil
	case reflect.Map:
		// Metadata and tools.custom carry keys commandem never names and
		// values of any JSON-compatible shape; additionalProperties is left
		// unset (defaults to allowed) rather than describing their contents.
		return map[string]any{"type": "object"}, nil
	case reflect.Interface:
		return map[string]any{}, nil
	case reflect.Struct:
		if seen[t] {
			return nil, fmt.Errorf("agentdef schema: recursive type %s is not supported by this generator", t)
		}
		nested := make(map[reflect.Type]bool, len(seen)+1)
		for k := range seen {
			nested[k] = true
		}
		nested[t] = true
		props := map[string]any{}
		var required []string
		for i := 0; i < t.NumField(); i++ {
			field := t.Field(i)
			if field.PkgPath != "" {
				continue // unexported
			}
			tag := field.Tag.Get("json")
			parts := strings.Split(tag, ",")
			name := parts[0]
			if name == "" || name == "-" {
				continue
			}
			omitempty := false
			for _, opt := range parts[1:] {
				if opt == "omitempty" {
					omitempty = true
				}
			}
			sub, err := schemaForTypeRec(field.Type, enums, nested)
			if err != nil {
				return nil, err
			}
			if t == definitionType {
				if limit, ok := maxLengthByField[name]; ok {
					sub["maxLength"] = limit
				}
			}
			props[name] = sub
			if !omitempty && field.Type.Kind() != reflect.Pointer {
				required = append(required, name)
			}
		}
		if t == askNoteType {
			capAskNoteSchema(props)
		}
		obj := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			sort.Strings(required)
			obj["required"] = toAnySlice(required)
		}
		return obj, nil
	default:
		return nil, fmt.Errorf("agentdef schema: unsupported kind %s for %s", t.Kind(), t)
	}
}

// EncodeWithSchemaRef wraps Encode (codec.go, unchanged), annotating the
// output with a reference to the published schema so an editor offers
// completion and inline validation. It is additive, never a substitute for
// Encode: the reference is a leading comment (YAML, TOML) or an extra
// "$schema" object key (JSON), and Decode already ignores an unrecognized
// leading comment or unmatched key -- the same tolerance that lets a
// document keep a forward-compat field across a read-modify-write (section
// 1.1's "unknown TOML keys survive edits"). This is deliberately opt-in and
// separate from plain Encode: PatchProject and SaveProjectFormat on an
// EXISTING source must never retrofit a reference onto a file that never
// asked for one, so neither calls this. It is for materializing a BRAND-NEW
// file (the future `--create`/`--import`/template-instantiation callers).
func EncodeWithSchemaRef(def Definition, format Format) ([]byte, error) {
	data, err := Encode(def, format)
	if err != nil {
		return nil, err
	}
	switch format {
	case FormatJSON:
		return addJSONSchemaRef(data)
	case FormatYAML:
		return append([]byte(yamlSchemaDirective+SchemaURL+"\n"), data...), nil
	case FormatTOML:
		return append([]byte(tomlSchemaDirective+SchemaURL+"\n"), data...), nil
	default:
		return nil, fmt.Errorf("unsupported agent encoding %q", format)
	}
}

// addJSONSchemaRef inserts "$schema" as the first object member via a plain
// text splice rather than an unmarshal/remarshal round-trip: Encode's JSON
// output already carries exact json.Number formatting for every value
// (codec.go's canonicalNumber), and a generic decode into map[string]any
// would coerce those through float64 and silently lose precision. Encode's
// MarshalIndent output for any valid Definition (schema/version/name/slug
// are always present, so the object is never empty) always begins "{\n",
// so the splice point is unambiguous.
func addJSONSchemaRef(data []byte) ([]byte, error) {
	marker := []byte("{\n")
	if len(data) < len(marker) || string(data[:len(marker)]) != string(marker) {
		return nil, fmt.Errorf("agent JSON encoding did not start with an object")
	}
	quoted, err := json.Marshal(SchemaURL)
	if err != nil {
		return nil, err
	}
	insert := append([]byte("  \"$schema\": "), quoted...)
	insert = append(insert, ",\n"...)
	out := make([]byte, 0, len(marker)+len(insert)+len(data)-len(marker))
	out = append(out, marker...)
	out = append(out, insert...)
	out = append(out, data[len(marker):]...)
	return out, nil
}
