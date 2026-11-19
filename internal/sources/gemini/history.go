package gemini

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

const transcriptBytes = 16 * 1024 * 1024

type HistoryMessage struct {
	Role, Text   string
	Timestamp    string
	Details      []sessiongraph.ActivityDetail
	EarlierSteps int
}
type History struct {
	Messages  []HistoryMessage
	Truncated bool
}
type ListedSession struct {
	ID                string `json:"id"`
	Provider          string `json:"provider"`
	Account           string `json:"account,omitempty"`
	Title             string `json:"title"`
	LastActivity      string `json:"last_activity"`
	Messages          int    `json:"messages"`
	MessagesTruncated bool   `json:"messages_truncated,omitempty"`
	Path              string `json:"path"`
}
type diskMessage struct {
	Timestamp json.RawMessage                         `json:"timestamp"`
	ID        string                                  `json:"id"`
	Type      string                                  `json:"type"`
	Content   json.RawMessage                         `json:"content"`
	Thoughts  []struct{ Subject, Description string } `json:"thoughts"`
	ToolCalls []struct {
		ID, Name string
		Args     json.RawMessage `json:"args"`
		Result   []struct {
			FunctionResponse struct {
				ID, Name string
				Response json.RawMessage
			} `json:"functionResponse"`
		} `json:"result"`
	} `json:"toolCalls"`
}
type transcript struct {
	ID          string
	Kind        string
	Summary     string
	LastUpdated string
	Messages    []diskMessage
	Truncated   bool
}

// Fold 0.58 append/update/rewind records and older full JSON or $set snapshots.
// Reads are bounded; incomplete display data never changes the vendor session.
func readTranscript(path string) (transcript, error) {
	f, err := os.Open(path)
	if err != nil {
		return transcript{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, transcriptBytes+1))
	if err != nil {
		return transcript{}, err
	}
	t := transcript{Truncated: len(data) > transcriptBytes}
	if t.Truncated {
		data = data[:transcriptBytes]
		if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
			data = data[:i]
		}
	}
	apply := func(raw []byte) {
		var r struct {
			SessionID   string          `json:"sessionId"`
			Kind        string          `json:"kind"`
			Summary     string          `json:"summary"`
			LastUpdated string          `json:"lastUpdated"`
			Messages    []diskMessage   `json:"messages"`
			Set         json.RawMessage `json:"$set"`
			Rewind      *string         `json:"$rewindTo"`
			diskMessage
		}
		if json.Unmarshal(raw, &r) != nil {
			t.Truncated = true
			return
		}
		if len(r.Set) > 0 {
			if json.Unmarshal(r.Set, &r) != nil {
				t.Truncated = true
				return
			}
		}
		if r.SessionID != "" {
			t.ID = r.SessionID
		}
		if r.Kind != "" {
			t.Kind = r.Kind
		}
		if r.Summary != "" {
			t.Summary = r.Summary
		}
		if r.LastUpdated != "" {
			t.LastUpdated = r.LastUpdated
		}
		if r.Messages != nil {
			t.Messages = r.Messages
		}
		if r.Rewind != nil {
			n := 0
			for i, m := range t.Messages {
				if m.ID == *r.Rewind {
					n = i
					break
				}
			}
			t.Messages = t.Messages[:n]
		}
		if r.ID != "" && r.Type != "" {
			for i, m := range t.Messages {
				if m.ID == r.ID {
					t.Messages[i] = r.diskMessage
					return
				}
			}
			t.Messages = append(t.Messages, r.diskMessage)
		}
	}
	if strings.HasSuffix(path, ".json") {
		apply(data)
	} else {
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 4096), transcriptBytes)
		for sc.Scan() {
			if len(bytes.TrimSpace(sc.Bytes())) > 0 {
				apply(sc.Bytes())
			}
		}
		if sc.Err() != nil {
			t.Truncated = true
		}
	}
	if t.ID == "" {
		return t, fmt.Errorf("Gemini transcript has no session ID")
	}
	return t, nil
}

// isIgnoredGeminiUserContent mirrors gemini-cli 0.59.0's own
// isIgnoredUserContent (chunk-YSBB75DZ.js): a user turn starting with one of
// these markers carries no resumable content in Gemini's OWN definition.
// SessionSelector.listSessions()/findSession() -- shared verbatim by the
// headless `--resume` flag and the ACP `session/load` method
// (gemini-LLTPU73C.js:15986-15994 both route through SessionSelector) --
// excludes a session whose only "user" message matches this from its own
// candidate pool entirely. displayMessage must agree, or Commandem can list
// or resume a session Gemini's own CLI can never load (the "missing
// transcript" mechanism: mission m-ac920c5c task t-e7e59015).
func isIgnoredGeminiUserContent(trimmed string) bool {
	return trimmed == "" || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "?") ||
		strings.HasPrefix(trimmed, "<session_context>") || strings.HasPrefix(trimmed, "<hook_context>")
}

func displayMessage(m diskMessage) (HistoryMessage, bool) {
	role := ""
	switch m.Type {
	case "user":
		role = "user"
	case "gemini", "model":
		role = "assistant"
	default:
		return HistoryMessage{}, false
	}
	var text string
	if json.Unmarshal(m.Content, &text) != nil {
		var parts []struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(m.Content, &parts) != nil {
			return HistoryMessage{}, false
		}
		for _, p := range parts {
			text += p.Text
		}
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return HistoryMessage{}, false
	}
	if role == "user" && isIgnoredGeminiUserContent(trimmed) {
		return HistoryMessage{}, false
	}
	return HistoryMessage{Role: role, Text: text}, true
}
func transcriptPaths(workingDir string) ([]string, error) { return transcriptPathsAt("", workingDir) }

