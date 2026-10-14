package contract

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
)

//go:generate go run ./gen -out ../../contract/schema

// SchemaDraft is the JSON Schema dialect every file under contract/schema/
// conforms to. Chosen in docs/design-api-contract.md section 1: the same
// dialect internal/agentdef/schema.go already generates, so the repo has
// exactly one schema format rather than two.
const SchemaDraft = "https://json-schema.org/draft/2020-12/schema"

var timeType = reflect.TypeOf(time.Time{})

// PayloadSpec names one covered payload: its stable id (used for the
// schema's "$id" and the checked-in filename), a human title/description,
// and the Go type GenerateSchema reflects over.
type PayloadSpec struct {
	// ID is the payload's stable name, e.g. "status" or "inbox". It
	// becomes the checked-in file contract/schema/<ID>.v1.json and the
	// schema's "$id".
	ID          string
	Title       string
	Description string
	Type        reflect.Type
}

// Payloads is the registry the generator (gen/main.go) and the drift test
// both walk. Adding a new covered payload is: define its Go type in this
// package, add one entry here, run `go generate ./internal/contract/...`,
// and commit the new schema file -- see docs/design-api-contract.md
// section 2.
func Payloads() []PayloadSpec {
	return []PayloadSpec{
		{
			ID:          "status",
			Title:       "commandem /api/status v1",
			Description: "Body of GET /api/status: every registered project, attention-bucketed. Generated from internal/contract.StatusResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(StatusResponse{}),
		},
		{
			ID:          "inbox",
			Title:       "commandem /api/inbox v1",
			Description: "Body of GET /api/inbox: the unified, urgency-ranked review inbox. Generated from internal/contract.InboxResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(InboxResponse{}),
		},
	}
}

// GenerateSchema reflects over spec.Type and builds the published JSON
// Schema document for it. internal/contract/schema_test.go's
// TestContractSchemasInSync compares this output against the checked-in
// contract/schema/<spec.ID>.v1.json byte for byte, so the committed file
// can never silently drift behind a type change -- regenerate with
// `go generate ./internal/contract/...`.
//
// Like internal/agentdef's generator, this describes SHAPE (types, which
// fields are required) rather than business rules; there is no Go-side
// Validate() for these read-only wire payloads to mirror, so shape is the
// whole contract.
func GenerateSchema(spec PayloadSpec) ([]byte, error) {
	root, err := schemaForType(spec.Type)
	if err != nil {
		return nil, fmt.Errorf("contract schema %s: %w", spec.ID, err)
	}
	root["$schema"] = SchemaDraft
	root["$id"] = "https://commandem.app/contract/" + spec.ID + ".v1.json"
	root["title"] = spec.Title
	root["description"] = spec.Description
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal contract schema %s: %w", spec.ID, err)
	}
	return append(data, '\n'), nil
}

func schemaForType(t reflect.Type) (map[string]any, error) {
	return schemaForTypeRec(t, map[reflect.Type]bool{})
}

func schemaForTypeRec(t reflect.Type, seen map[reflect.Type]bool) (map[string]any, error) {
	if t.Kind() == reflect.Pointer {
		return schemaForTypeRec(t.Elem(), seen)
	}
	// time.Time is a struct with unexported wall/ext/loc internals; treat
	// it as the date-time STRING leaf it serializes to (its MarshalJSON
	// output), never recurse into its fields. agentdef's generator never
	// needed this case (agentdef.Definition has no time.Time fields); the
	// contract payloads do (InboxItem.Created).
	if t == timeType {
		return map[string]any{"type": "string", "format": "date-time"}, nil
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
		items, err := schemaForTypeRec(t.Elem(), seen)
		if err != nil {
			return nil, err
		}
		return map[string]any{"type": "array", "items": items}, nil
	case reflect.Map:
		// ByKind (map[string]int) and any future free-form metadata map:
		// additionalProperties is left unset (defaults to allowed) per
		// the same "unknown keys survive" doctrine agentdef's generator
		// follows -- see docs/design-api-contract.md section 1.
		return map[string]any{"type": "object"}, nil
	case reflect.Interface:
		return map[string]any{}, nil
	case reflect.Struct:
		if seen[t] {
			return nil, fmt.Errorf("recursive type %s is not supported by this generator", t)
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
			sub, err := schemaForTypeRec(field.Type, nested)
			if err != nil {
				return nil, err
			}
			props[name] = sub
			// "required" is read straight off the json tag's omitempty,
			// same as agentdef's generator. This is known to UNDER-state
			// requiredness for a struct-typed field tagged omitempty
			// (e.g. InboxItem.Created time.Time `json:"created,omitempty"`):
			// encoding/json's omitempty does nothing for struct types, so
			// the field is always actually present on the wire, but the
			// schema marks it optional because that is what the tag says.
			// Permissive-but-not-wrong: a client built against this schema
			// treats the field as optional, which is a safe (if slightly
			// loose) stance on data that is in practice always there. See
			// contract/fixtures/inbox/zero_time.json and
			// docs/design-api-contract.md section 6.1.
			if !omitempty && field.Type.Kind() != reflect.Pointer {
				required = append(required, name)
			}
		}
		obj := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			sort.Strings(required)
			obj["required"] = toAnySlice(required)
		}
		return obj, nil
	default:
		return nil, fmt.Errorf("unsupported kind %s for %s", t.Kind(), t)
	}
}

func toAnySlice(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}
