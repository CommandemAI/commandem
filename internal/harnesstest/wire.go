package harnesstest

import (
	"encoding/json"
	"strings"
)

// WireCall is one tool call as the server sent it, parsed without any product
// code. A fragment continues the current call at its index unless it carries a
// different non-empty id, which starts a new call.
type WireCall struct {
	Request int
	Index   int
	ID      string
	Name    string
	Args    string // concatenated string arguments, or the raw JSON of an object
	Object  bool   // arguments arrived as a JSON object, not a string
}

// ParseWireCalls extracts the tool calls from the exact bytes of one SSE reply.
func ParseWireCalls(request int, sent []byte) []WireCall {
	var out []WireCall
	cur := map[int]int{} // index -> position in out
	for _, line := range strings.Split(string(sent), "\n") {
		data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			continue
		}
		var c map[string]any
		if json.Unmarshal([]byte(data), &c) != nil {
			continue
		}
		choices, _ := c["choices"].([]any)
		for _, ch := range choices {
			cm, _ := ch.(map[string]any)
			delta, _ := cm["delta"].(map[string]any)
			tcs, _ := delta["tool_calls"].([]any)
			for _, raw := range tcs {
				tc, _ := raw.(map[string]any)
				idx := 0
				if f, ok := tc["index"].(float64); ok {
					idx = int(f)
				}
				id, _ := tc["id"].(string)
				fn, _ := tc["function"].(map[string]any)
				name, _ := fn["name"].(string)
				pos, seen := cur[idx]
				if !seen || (id != "" && out[pos].ID != "" && id != out[pos].ID) {
					out = append(out, WireCall{Request: request, Index: idx})
					pos = len(out) - 1
					cur[idx] = pos
				}
				call := &out[pos]
				if id != "" {
					call.ID = id
				}
				if name != "" && call.Name == "" {
					call.Name = name
				}
				switch a := fn["arguments"].(type) {
				case string:
					call.Args += a
				case nil:
				default:
					b, _ := json.Marshal(a)
					call.Args += string(b)
					call.Object = true
				}
			}
		}
	}
	return out
}

// WireToolNames returns the names of the tool schemas in a request body.
func WireToolNames(req map[string]any) []string {
	var names []string
	tools, _ := req["tools"].([]any)
	for _, t := range tools {
		tm, _ := t.(map[string]any)
		fn, _ := tm["function"].(map[string]any)
		if n, ok := fn["name"].(string); ok {
			names = append(names, n)
		}
	}
	return names
}

// WireMessages returns the messages array of a request body.
func WireMessages(req map[string]any) []map[string]any {
	var out []map[string]any
	ms, _ := req["messages"].([]any)
	for _, m := range ms {
		if mm, ok := m.(map[string]any); ok {
			out = append(out, mm)
		}
	}
	return out
}

// MessageText returns the text content of a wire message.
func MessageText(m map[string]any) string {
	s, _ := m["content"].(string)
	return s
}
