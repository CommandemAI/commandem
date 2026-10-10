package githubadapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

// decodeMissionReadProjection admits only the fixed scalar object selected by
// this reader's jq query. Unmarshal alone accepts duplicate/case-aliased fields
// and replaces invalid UTF-8; neither is unambiguous identity/policy evidence.
// This does not impose a schema on unprojected GitHub API resources or bindings.
func decodeMissionReadProjection(raw []byte, output any, members ...string) error {
	invalid := errors.New("Mission polling projected evidence is invalid")
	if len(raw) > cliReadOutputLimit || !utf8.Valid(raw) {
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
