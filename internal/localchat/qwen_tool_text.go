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

// qwenToolTextStream releases ordinary deltas immediately and holds at most
// one possible trailing block. A block must start on its own line.
type qwenToolTextStream struct {
	pending   string
	lineText  bool
	candidate bool
	disabled  bool
}

func (s *qwenToolTextStream) feed(text string) string {
	if s.disabled {
		return text
	}
	text = s.pending + text
	s.pending = ""
	if s.candidate {
		if len(text) <= qwenToolTextLimit {
			s.pending = text
			return ""
		}
		s.disabled = true
		return text
	}
	// Hold a possible opening tag even when it straddles SSE chunks.
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\n':
			s.lineText = false
		case ' ', '\t', '\r':
		case '<':
			for _, tag := range []string{"<tool_call>", "<function="} {
				if strings.HasPrefix(text[i:], tag) {
					if s.lineText || len(text)-i > qwenToolTextLimit {
						s.disabled = true
						return text
					}
					s.candidate = true
					s.pending = text[i:]
					return text[:i]
				}
				if strings.HasPrefix(tag, text[i:]) {
					s.pending = text[i:]
					return text[:i]
				}
			}
			s.lineText = true
		default:
			s.lineText = true
		}
	}
	return text
}

// qwenToolTextCall accepts one final block in Qwen's tagged text dialect.
// Some servers omit the opening wrapper and some omit both wrapper tags.
func qwenToolTextCall(text string) (ToolCall, bool) {
	body, opened := strings.CutPrefix(strings.TrimSpace(text), "<tool_call>")
	body, closed := strings.CutSuffix(strings.TrimSpace(body), "</tool_call>")
	if opened && !closed || strings.Count(body, "<function=") != 1 {
		return ToolCall{}, false
	}
	body, ok := strings.CutSuffix(strings.TrimSpace(body), "</function>")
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
				value = strings.TrimPrefix(strings.TrimPrefix(value, "\r\n"), "\n")
				args[tag] = strings.TrimSuffix(strings.TrimSuffix(value, "\r\n"), "\n")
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
