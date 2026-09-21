package codex

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// ListedSession is picker metadata, separate from graph filtering. Even a
// one-turn conversation is resumable. Reads are bounded; counts say when partial.
type ListedSession struct {
	ID                string    `json:"id"`
	Provider          string    `json:"provider"`
	Account           string    `json:"account,omitempty"`
	Title             string    `json:"title,omitempty"`
	LastActivity      time.Time `json:"last_activity"`
	Messages          int       `json:"messages"`
	MessagesTruncated bool      `json:"messages_truncated,omitempty"`
	Path              string    `json:"path"`
}

func ListSessions(workingDir string) ([]ListedSession, error) {
	return ListSessionsAt("", workingDir)
}

func ListSessionsAt(home, workingDir string) ([]ListedSession, error) {
	root, ok := sessionsRootAt(home)
	if !ok {
		return []ListedSession{}, nil
	}
	result := []ListedSession{}
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		s, ok := listFile(path, workingDir)
		if ok && !seen[s.ID] {
			result = append(result, s)
			seen[s.ID] = true
		}
		return nil
	})
	sort.Slice(result, func(i, j int) bool {
		if result[i].LastActivity.Equal(result[j].LastActivity) {
			return result[i].ID < result[j].ID
		}
		return result[i].LastActivity.After(result[j].LastActivity)
	})
	return result, err
}

func listFile(path, workingDir string) (ListedSession, bool) {
	f, err := os.Open(path)
	if err != nil {
		return ListedSession{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ListedSession{}, false
	}
	sc := bufio.NewScanner(io.LimitReader(f, historyBytes))
	sc.Buffer(make([]byte, 4096), historyBytes)
	var meta struct {
		Type    string
		Payload struct {
			ID, Cwd string
			Source  json.RawMessage
		}
	}
	if !sc.Scan() || json.Unmarshal(sc.Bytes(), &meta) != nil || meta.Type != "session_meta" || meta.Payload.ID == "" || filepath.Clean(meta.Payload.Cwd) != filepath.Clean(workingDir) {
		return ListedSession{}, false
	}
	// Internal subagent/reviewer rollouts are not user conversations.
	var source map[string]json.RawMessage
	if json.Unmarshal(meta.Payload.Source, &source) == nil && source["subagent"] != nil {
		return ListedSession{}, false
	}
	s := ListedSession{ID: meta.Payload.ID, Provider: "codex", Path: path, LastActivity: info.ModTime(), MessagesTruncated: info.Size() > historyBytes}
	var responses, events int
	var responseTitle, eventTitle string
	for sc.Scan() {
		var line struct {
			Type    string
			Payload struct {
				Type, Role, Message string
				Content             []struct{ Type, Text string }
			}
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		p := line.Payload
		var role, text string
		modern := line.Type == "response_item" && p.Type == "message"
		if modern {
			role = p.Role
			for _, part := range p.Content {
				if part.Type == "input_text" || part.Type == "output_text" {
					text += part.Text + "\n"
				}
			}
		} else if line.Type == "event_msg" {
			if p.Type == "user_message" {
				role = "user"
			}
			if p.Type == "agent_message" {
				role = "assistant"
			}
			text = p.Message
		}
		if (role != "user" && role != "assistant") || strings.TrimSpace(text) == "" {
			continue
		}
		if modern {
			responses++
			if role == "user" && responseTitle == "" {
				responseTitle = listTitle(text)
			}
		} else {
			events++
			if role == "user" && eventTitle == "" {
				eventTitle = listTitle(text)
			}
		}
	}
	s.MessagesTruncated = s.MessagesTruncated || sc.Err() != nil
	s.Messages = responses
	s.Title = trunc(responseTitle, 100)
	if responses == 0 {
		s.Messages = events
		s.Title = trunc(eventTitle, 100)
	}
	return s, s.Messages > 0
}

func listTitle(text string) string {
	text = sessiongraph.MeaningfulPrompt(text)
	if strings.HasPrefix(text, "# AGENTS.md instructions") {
		return ""
	}
	return text
}
