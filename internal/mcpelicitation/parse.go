package mcpelicitation

import (
	"encoding/json"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ParseParams parses mcpServer/elicitation/request params (not the JSON-RPC
// envelope). Unknown schemas remain visible, but cannot be accepted.
func ParseParams(raw json.RawMessage) (Parsed, error) {
	value, ok := decode(raw, MaxParamsBytes)
	params, object := value.(map[string]any)
	if !ok || !object {
		return Parsed{}, ErrInvalidParams
	}
	var p Parsed
	p.ThreadID, ok = text(params, "threadId", 512, true)
	if !ok || !identifier(p.ThreadID) {
		return Parsed{}, ErrInvalidParams
	}
	if turn, exists := params["turnId"]; exists && turn != nil {
		p.TurnID, ok = text(params, "turnId", 512, true)
		if !ok || !identifier(p.TurnID) {
			return Parsed{}, ErrInvalidParams
		}
	}
	p.Request.ServerName, ok = text(params, "serverName", 256, true)
	if !ok || !identifier(p.Request.ServerName) {
		return Parsed{}, ErrInvalidParams
	}
	p.Request.Mode, ok = text(params, "mode", 64, true)
	if !ok {
		return Parsed{}, ErrInvalidParams
	}
	if p.Request.Mode == "openaiForm" {
		p.Request.Mode = "openai/form"
	}
	knownMessage := p.Request.Mode == "form" || p.Request.Mode == "openai/form" || p.Request.Mode == "url"
	p.Request.Message, ok = text(params, "message", 8192, knownMessage)
	if !ok {
		return Parsed{}, ErrInvalidParams
	}
	if !knownMessage && p.Request.Message == "" {
		// User-verification carries title/description instead of message. Never
		// retain its challenge or manufacture the device-authenticated proof.
		title, titleOK := text(params, "title", 2048, false)
		description, descriptionOK := text(params, "description", 6142, false)
		if titleOK && descriptionOK {
			p.Request.Message = strings.TrimSpace(title + "\n\n" + description)
		}
		if p.Request.Message == "" {
			p.Request.Message = "This MCP server requested additional input."
		}
	}
	switch p.Request.Mode {
	case "form", "openai/form":
		// Measure the original schema bytes, not a lossy round trip.
		var parts map[string]json.RawMessage
		if json.Unmarshal(raw, &parts) != nil || len(parts["requestedSchema"]) > MaxSchemaBytes {
			p.Request.UnsupportedReason = UnsupportedSchema
			return p, nil
		}
		fields, supported := parseSchema(params["requestedSchema"])
		if !supported {
			p.Request.UnsupportedReason = UnsupportedSchema
		} else {
			p.Request.Fields = fields
		}
	case "url":
		p.Request.URL, ok = text(params, "url", 8192, true)
		p.Request.ElicitationID, object = text(params, "elicitationId", 512, true)
		if !ok || !object || !identifier(p.Request.ElicitationID) || !validURL(p.Request.URL) {
			p.Request.URL = ""
			p.Request.UnsupportedReason = UnsupportedURL
		}
	default:
		p.Request.UnsupportedReason = UnsupportedMode
	}
	return p, nil
}

func parseSchema(value any) ([]Field, bool) {
	schema, ok := value.(map[string]any)
	if !ok || !keys(schema, "type properties required additionalProperties title description $schema") || schema["type"] != "object" {
		return nil, false
	}
	for _, name := range []string{"title", "description", "$schema"} {
		if _, ok := text(schema, name, 8192, false); !ok {
			return nil, false
		}
	}
	if additional, exists := schema["additionalProperties"]; exists {
		if _, ok := additional.(bool); !ok {
			return nil, false
		}
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok || len(properties) > MaxFields {
		return nil, false
	}
	required := make(map[string]bool)
	if raw, exists := schema["required"]; exists && raw != nil {
		names, ok := raw.([]any)
		if !ok || len(names) > MaxFields {
			return nil, false
		}
		for _, rawName := range names {
			name, ok := rawName.(string)
			if _, exists := properties[name]; !ok || !exists || required[name] {
				return nil, false
			}
			required[name] = true
		}
	}
	names := make([]string, 0, len(properties))
	for name := range properties {
		if len(name) > 128 || !identifier(name) {
			return nil, false
		}
		names = append(names, name)
	}
	sort.Strings(names)
	fields := make([]Field, 0, len(names))
	choices := 0
	for _, name := range names {
		field, ok := parseField(name, properties[name])
		if !ok {
			return nil, false
		}
		field.Required = required[name]
		choices += len(field.Options)
		if choices > MaxChoices {
			return nil, false
		}
		fields = append(fields, field)
	}
	return fields, true
}

func parseField(name string, value any) (Field, bool) {
	schema, ok := value.(map[string]any)
	f := Field{Name: name}
	if !ok {
		return f, false
	}
	f.Type, ok = text(schema, "type", 16, true)
	if !ok {
		return f, false
	}
	f.Title, ok = text(schema, "title", 2048, false)
	if !ok {
		return f, false
	}
	f.Description, ok = text(schema, "description", 8192, false)
	if !ok {
		return f, false
	}
	allowed := "type title description default "
	switch f.Type {
	case "string":
		allowed += "enum enumNames oneOf minLength maxLength format"
		f.Options, f.OptionLabels, ok = options(schema)
		if !ok {
			return f, false
		}
		f.MinLength, ok = intConstraint(schema, "minLength")
		if !ok {
			return f, false
		}
		f.MaxLength, ok = intConstraint(schema, "maxLength")
		if !ok || !orderedInt(f.MinLength, f.MaxLength) {
			return f, false
		}
		f.Format, ok = text(schema, "format", 32, false)
		if !ok || !supportedFormat(f.Format) {
			return f, false
		}
	case "boolean":
	case "number", "integer":
		allowed += "minimum maximum"
		f.Minimum, ok = numberConstraint(schema, "minimum")
		if !ok {
			return f, false
		}
		f.Maximum, ok = numberConstraint(schema, "maximum")
		if !ok || (f.Minimum != nil && f.Maximum != nil && *f.Minimum > *f.Maximum) {
			return f, false
		}
	case "array":
		allowed += "items minItems maxItems uniqueItems"
		items, ok := schema["items"].(map[string]any)
		if !ok || !keys(items, "type enum enumNames oneOf anyOf") {
			return f, false
		}
		_, titled := items["anyOf"]
		if (!titled && items["type"] != "string") || (titled && !keys(items, "anyOf")) {
			return f, false
		}
		f.Options, f.OptionLabels, ok = options(items)
		if !ok || len(f.Options) == 0 {
			return f, false
		}
		if unique, exists := schema["uniqueItems"]; exists {
			if _, ok := unique.(bool); !ok {
				return f, false
			}
		}
		f.MinItems, ok = intConstraint(schema, "minItems")
		if !ok {
			return f, false
		}
		f.MaxItems, ok = intConstraint(schema, "maxItems")
		if !ok || !orderedInt(f.MinItems, f.MaxItems) {
			return f, false
		}
	default:
		return f, false
	}
	if !keys(schema, allowed) {
		return f, false
	}
	if value, exists := schema["default"]; exists && value != nil {
		if !validField(f, value) {
			return f, false
		}
		switch v := value.(type) {
		case string:
			f.DefaultText = &v
		case bool:
			f.DefaultBool = &v
		case json.Number:
			text := string(v)
			f.DefaultText = &text
		case []any:
			encoded, err := json.Marshal(v)
			if err != nil {
				return f, false
			}
			text := string(encoded)
			f.DefaultText = &text
		default:
			// Other defaults have no supported primitive wire representation.
			return f, false
		}
	}
	return f, true
}

func options(schema map[string]any) ([]string, []string, bool) {
	var values, labels []string
	if raw, exists := schema["enum"]; exists {
		items, ok := raw.([]any)
		if !ok || len(items) == 0 || len(items) > MaxChoices {
			return nil, nil, false
		}
		for _, raw := range items {
			value, ok := raw.(string)
			if !ok || len(value) > 2048 || contains(values, value) {
				return nil, nil, false
			}
			values = append(values, value)
		}
		if raw, exists := schema["enumNames"]; exists && raw != nil {
			items, ok := raw.([]any)
			if !ok || len(items) != len(values) {
				return nil, nil, false
			}
			for _, raw := range items {
				label, ok := raw.(string)
				if !ok || len(label) > 2048 {
					return nil, nil, false
				}
				labels = append(labels, label)
			}
		}
	} else if raw, exists := schema["enumNames"]; exists && raw != nil {
		return nil, nil, false
	}
	raw, titled := schema["oneOf"]
	if alternative, exists := schema["anyOf"]; exists {
		if titled {
			return nil, nil, false
		}
		raw, titled = alternative, true
	}
	if titled {
		items, ok := raw.([]any)
		if !ok || len(values) != 0 || len(items) == 0 || len(items) > MaxChoices {
			return nil, nil, false
		}
		for _, raw := range items {
			item, ok := raw.(map[string]any)
			if !ok || !keys(item, "const title") {
				return nil, nil, false
			}
			value, ok := text(item, "const", 2048, true)
			label, labelOK := text(item, "title", 2048, true)
			if !ok || !labelOK || contains(values, value) {
				return nil, nil, false
			}
			values, labels = append(values, value), append(labels, label)
		}
	}
	return values, labels, true
}

func text(object map[string]any, name string, limit int, required bool) (string, bool) {
	value, exists := object[name]
	if !exists {
		return "", !required
	}
	if value == nil && !required {
		return "", true
	}
	str, ok := value.(string)
	return str, ok && len(str) <= limit && utf8.ValidString(str)
}

func keys(object map[string]any, allowed string) bool {
	for key := range object {
		found := false
		for _, candidate := range strings.Fields(allowed) {
			if key == candidate {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func identifier(value string) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsFunc(value, unicode.IsControl)
}

func validURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && !strings.ContainsFunc(value, unicode.IsControl)
}

func intConstraint(schema map[string]any, name string) (*int, bool) {
	raw, exists := schema[name]
	if !exists || raw == nil {
		return nil, true
	}
	value, ok := raw.(json.Number)
	if !ok {
		return nil, false
	}
	n, err := strconv.ParseInt(string(value), 10, 32)
	if err != nil || n < 0 {
		return nil, false
	}
	result := int(n)
	return &result, true
}

func numberConstraint(schema map[string]any, name string) (*float64, bool) {
	raw, exists := schema[name]
	if !exists || raw == nil {
		return nil, true
	}
	value, ok := raw.(json.Number)
	if !ok {
		return nil, false
	}
	n, err := strconv.ParseFloat(string(value), 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
		return nil, false
	}
	exact, ok := exactNumber(value)
	roundTrip, roundOK := exactNumber(json.Number(strconv.FormatFloat(n, 'g', -1, 64)))
	// The wire float must not round away a requested constraint.
	return &n, ok && roundOK && exact.Cmp(roundTrip) == 0
}

func orderedInt(minimum, maximum *int) bool {
	return minimum == nil || maximum == nil || *minimum <= *maximum
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
