package codex

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// History is a bounded display tail, not the model's context. The vendor owns
// the complete thread; loading history never starts a model turn.
type History struct {
	Messages  []HistoryMessage
	Model     string
	Effort    string
	Truncated bool
}
type HistoryMessage struct {
	Role, Text string
	Details    []HistoryDetail
}
type HistoryDetail struct {
	Kind, CorrelationID, Title, Text, Output, FilePath string
	Failed                                             bool
}

const historyBytes = 8 * 1024 * 1024
const historyRows = 120
const historyTextRunes = 8000

// ReadHistory opens only the requested rollout and verifies its metadata before
// displaying it. Never choose another session by mtime or trust a filename alone.
func ReadHistory(workingDir, id string) (History, error) {
	return ReadHistoryAt("", workingDir, id)
}

func ReadHistoryAt(home, workingDir, id string) (History, error) {
	found, err := sessionPathAt(home, workingDir, id)
	if err != nil {
		return History{}, err
	}
	f, err := os.Open(found)
	if err != nil {
		return History{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return History{}, err
	}
	start := int64(0)
	if info.Size() > historyBytes {
		start = info.Size() - historyBytes
	}
	if _, err = f.Seek(start, io.SeekStart); err != nil {
		return History{}, err
	}
	r := bufio.NewReader(io.LimitReader(f, historyBytes))
	if start > 0 {
		_, _ = r.ReadString('\n')
	} // discard a partial first record
	h, err := readHistory(r)
	h.Truncated = h.Truncated || start > 0
	return h, err
}

// SessionPath returns the verified rollout path for an exact session/project
// pair. It lets read-only callers compare file revisions without parsing an
// unchanged multi-megabyte transcript.
func SessionPath(workingDir, id string) (string, bool) {
	path, err := sessionPathAt("", workingDir, id)
	return path, err == nil
}

func sessionPathAt(home, workingDir, id string) (string, error) {
	root, ok := sessionsRootAt(home)
	if !ok {
		return "", os.ErrNotExist
	}
	var found string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), "-"+id+".jsonl") {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(io.LimitReader(f, 1024*1024))
		sc.Buffer(make([]byte, 4096), 1024*1024)
		var meta struct {
			Type    string
			Payload struct{ ID, Cwd string }
		}
		valid := sc.Scan() && json.Unmarshal(sc.Bytes(), &meta) == nil && meta.Type == "session_meta" && meta.Payload.ID == id && filepath.Clean(meta.Payload.Cwd) == filepath.Clean(workingDir)
		f.Close()
		if valid {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("Codex transcript missing or belongs to another project")
	}
	return found, nil
}

func readHistory(r io.Reader) (History, error) {
	var h History
	var responses, events []HistoryMessage
	var pending []HistoryDetail
	toolIndex := map[string]int{}
	capDetail := func(text string) string {
		runes := []rune(text)
		if len(runes) > historyTextRunes {
			h.Truncated = true
			return string(runes[:historyTextRunes]) + "\n[Activity truncated for display]"
		}
		return text
	}
	appendRow := func(rows *[]HistoryMessage, role, text string, details []HistoryDetail) {
		if (role != "user" && role != "assistant") ||
			(strings.TrimSpace(text) == "" && len(details) == 0) {
			return
		}
		runes := []rune(text)
		if len(runes) > historyTextRunes {
			text = string(runes[:historyTextRunes]) + "\n[Message truncated for display]"
			h.Truncated = true
		}
		*rows = append(*rows, HistoryMessage{Role: role, Text: text, Details: details})
		if len(*rows) > historyRows {
			copy(*rows, (*rows)[1:])
			*rows = (*rows)[:historyRows]
			h.Truncated = true
		}
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), historyBytes)
	for sc.Scan() {
		var line struct {
			Type    string
			Payload struct {
				Type, Role, Message string
				Model, Effort       string
				ID                  string `json:"id"`
				CallID              string `json:"call_id"`
				Name, Input         string
				Content             []struct{ Type, Text string }
				Summary             []struct{ Type, Text string }
				Output              json.RawMessage
				ThreadSettings      struct {
					Model           string `json:"model"`
					ReasoningEffort string `json:"reasoning_effort"`
				} `json:"thread_settings"`
			}
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		p := line.Payload
		if p.Model != "" {
			h.Model = p.Model
		} else if p.ThreadSettings.Model != "" {
			h.Model = p.ThreadSettings.Model
		}
		if p.Effort != "" {
			h.Effort = p.Effort
		} else if p.ThreadSettings.ReasoningEffort != "" {
			h.Effort = p.ThreadSettings.ReasoningEffort
		}
		if line.Type == "response_item" && p.Type == "reasoning" {
			var parts []string
			for _, item := range p.Summary {
				if strings.TrimSpace(item.Text) != "" {
					parts = append(parts, item.Text)
				}
			}
			if text := capDetail(strings.Join(parts, "\n")); text != "" {
				pending = append(pending, HistoryDetail{Kind: "thinking", Title: "Thinking", Text: text})
			}
		} else if line.Type == "response_item" && p.Type == "custom_tool_call" {
			if len(pending) < historyRows {
				id := p.CallID
				if id == "" {
					id = p.ID
				}
				toolIndex[id] = len(pending)
				pending = append(pending, HistoryDetail{
					Kind: "tool", CorrelationID: id, Title: p.Name,
					Text: capDetail(p.Input),
				})
			}
		} else if line.Type == "response_item" && p.Type == "custom_tool_call_output" {
			if index, ok := toolIndex[p.CallID]; ok && index < len(pending) {
				pending[index].Output = capDetail(codexOutputText(p.Output))
			}
		} else if line.Type == "response_item" && p.Type == "message" {
			var parts []string
			for _, c := range p.Content {
				if c.Type == "input_text" || c.Type == "output_text" {
					parts = append(parts, c.Text)
				}
			}
			details := []HistoryDetail(nil)
			if p.Role == "assistant" {
				details = append(details, pending...)
				pending = nil
				toolIndex = map[string]int{}
			}
			appendRow(&responses, p.Role, strings.Join(parts, "\n"), details)
		} else if line.Type == "event_msg" {
			if p.Type == "user_message" {
				appendRow(&events, "user", p.Message, nil)
			}
			if p.Type == "agent_message" {
				appendRow(&events, "assistant", p.Message, nil)
			}
		}
	}
	// Modern rollouts include both representations. Prefer message records so
	// turns display once; older event-only files still work.
	h.Messages = responses
	if len(responses) == 0 {
		h.Messages = events
	}
	return h, sc.Err()
}

func codexOutputText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var blocks []struct{ Text string }
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, block := range blocks {
		if strings.TrimSpace(block.Text) != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n")
}
