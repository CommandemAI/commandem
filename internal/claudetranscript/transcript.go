// Package claudetranscript parses a Claude session .jsonl into user and
// assistant turns plus bounded, secret-redacted tool activity. It is the pure
// parsing seam shared by the web chat and the squadron member message view.
package claudetranscript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/secrets"
)

type (
	Message = contract.ChatMessage
	Detail  = contract.ChatDetail
)

// Snapshot is one parsed transcript. Truncated is true when the file held more
// history than the tail cap read.
type Snapshot struct {
	Messages  []Message
	Model     string
	Effort    string
	Truncated bool
}

// VisibleHistoryText drops generated seed text from a user turn.
func VisibleHistoryText(role, text string) (string, bool) {
	if strings.EqualFold(role, "user") {
		text = reseed.StripLeadingGeneratedSeed(text)
		if strings.TrimSpace(text) == "" {
			return "", false
		}
	}
	return text, true
}

// Read parses the transcript at path (the newest 16 MiB tail).
func Read(path string) (Snapshot, error) {
	f, err := os.Open(path)
	if err != nil {
		return Snapshot{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Snapshot{}, err
	}
	const transcriptTailBytes = int64(16 * 1024 * 1024)
	start := int64(0)
	if info.Size() > transcriptTailBytes {
		start = info.Size() - transcriptTailBytes
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return Snapshot{}, err
		}
	}
	reader := bufio.NewReader(io.LimitReader(f, transcriptTailBytes))
	if start > 0 {
		_, _ = reader.ReadString('\n')
	}
	var snapshot Snapshot
	var out []Message
	type detailLocation struct{ message, detail int }
	toolLocations := map[string]detailLocation{}
	appendAssistant := func(text string, details []Detail, ts time.Time) {
		if strings.TrimSpace(text) == "" && len(details) == 0 {
			return
		}
		index := len(out) - 1
		if index < 0 || out[index].Role != "assistant" {
			out = append(out, Message{Role: "assistant", TS: ts})
			index = len(out) - 1
		}
		if strings.TrimSpace(text) != "" {
			if out[index].Text != "" {
				out[index].Text += "\n"
			}
			out[index].Text += text
		}
		base := len(out[index].Details)
		out[index].Details = append(out[index].Details, details...)
		for offset, detail := range details {
			if detail.Kind == "tool" && detail.CorrelationID != "" {
				toolLocations[detail.CorrelationID] = detailLocation{index, base + offset}
			}
		}
	}
	sc := bufio.NewScanner(reader)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		var line struct {
			Type    string    `json:"type"`
			Ts      time.Time `json:"timestamp"`
			Effort  string    `json:"effort"`
			Message struct {
				Role    string          `json:"role"`
				Model   string          `json:"model"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			continue // torn / non-JSON line
		}
		if line.Type != "user" && line.Type != "assistant" {
			continue
		}
		role := line.Message.Role
		if role == "" {
			role = line.Type
		}
		text, details, results := claudeTranscriptContent(line.Message.Content)
		for id, result := range results {
			if location, ok := toolLocations[id]; ok && location.message < len(out) &&
				location.detail < len(out[location.message].Details) {
				out[location.message].Details[location.detail].Output = result.output
				out[location.message].Details[location.detail].Failed = result.failed
			}
		}
		switch role {
		case "assistant":
			if line.Message.Model != "" {
				snapshot.Model = line.Message.Model
			}
			if line.Effort != "" {
				snapshot.Effort = line.Effort
			}
			appendAssistant(text, details, line.Ts)
		case "user":
			if text, visible := VisibleHistoryText(role, text); visible {
				out = append(out, Message{Role: "user", Text: text, TS: line.Ts})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return Snapshot{}, err
	}
	snapshot.Messages = out
	snapshot.Truncated = start > 0
	return snapshot, nil
}

type claudeToolResult struct {
	output string
	failed bool
}

const webActivityRunes = 8000

func claudeTranscriptContent(raw json.RawMessage) (string, []Detail, map[string]claudeToolResult) {
	results := map[string]claudeToolResult{}
	if len(raw) == 0 {
		return "", nil, results
	}
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return plain, nil, results
	}
	var blocks []struct {
		Type, Text, Thinking, Name string
		ID                         string `json:"id"`
		ToolUseID                  string `json:"tool_use_id"`
		Input, Content             json.RawMessage
		IsError                    bool `json:"is_error"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return "", nil, results
	}
	var text []string
	var details []Detail
	for _, block := range blocks {
		switch block.Type {
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				text = append(text, block.Text)
			}
		case "thinking":
			value := block.Thinking
			if value == "" {
				value = block.Text
			}
			value = redactAndCapWebActivity(value)
			if value != "" {
				details = append(details, Detail{Kind: "thinking", Title: "Thinking", Text: value})
			}
		case "tool_use":
			input := redactAndCapWebActivity(compactJSON(block.Input))
			path := redactAndCapWebActivity(jsonStringField(block.Input, "file_path", "path"))
			details = append(details, Detail{
				Kind: "tool", CorrelationID: block.ID, Title: fallbackString(block.Name, "Tool"),
				Text: input, FilePath: path,
			})
		case "tool_result":
			results[block.ToolUseID] = claudeToolResult{
				output: redactAndCapWebActivity(extractText(block.Content)),
				failed: block.IsError,
			}
		}
	}
	return strings.Join(text, "\n"), details, results
}

func redactAndCapWebActivity(value string) string {
	value, _ = secrets.Redact(value)
	runes := []rune(value)
	if len(runes) > webActivityRunes {
		return string(runes[:webActivityRunes]) + "\n[Activity truncated for display]"
	}
	return value
}

func compactJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) == nil {
		return compact.String()
	}
	return ""
}

func jsonStringField(raw json.RawMessage, keys ...string) string {
	var values map[string]any
	if json.Unmarshal(raw, &values) != nil {
		return ""
	}
	for _, key := range keys {
		if value, ok := values[key].(string); ok {
			return value
		}
	}
	return ""
}

func fallbackString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// extractText pulls the concatenated text from a claude content field, which is
// either a plain string or an array of {type:"text",text:...} blocks.
func extractText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, bl := range blocks {
		if bl.Type == "text" && bl.Text != "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(bl.Text)
		}
	}
	return b.String()
}
