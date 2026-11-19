// Package antigravity reads the display transcript the Antigravity CLI (agy)
// keeps for each conversation. It is read-only: it never writes agy's files and
// never opens its SQLite store. The JSONL transcript under
// <home>/.gemini/antigravity-cli/brain/<id>/.system_generated/logs/ carries one
// record per step, which is all history replay and turn-finished detection need.
package antigravity

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const transcriptBytes = 16 * 1024 * 1024

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{7,63}$`)

// HistoryMessage is one visible turn. Timestamp is the record's own time.
type HistoryMessage struct {
	Role, Text, Timestamp string
}

// History is the visible conversation plus whether the last turn completed.
type History struct {
	Messages  []HistoryMessage
	Truncated bool
	// Finished is true when the newest record is a completed model answer with
	// no pending tool call, so no turn is in flight. False for an empty or
	// unreadable store, a trailing user message, or a trailing tool step.
	Finished bool
	// Errored is true when the newest step is an error record (a provider or
	// capacity failure), which says nothing about whether work was cut off.
	Errored bool
	// LastActivity is the newest record time (RFC3339), empty when unknown.
	LastActivity string
}

type record struct {
	Type      string          `json:"type"`
	Status    string          `json:"status"`
	CreatedAt string          `json:"created_at"`
	Content   string          `json:"content"`
	ToolCalls json.RawMessage `json:"tool_calls"`
}

func root(profileHome string) (string, bool) {
	home := profileHome
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		home = h
	}
	return filepath.Join(home, ".gemini", "antigravity-cli"), true
}

// TranscriptPath is the exact file for a conversation id, or "" for an id that
// is not a plain identifier.
func TranscriptPath(profileHome, id string) string {
	r, ok := root(profileHome)
	if !ok || !idPattern.MatchString(id) {
		return ""
	}
	return filepath.Join(r, "brain", id, ".system_generated", "logs", "transcript.jsonl")
}

// ReadHistoryAt reads the conversation `id`. os.ErrNotExist means agy kept no
// transcript for it.
func ReadHistoryAt(profileHome, id string) (History, error) {
	path := TranscriptPath(profileHome, id)
	if path == "" {
		return History{}, os.ErrNotExist
	}
	f, err := os.Open(path)
	if err != nil {
		return History{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return History{}, err
	}
	var h History
	if info.Size() > transcriptBytes {
		// Bounded tail; the first line after the cut may be partial and is dropped.
		if _, err := f.Seek(info.Size()-transcriptBytes, io.SeekStart); err != nil {
			return History{}, err
		}
		h.Truncated = true
	}
	r := bufio.NewReaderSize(f, 1<<20)
	if h.Truncated {
		if _, err := r.ReadBytes('\n'); err != nil {
			return h, nil
		}
	}
	var last record
	seen := false
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var rec record
			if json.Unmarshal(line, &rec) == nil && rec.Type != "" {
				apply(&h, rec, &last, &seen)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return h, err
		}
	}
	h.Finished = seen && last.Type == "PLANNER_RESPONSE" && last.Status == "DONE" &&
		strings.TrimSpace(last.Content) != "" && !hasToolCalls(last.ToolCalls)
	h.Errored = seen && (last.Type == "ERROR_MESSAGE" || last.Status == "ERROR")
	if seen {
		h.LastActivity = last.CreatedAt
	}
	return h, nil
}

func hasToolCalls(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && string(t) != "null" && string(t) != "[]"
}

func apply(h *History, rec record, last *record, seen *bool) {
	switch rec.Type {
	case "USER_INPUT", "PLANNER_RESPONSE", "GENERIC", "ERROR_MESSAGE":
		// These move "what happened last"; only two kinds are displayed. System
		// notes can land at any point and say nothing about the turn.
		*last, *seen = rec, true
	}
	switch rec.Type {
	case "USER_INPUT":
		if text := userText(rec.Content); text != "" {
			h.Messages = append(h.Messages, HistoryMessage{Role: "user", Text: text, Timestamp: rec.CreatedAt})
		}
	case "PLANNER_RESPONSE":
		if hasToolCalls(rec.ToolCalls) {
			return
		}
		if text := strings.TrimSpace(rec.Content); text != "" {
			h.Messages = append(h.Messages, HistoryMessage{Role: "assistant", Text: text, Timestamp: rec.CreatedAt})
		}
	}
}

// userText strips agy's request envelope, keeping the owner's own words.
func userText(content string) string {
	const open, closing = "<USER_REQUEST>", "</USER_REQUEST>"
	if i := strings.Index(content, open); i >= 0 {
		rest := content[i+len(open):]
		if j := strings.Index(rest, closing); j >= 0 {
			rest = rest[:j]
		}
		return strings.TrimSpace(rest)
	}
	return strings.TrimSpace(content)
}
