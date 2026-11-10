package privacyrecovery

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"strings"
)

const (
	MaxStoreRecords = 256
	MaxStoreBytes   = 256 << 10
)

type storeEnvelope struct {
	SchemaVersion int       `json:"schema_version"`
	Records       []Episode `json:"records"`
}

// uniqueJSON rejects duplicate keys at every depth before ordinary decoding can
// silently replace an earlier value. The byte limit also bounds this token walk.
func uniqueJSON(dec *json.Decoder) error {
	token, err := dec.Token()
	if err != nil {
		return ErrStoreCorrupt
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]bool)
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return ErrStoreCorrupt
			}
			name, ok := key.(string)
			if !ok || seen[name] {
				return ErrStoreCorrupt
			}
			seen[name] = true
			if err := uniqueJSON(dec); err != nil {
				return err
			}
		}
	case '[':
		for dec.More() {
			if err := uniqueJSON(dec); err != nil {
				return err
			}
		}
	default:
		return ErrStoreCorrupt
	}
	end, err := dec.Token()
	if err != nil || (delim == '{' && end != json.Delim('}')) || (delim == '[' && end != json.Delim(']')) {
		return ErrStoreCorrupt
	}
	return nil
}

func exactKeys(raw json.RawMessage, names ...string) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != len(names) {
		return false
	}
	for _, name := range names {
		if _, ok := fields[name]; !ok {
			return false
		}
	}
	return true
}

func decodeStore(body []byte) ([]Episode, error) {
	if len(body) > MaxStoreBytes || !json.Valid(body) {
		return nil, ErrStoreCorrupt
	}
	tokens := json.NewDecoder(bytes.NewReader(body))
	if uniqueJSON(tokens) != nil {
		return nil, ErrStoreCorrupt
	}
	if _, err := tokens.Token(); err != io.EOF {
		return nil, ErrStoreCorrupt
	}
	if !exactKeys(body, "schema_version", "records") {
		return nil, ErrStoreCorrupt
	}
	var shape struct {
		SchemaVersion int             `json:"schema_version"`
		Records       json.RawMessage `json:"records"`
	}
	if DecodeStrictJSON(body, &shape) != nil {
		return nil, ErrStoreCorrupt
	}
	if shape.SchemaVersion != SchemaVersion {
		return nil, ErrStoreUnsupported
	}
	var rawRecords []json.RawMessage
	if bytes.Equal(bytes.TrimSpace(shape.Records), []byte("null")) || json.Unmarshal(shape.Records, &rawRecords) != nil || len(rawRecords) > MaxStoreRecords {
		return nil, ErrStoreCorrupt
	}
	for _, raw := range rawRecords {
		if !exactKeys(raw, "descriptor", "publication", "reason", "review_state", "reviewed_at") {
			return nil, ErrStoreCorrupt
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || !exactKeys(fields["descriptor"], "schema_version", "id", "project", "created_at", "kind", "scope", "audit_failed", "retention") {
			return nil, ErrStoreCorrupt
		}
	}
	var envelope storeEnvelope
	if DecodeStrictJSON(body, &envelope) != nil {
		return nil, ErrStoreCorrupt
	}
	ids := make(map[string]bool)
	for _, episode := range envelope.Records {
		if episode.Descriptor.SchemaVersion != SchemaVersion {
			return nil, ErrStoreUnsupported
		}
		if episode.Validate() != nil || episode.Publication != Saved || episode.Descriptor.Retention != Standard || ids[episode.Descriptor.ID] {
			return nil, ErrStoreCorrupt
		}
		ids[episode.Descriptor.ID] = true
	}
	return envelope.Records, nil
}

func encodeStore(records []Episode) ([]byte, error) {
	if len(records) > MaxStoreRecords {
		return nil, ErrStoreCapacity
	}
	if records == nil {
		records = []Episode{}
	}
	body, err := json.Marshal(storeEnvelope{SchemaVersion: SchemaVersion, Records: records})
	if err != nil {
		return nil, ErrStoreCorrupt
	}
	if len(body) > MaxStoreBytes {
		return nil, ErrStoreCapacity
	}
	if _, err := decodeStore(body); err != nil {
		return nil, err
	}
	return body, nil
}

// DecodeStrictJSON accepts canonical JSON field names only, with no duplicate
// keys, unknown fields, null primitive values or trailing data. Callers retain
// responsibility for their schema's required fields and operation semantics.
func DecodeStrictJSON(body []byte, target any) error {
	if len(body) > MaxWorkerResponseBytes || !json.Valid(body) {
		return ErrStoreCorrupt
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := uniqueJSON(dec); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return ErrStoreCorrupt
	}
	value := reflect.ValueOf(target)
	if !value.IsValid() || value.Kind() != reflect.Pointer || value.IsNil() {
		return ErrStoreCorrupt
	}
	if !canonicalJSON(body, value.Type().Elem()) {
		return ErrStoreCorrupt
	}
	dec = json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if dec.Decode(target) != nil {
		return ErrStoreCorrupt
	}
	return nil
}

var jsonUnmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()

func canonicalJSON(body []byte, typ reflect.Type) bool {
	trimmed := bytes.TrimSpace(body)
	if typ.Kind() == reflect.Pointer {
		if bytes.Equal(trimmed, []byte("null")) {
			return true
		}
		return canonicalJSON(body, typ.Elem())
	}
	if reflect.PointerTo(typ).Implements(jsonUnmarshalerType) {
		return true
	}
	switch typ.Kind() {
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) != nil || fields == nil {
			return false
		}
		names := make(map[string]reflect.Type)
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			if field.PkgPath != "" {
				continue
			}
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			names[name] = field.Type
		}
		for name, raw := range fields {
			field, ok := names[name]
			if !ok || !canonicalJSON(raw, field) {
				return false
			}
		}
	case reflect.Slice, reflect.Array:
		if bytes.Equal(trimmed, []byte("null")) {
			return typ.Kind() == reflect.Slice
		}
		var elements []json.RawMessage
		if json.Unmarshal(body, &elements) != nil {
			return false
		}
		for _, element := range elements {
			if !canonicalJSON(element, typ.Elem()) {
				return false
			}
		}
	case reflect.Map:
		var fields map[string]json.RawMessage
		if typ.Key().Kind() != reflect.String || json.Unmarshal(body, &fields) != nil {
			return false
		}
		for _, raw := range fields {
			if !canonicalJSON(raw, typ.Elem()) {
				return false
			}
		}
	case reflect.Interface:
		return true
	default:
		if bytes.Equal(trimmed, []byte("null")) {
			return false
		}
	}
	return true
}
