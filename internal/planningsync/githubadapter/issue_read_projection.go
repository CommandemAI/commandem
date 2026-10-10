package githubadapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"unicode/utf8"
)

// decodeMissionReadProjection admits only the fixed scalar object selected by
// this reader's jq query. Unmarshal alone accepts duplicate/case-aliased fields
// and replaces invalid UTF-8; neither is unambiguous identity/policy evidence.
// This does not impose a schema on unprojected GitHub API resources or bindings.
func decodeMissionReadProjection(raw []byte, output any, members ...string) error {
	invalid := errors.New("Mission polling projected evidence is invalid")
	if len(raw) > cliReadOutputLimit || !utf8.Valid(raw) || !validMissionProjectionUnicode(raw) {
		return invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return invalid
	}
	allowed := make(map[string]bool, len(members))
	for _, member := range members {
		allowed[member] = true
	}
	seen := make(map[string]bool, len(members))
	for decoder.More() {
		token, err := decoder.Token()
		member, ok := token.(string)
		if err != nil || !ok || !allowed[member] || seen[member] {
			return invalid
		}
		seen[member] = true
		value, err := decoder.Token()
		if err != nil {
			return invalid
		}
		// All projected members are required non-null scalar fields. The final
		// typed decode enforces their respective string/bool/integer types.
		switch value.(type) {
		case string, bool, json.Number:
		default:
			return invalid
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || len(seen) != len(members) {
		return invalid
	}
	if _, err := decoder.Token(); err != io.EOF {
		return invalid
	}
	if json.Unmarshal(raw, output) != nil {
		return invalid
	}
	return nil
}

// JSON's raw UTF-8 check cannot detect unpaired UTF-16 escapes. Inspect their
// spelling before encoding/json can replace them with U+FFFD. Literal U+FFFD,
// valid pairs and escaped backslashes retain their existing interpretation.
// The decoder above remains responsible for the rest of the JSON grammar.
func validMissionProjectionUnicode(raw []byte) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inString = !inString
		} else if inString && raw[i] == '\\' {
			if i+1 >= len(raw) {
				return false
			}
			if raw[i+1] != 'u' {
				i++
				continue
			}
			if i+6 > len(raw) {
				return false
			}
			code, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
			if err != nil || (code >= 0xdc00 && code <= 0xdfff) {
				return false
			}
			if code >= 0xd800 && code <= 0xdbff {
				if i+12 > len(raw) || raw[i+6] != '\\' || raw[i+7] != 'u' {
					return false
				}
				low, err := strconv.ParseUint(string(raw[i+8:i+12]), 16, 16)
				if err != nil || low < 0xdc00 || low > 0xdfff {
					return false
				}
				i += 6
			}
			i += 5
		}
	}
	return true
}
