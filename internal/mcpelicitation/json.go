package mcpelicitation

import (
	"bytes"
	"encoding/json"
	"io"
	"unicode/utf8"
)

// decode rejects duplicate keys and excessive nesting before ordinary decoding
// can silently discard a conflicting constraint or answer.
func decode(raw []byte, limit int) (any, bool) {
	if len(raw) == 0 || len(raw) > limit || !utf8.Valid(raw) {
		return nil, false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	remaining := 4096
	value, ok := decodeValue(d, 0, &remaining)
	if !ok {
		return nil, false
	}
	_, err := d.Token()
	return value, err == io.EOF
}

func decodeValue(d *json.Decoder, depth int, remaining *int) (any, bool) {
	*remaining = *remaining - 1
	if depth > 16 || *remaining < 0 {
		return nil, false
	}
	token, err := d.Token()
	if err != nil {
		return nil, false
	}
	delim, container := token.(json.Delim)
	if !container {
		return token, true
	}
	switch delim {
	case '{':
		object := make(map[string]any)
		for d.More() {
			keyToken, err := d.Token()
			key, ok := keyToken.(string)
			if err != nil || !ok {
				return nil, false
			}
			if _, duplicate := object[key]; duplicate {
				return nil, false
			}
			value, ok := decodeValue(d, depth+1, remaining)
			if !ok {
				return nil, false
			}
			object[key] = value
		}
		end, err := d.Token()
		return object, err == nil && end == json.Delim('}')
	case '[':
		values := make([]any, 0)
		for d.More() {
			value, ok := decodeValue(d, depth+1, remaining)
			if !ok {
				return nil, false
			}
			values = append(values, value)
		}
		end, err := d.Token()
		return values, err == nil && end == json.Delim(']')
	default:
		return nil, false
	}
}
