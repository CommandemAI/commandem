package squadron

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// preserveRecordFields overlays fields this binary does not own onto its
// freshly encoded record. Known fields, including fields omitted after a
// clear, always come from the new record.
func preserveRecordFields(prior, current []byte) ([]byte, error) {
	return preserveFields(prior, current, reflect.TypeFor[Squadron]())
}

func preserveFields(prior, current json.RawMessage, typ reflect.Type) (json.RawMessage, error) {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if string(prior) == "null" || string(current) == "null" {
		return current, nil
	}
	switch typ.Kind() {
	case reflect.Slice:
		keys := recordElementKey(typ.Elem())
		if len(keys) == 0 {
			return current, nil
		}
		return preserveElements(prior, current, typ.Elem(), keys)
	case reflect.Struct:
		if typ.PkgPath() != reflect.TypeFor[Squadron]().PkgPath() {
			return current, nil
		}
	default:
		return current, nil
	}

	var oldObject, newObject map[string]json.RawMessage
	if err := json.Unmarshal(prior, &oldObject); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(current, &newObject); err != nil {
		return nil, err
	}
	fields := recordJSONFields(typ)
	for priorName, raw := range oldObject {
		name := strings.ToLower(priorName)
		fieldType, known := fields[name]
		if !known {
			newObject[priorName] = raw
		} else if value, present := newObject[name]; present {
			var err error
			newObject[name], err = preserveFields(raw, value, fieldType)
			if err != nil {
				return nil, fmt.Errorf("field %s: %w", name, err)
			}
		}
	}
	return json.Marshal(newObject)
}

func recordJSONFields(typ reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		fields[strings.ToLower(name)] = field.Type
	}
	return fields
}

// recordElementKey defines stable occurrence identities for object sequences.
// A removed occurrence has no destination and cannot donate its unknown data
// to a different occurrence. Older events may lack a sequence number.
func recordElementKey(typ reflect.Type) []string {
	switch typ {
	case reflect.TypeFor[Member]():
		return []string{"id"}
	case reflect.TypeFor[PlannedTask]():
		return []string{"ref"}
	case reflect.TypeFor[Event]():
		return []string{"seq"}
	case reflect.TypeFor[Handoff]():
		return []string{"from", "to", "at"}
	case reflect.TypeFor[Span]():
		return []string{"from"}
	case reflect.TypeFor[ReportBatch]():
		return []string{"id"}
	case reflect.TypeFor[ReportItem]():
		return []string{"key"}
	default:
		return nil
	}
}

func recordKey(raw json.RawMessage, typ reflect.Type, keys []string) (string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return "", err
	}
	if typ == reflect.TypeFor[Event]() && (len(fields["seq"]) == 0 || string(fields["seq"]) == "0") {
		keys = []string{"at", "kind", "member", "detail"}
	}
	parts := make([]json.RawMessage, 0, len(keys))
	for _, field := range keys {
		parts = append(parts, fields[field])
	}
	data, err := json.Marshal(parts)
	return string(data), err
}

func preserveElements(prior, current json.RawMessage, typ reflect.Type, keys []string) (json.RawMessage, error) {
	var old, next []json.RawMessage
	if err := json.Unmarshal(prior, &old); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(current, &next); err != nil {
		return nil, err
	}
	existing := make(map[string][]json.RawMessage, len(old))
	for _, raw := range old {
		key, err := recordKey(raw, typ, keys)
		if err != nil {
			return nil, err
		}
		existing[key] = append(existing[key], raw)
	}
	seen := make(map[string]bool, len(next))
	for i, raw := range next {
		key, err := recordKey(raw, typ, keys)
		if err != nil {
			return nil, err
		}
		matches := existing[key]
		if len(matches) == 0 {
			continue
		}
		if len(matches) > 1 || seen[key] {
			// Existing legacy duplicates remain writable when no future
			// data would have to be assigned to one of the occurrences.
			for _, candidate := range matches {
				decoder := json.NewDecoder(bytes.NewReader(candidate))
				decoder.DisallowUnknownFields()
				if err := decoder.Decode(reflect.New(typ).Interface()); err != nil {
					return nil, fmt.Errorf("ambiguous %s identity has unrecognized data", typ.Name())
				}
			}
			continue
		}
		next[i], err = preserveFields(matches[0], raw, typ)
		if err != nil {
			return nil, err
		}
		seen[key] = true
	}
	return json.Marshal(next)
}
