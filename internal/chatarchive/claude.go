package chatarchive

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/secrets"
)

type claudeEnvelope struct {
	Type      string          `json:"type"`
	CWD       string          `json:"cwd"`
	SessionID string          `json:"sessionId"`
	Message   json.RawMessage `json:"message"`
}
type claudeBody struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}
type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	Input     json.RawMessage `json:"input"`
	Content   json.RawMessage `json:"content"`
}

func clipped(text string, limit int) (string, bool) {
	if len(text) <= limit {
		return text, false
	}
	for limit > 0 && !utf8.ValidString(text[:limit]) {
		limit--
	}
	return text[:limit], true
}
func safeText(text string, limit int) (string, bool) {
	text, _ = secrets.Redact(text)
	return clipped(text, limit)
}
func decodeClaude(raw []byte, scope Scope, l limits) (*Message, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	if err := uniqueJSONKeys(raw); err != nil {
		return nil, err
	}
	var envelope claudeEnvelope
	if json.Unmarshal(raw, &envelope) != nil {
		return nil, fail("malformed_record")
	}
	if envelope.CWD != "" && envelope.CWD != scope.WorkingDir {
		return nil, fail("source_scope_mismatch")
	}
	if envelope.SessionID != "" && envelope.SessionID != scope.SessionID {
		return nil, fail("source_scope_mismatch")
	}
	switch envelope.Type {
	case "progress", "file-history-snapshot", "summary", "system", "queue-operation", "last-prompt", "result", "session_meta":
		return nil, nil
	case "user", "assistant":
	default:
		return nil, fail("unsupported_record")
	}
	var body claudeBody
	if json.Unmarshal(envelope.Message, &body) != nil || body.Role != envelope.Type || len(body.Content) == 0 {
		return nil, fail("malformed_record")
	}
	row := &Message{Role: body.Role, Kind: "message"}
	var text string
	content := bytes.TrimSpace(body.Content)
	if len(content) == 0 || bytes.Equal(content, []byte("null")) {
		return nil, fail("unsupported_content")
	}
	if json.Unmarshal(body.Content, &text) != nil {
		var blocks []claudeBlock
		if json.Unmarshal(body.Content, &blocks) != nil || blocks == nil {
			return nil, fail("unsupported_content")
		}
		var parts []string
		add := func(detail Detail) {
			if len(row.Details) >= l.rowDetails {
				row.PreviewTruncated = true
				return
			}
			var truncated bool
			detail.Text, truncated = safeText(detail.Text, l.preview)
			row.PreviewTruncated = row.PreviewTruncated || truncated
			detail.CorrelationID, truncated = safeText(detail.CorrelationID, 256)
			row.PreviewTruncated = row.PreviewTruncated || truncated
			detail.Name, truncated = safeText(detail.Name, 128)
			row.PreviewTruncated = row.PreviewTruncated || truncated
			row.Details = append(row.Details, detail)
		}
		for _, block := range blocks {
			switch block.Type {
			case "text":
				parts = append(parts, block.Text)
			case "tool_use":
				add(Detail{Kind: "tool_use", CorrelationID: block.ID, Name: block.Name, Text: string(block.Input)})
			case "tool_result":
				var result string
				if bytes.Equal(bytes.TrimSpace(block.Content), []byte("null")) {
					return nil, fail("unsupported_content")
				}
				if json.Unmarshal(block.Content, &result) != nil {
					var resultBlocks []claudeBlock
					if json.Unmarshal(block.Content, &resultBlocks) != nil {
						return nil, fail("unsupported_content")
					}
					var resultParts []string
					for _, part := range resultBlocks {
						if part.Type != "text" {
							return nil, fail("unsupported_content")
						}
						resultParts = append(resultParts, part.Text)
					}
					result = strings.Join(resultParts, "\n")
				}
				add(Detail{Kind: "tool_result", CorrelationID: block.ToolUseID, Text: result})
			case "image":
				add(Detail{Kind: "image", Text: "[image]"})
			case "thinking", "redacted_thinking":
				// Never expose private reasoning, signatures or hidden reasoning payloads.
			default:
				return nil, fail("unsupported_content")
			}
		}
		text = strings.Join(parts, "\n")
	}
	if body.Role == "user" {
		text = reseed.StripLeadingGeneratedSeed(text)
	}
	row.Text, row.PreviewTruncated = clipAndRetain(text, l.preview, row.PreviewTruncated)
	if strings.TrimSpace(row.Text) == "" {
		if len(row.Details) == 0 {
			return nil, nil
		}
		row.Kind = "activity"
	}
	return row, nil
}
func clipAndRetain(text string, limit int, already bool) (string, bool) {
	safe, truncated := safeText(text, limit)
	return safe, already || truncated
}

// Repeated JSON object keys are refused, including identical repeats. Typed
// decoding alone silently chooses the last value and cannot prove one schema.
// Both nested tool input and ignored metadata are bounded by the same depth.
func uniqueJSONKeys(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value func(int, string) error
	value = func(depth int, schema string) error {
		if depth > 64 {
			return fail("json_structure_limit")
		}
		token, err := d.Token()
		if err != nil {
			return fail("malformed_record")
		}
		delimiter, compound := token.(json.Delim)
		if !compound {
			return nil
		}
		switch delimiter {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return fail("malformed_record")
				}
				text, ok := key.(string)
				if !ok {
					return fail("malformed_record")
				}
				// encoding/json struct fields accept ASCII and Unicode fold
				// aliases. Collapse only known schema fields, not opaque tool
				// input keys or unrelated future fields. Matching is bounded by
				// a constant field set rather than all previous object keys.
				identity := schemaKey(schema, text)
				if seen[identity] {
					return fail("conflicting_schema")
				}
				seen[identity] = true
				if err := value(depth+1, childSchema(schema, identity)); err != nil {
					return err
				}
			}
			end, err := d.Token()
			if err != nil || end != json.Delim('}') {
				return fail("malformed_record")
			}
		case '[':
			for d.More() {
				if err := value(depth+1, schema); err != nil {
					return err
				}
			}
			end, err := d.Token()
			if err != nil || end != json.Delim(']') {
				return fail("malformed_record")
			}
		default:
			return fail("malformed_record")
		}
		return nil
	}
	if err := value(0, "envelope"); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fail("malformed_record")
	}
	return nil
}

func schemaKey(schema, key string) string {
	var fields []string
	switch schema {
	case "envelope":
		fields = []string{"type", "cwd", "sessionId", "message"}
	case "body":
		fields = []string{"role", "content"}
	case "block":
		fields = []string{"type", "text", "id", "name", "tool_use_id", "input", "content"}
	}
	for _, field := range fields {
		if strings.EqualFold(key, field) {
			return field
		}
	}
	return key
}

func childSchema(schema, key string) string {
	switch {
	case schema == "envelope" && key == "message":
		return "body"
	case (schema == "body" || schema == "block") && key == "content":
		return "block"
	default:
		return ""
	}
}
