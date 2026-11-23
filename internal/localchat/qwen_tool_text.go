package localchat

import (
	"encoding/json"
	"strconv"
	"strings"
)

const qwenToolTextLimit = 8 << 10

func qwenToolTextModel(model string) bool {
	family, _, _ := strings.Cut(strings.ToLower(model), ":")
	return family == "qwen3-coder"
}

func qwenToolTextPrefix(text string) bool {
	text = strings.TrimLeft(text, " \t\r\n")
	for _, prefix := range []string{"<tool_call>", "<function="} {
		if strings.HasPrefix(text, prefix) || strings.HasPrefix(prefix, text) {
			return true
		}
	}
	return false
}

// qwenToolTextCall accepts one standalone call in Qwen's tagged text dialect.
// The observed server output can omit the opening tool_call tag. The exact
// closing tags, known schema, and full message boundary still have to match.
func qwenToolTextCall(text string) (ToolCall, bool) {
	body := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "<tool_call>"))
	body, ok := strings.CutSuffix(body, "</tool_call>")
	if !ok {
		return ToolCall{}, false
	}
	body, ok = strings.CutSuffix(strings.TrimSpace(body), "</function>")
	if !ok {
		return ToolCall{}, false
	}
	body, ok = strings.CutPrefix(body, "<function=")
	if !ok {
		return ToolCall{}, false
	}
	name, body, ok := strings.Cut(body, ">")
	if !ok {
		return ToolCall{}, false
	}
	for _, tool := range localToolSpecs {
		function := tool["function"].(map[string]any)
		if function["name"] != name {
			continue
		}
		schema := function["parameters"].(map[string]any)
		properties := schema["properties"].(map[string]any)
		args := make(map[string]any, len(properties))
		body = strings.TrimSpace(body)
		for body != "" {
			var tag, value string
			body, ok = strings.CutPrefix(body, "<parameter=")
			if !ok {
				return ToolCall{}, false
			}
			tag, body, ok = strings.Cut(body, ">")
			if !ok {
				return ToolCall{}, false
			}
			property, known := properties[tag]
			if !known || args[tag] != nil {
				return ToolCall{}, false
			}
			value, body, ok = strings.Cut(body, "</parameter>")
			if !ok {
				return ToolCall{}, false
			}
			if property.(map[string]string)["type"] == "integer" {
				number, err := strconv.Atoi(strings.TrimSpace(value))
				if err != nil {
					return ToolCall{}, false
				}
				args[tag] = number
			} else {
				args[tag] = value
			}
			body = strings.TrimSpace(body)
		}
		for _, required := range schema["required"].([]string) {
			if args[required] == nil {
				return ToolCall{}, false
			}
		}
		raw, err := json.Marshal(args)
		return ToolCall{Name: name, Arguments: string(raw)}, err == nil
	}
	return ToolCall{}, false
}
