package platformimport

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

// checkJSON runs before unmarshalling so JSON's duplicate-key and malformed
// Unicode replacement behavior cannot erase evidence in an imported artifact.
func checkJSON(data []byte) error {
	if !utf8.Valid(data) {
		return invalid("unicode", "/")
	}
	if err := checkEscapedUnicode(data); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := walkJSON(d, 0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return invalid("json", "/")
	}
	return nil
}

func walkJSON(d *json.Decoder, depth int) error {
	token, err := d.Token()
	if err != nil {
		return invalid("json", "/")
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	depth++
	if depth > MaxDepth {
		return invalid("depth", "/")
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return invalid("json", "/")
			}
			name, ok := key.(string)
			if !ok {
				return invalid("json", "/")
			}
			if seen[name] {
				return invalid("duplicate_field", "/")
			}
			seen[name] = true
			if err := walkJSON(d, depth); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil || end != json.Delim('}') {
			return invalid("json", "/")
		}
	case '[':
		for d.More() {
			if err := walkJSON(d, depth); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil || end != json.Delim(']') {
			return invalid("json", "/")
		}
	default:
		return invalid("json", "/")
	}
	return nil
}

func checkShape(data []byte) error { return shape(data, reflect.TypeOf(Artifact{}), "/") }

func shape(data []byte, t reflect.Type, pointer string) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return invalid("null_field", pointer)
	}
	switch t.Kind() {
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return invalid("json", pointer)
		}
		allowed := map[string]bool{}
		for i := 0; i < t.NumField(); i++ {
			allowed[strings.Split(t.Field(i).Tag.Get("json"), ",")[0]] = true
		}
		for name := range fields {
			if !allowed[name] {
				return invalid("unknown_field", pointer)
			}
		}
		for i := 0; i < t.NumField(); i++ {
			field := t.Field(i)
			tag := strings.Split(field.Tag.Get("json"), ",")
			name := tag[0]
			child, ok := fields[name]
			if !ok {
				if len(tag) < 2 || tag[1] != "omitempty" {
					return invalid("missing_field", pointer+name)
				}
				continue
			}
			if err := shape(child, field.Type, pointer+name+"/"); err != nil {
				return err
			}
		}
	case reflect.Slice:
		var values []json.RawMessage
		if err := json.Unmarshal(data, &values); err != nil {
			return invalid("json", pointer)
		}
		for _, value := range values {
			if err := shape(value, t.Elem(), pointer); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkEscapedUnicode(data []byte) error {
	inString := false
	for i := 0; i < len(data); i++ {
		if data[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || data[i] != '\\' {
			continue
		}
		i++
		if i >= len(data) {
			return invalid("json", "/")
		}
		if data[i] != 'u' {
			continue
		}
		code, ok := hex4(data, i+1)
		if !ok {
			return invalid("json", "/")
		}
		i += 4
		if code >= 0xdc00 && code <= 0xdfff {
			return invalid("unicode", "/")
		}
		if code >= 0xd800 && code <= 0xdbff {
			if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
				return invalid("unicode", "/")
			}
			low, ok := hex4(data, i+3)
			if !ok || low < 0xdc00 || low > 0xdfff {
				return invalid("unicode", "/")
			}
			i += 6
		}
	}
	return nil
}

func hex4(data []byte, at int) (uint16, bool) {
	if at+4 > len(data) {
		return 0, false
	}
	var result uint16
	for _, c := range data[at : at+4] {
		result <<= 4
		switch {
		case c >= '0' && c <= '9':
			result += uint16(c - '0')
		case c >= 'a' && c <= 'f':
			result += uint16(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			result += uint16(c - 'A' + 10)
		default:
			return 0, false
		}
	}
	return result, true
}
