package watermarkhook

import (
	"encoding/json"
	"io"
	"strings"
)

// Before typed payload decoding, unknown fields/values remain opaque. Only
// these named authority/verdict fields acquire uniqueness/canonical-spelling checks.
func rejectAmbiguousPayloadSecurity(raw []byte) error {
	root, err := payloadSecurityObject(raw, []string{"hook_event_name", "tool_name", "tool_input", "tool_response", "toolCall"}, true)
	if err != nil {
		return err
	}
	if input, ok := root["tool_input"]; ok {
		if _, err = payloadSecurityObject(input, []string{"file_path", "notebook_path", "command"}, true); err != nil {
			return err
		}
	}
	if call, ok := root["toolCall"]; ok {
		// Antigravity shape: guard the name and the target path against
		// duplicate or case-aliased keys before typed decoding.
		inner, err := payloadSecurityObject(call, []string{"name", "args"}, true)
		if err != nil {
			return err
		}
		if args, ok := inner["args"]; ok {
			if _, err = payloadSecurityObject(args, []string{"TargetFile"}, true); err != nil {
				return err
			}
		}
	}
	// A bare-string response (Codex apply_patch) carries no verdict fields to
	// protect; only an object is checked for duplicate verdict keys.
	if response, ok := root["tool_response"]; ok && strings.HasPrefix(strings.TrimSpace(string(response)), "{") {
		// Map-backed verdict flags do not have Go's case-fold struct aliasing.
		// Protect duplicates of these exact keys; retain unrelated case-distinct
		// response metadata. Existing targetFor retains its denial semantics.
		if _, err = payloadSecurityObject(response, []string{"is_error", "isError", "error", "success", "ok"}, false); err != nil {
			return err
		}
	}
	return nil
}

// Decode only direct field names in one known wire object. Decode RawMessage
// validates/skips each value using the same encoding/json syntax/nesting limit
// as the existing decoder; it does not recursively interpret ignored metadata.
// There is no new whole-payload depth/token policy beyond the existing1MiB cap.
func payloadSecurityObject(raw []byte, known []string, structAliases bool) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	begin, err := decoder.Token()
	if err != nil || begin != json.Delim('{') {
		return nil, ErrUnavailable
	}
	selected := make(map[string]json.RawMessage, len(known))
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, ErrUnavailable
		}
		key, ok := token.(string)
		if !ok {
			return nil, ErrUnavailable
		}
		isKnown := false
		for _, canonical := range known {
			if key == canonical {
				isKnown = true
			}
			if structAliases && key != canonical && strings.EqualFold(key, canonical) {
				return nil, ErrUnavailable
			}
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return nil, ErrUnavailable
		}
		if isKnown {
			if _, duplicate := selected[key]; duplicate {
				return nil, ErrUnavailable
			}
			selected[key] = value
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') || decoder.Decode(new(any)) != io.EOF {
		return nil, ErrUnavailable
	}
	return selected, nil
}