func transcriptPathsAt(profileHome, workingDir string) ([]string, error) {
	root, ok := geminiHomeAt(profileHome)
	if !ok {
		return nil, nil
	}
	proj := projectDir(root, workingDir)
	if proj == "" {
		return nil, nil
	}
	dir := filepath.Join(root, "tmp", proj, "chats")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), "session-") && (strings.HasSuffix(e.Name(), ".jsonl") || strings.HasSuffix(e.Name(), ".json")) {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	return paths, nil
}
func ListSessions(workingDir string) ([]ListedSession, error) { return ListSessionsAt("", workingDir) }

func ListSessionsAt(profileHome, workingDir string) ([]ListedSession, error) {
	paths, err := transcriptPathsAt(profileHome, workingDir)
	if err != nil {
		return nil, err
	}
	out := []ListedSession{}
	byID := map[string]ListedSession{}
	for _, path := range paths {
		t, err := readTranscript(path)
		if err != nil || t.Kind == "subagent" {
			continue
		}
		s := ListedSession{ID: t.ID, Provider: "gemini", Path: path, MessagesTruncated: t.Truncated}
		if info, err := os.Stat(path); err == nil {
			s.LastActivity = info.ModTime().UTC().Format(time.RFC3339Nano)
		}
		if updated, err := time.Parse(time.RFC3339Nano, t.LastUpdated); err == nil {
			s.LastActivity = updated.UTC().Format(time.RFC3339Nano)
		}
		s.Title = trunc(t.Summary, 80)
		for _, m := range t.Messages {
			d, ok := displayMessage(m)
			if !ok {
				continue
			}
			s.Messages++
			if s.Title == "" && d.Role == "user" {
				s.Title = trunc(d.Text, 80)
			}
		}
		if s.Messages == 0 {
			continue
		}
		if old, ok := byID[s.ID]; !ok || sessionTime(old.LastActivity).Before(sessionTime(s.LastActivity)) {
			byID[s.ID] = s
		}
	}
	for _, s := range byID {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastActivity == out[j].LastActivity {
			return out[i].ID < out[j].ID
		}
		return sessionTime(out[i].LastActivity).After(sessionTime(out[j].LastActivity))
	})
	return out, nil
}
func ReadHistory(workingDir, id string) (History, error) { return ReadHistoryAt("", workingDir, id) }

func ReadHistoryAt(profileHome, workingDir, id string) (History, error) {
	if id == "" {
		return History{}, os.ErrNotExist
	}
	sessions, err := ListSessionsAt(profileHome, workingDir)
	if err != nil {
		return History{}, err
	}
	for _, s := range sessions {
		if s.ID != id {
			continue
		}
		t, err := readTranscript(s.Path)
		if err != nil {
			return History{}, err
		}
		if t.ID != id {
			return History{}, os.ErrNotExist
		}
		h := History{Truncated: t.Truncated}
		var pending sessiongraph.ActivityWindow
		flush := func(text, timestamp string) {
			h.Messages = append(h.Messages, HistoryMessage{Role: "assistant", Text: text, Timestamp: timestamp, Details: pending.Details, EarlierSteps: pending.EarlierSteps})
			h.Truncated = h.Truncated || pending.Truncated
			pending = sessiongraph.ActivityWindow{}
		}
		for _, m := range t.Messages {
			if m.Type == "gemini" || m.Type == "model" {
				for _, thought := range m.Thoughts {
					text := strings.TrimSpace(strings.Join([]string{thought.Subject, thought.Description}, "\n"))
					pending.Add(sessiongraph.ActivityDetail{Kind: "thinking", Title: "Reasoning", Text: text})
				}
				for _, call := range m.ToolCalls {
					pending.Add(sessiongraph.ActivityDetail{Kind: "tool", CorrelationID: call.ID, Title: call.Name, Text: string(call.Args)})
					for _, result := range call.Result {
						response := result.FunctionResponse
						if response.ID != "" && response.ID != call.ID {
							continue
						}
						if response.Name != "" && response.Name != call.Name {
							continue
						}
						var output struct {
							Output json.RawMessage `json:"output"`
							Error  json.RawMessage `json:"error"`
						}
						if json.Unmarshal(response.Response, &output) != nil {
							continue
						}
						value, failed := output.Output, false
						if len(output.Error) > 0 && string(output.Error) != "null" {
							value, failed = output.Error, true
						}
						var text string
						if json.Unmarshal(value, &text) != nil {
							text = string(value)
						}
						pending.ToolOutput(call.ID, text, failed)
					}
				}
			}
			d, ok := displayMessage(m)
			if !ok {
				continue
			}
			r := []rune(d.Text)
			if len(r) > 8000 {
				d.Text = string(r[:8000]) + "\n[display truncated]"
				h.Truncated = true
			}
			var timestamp string
			if json.Unmarshal(m.Timestamp, &timestamp) == nil && !sessionTime(timestamp).IsZero() {
				d.Timestamp = timestamp
			}
			if d.Role == "assistant" {
				flush(d.Text, d.Timestamp)
			} else {
				if len(pending.Details) > 0 {
					flush("", "")
				}
				h.Messages = append(h.Messages, d)
			}
		}
		if len(pending.Details) > 0 {
			flush("", "")
		}
		if len(h.Messages) > 120 {
			h.Messages = h.Messages[len(h.Messages)-120:]
			h.Truncated = true
		}
		return h, nil
	}
	return History{}, os.ErrNotExist
}

func sessionTime(value string) time.Time { t, _ := time.Parse(time.RFC3339Nano, value); return t }
