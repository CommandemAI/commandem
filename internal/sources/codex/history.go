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
	Truncated bool
}
type HistoryMessage struct{ Role, Text string }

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
	appendRow := func(rows *[]HistoryMessage, role, text string) {
		if (role != "user" && role != "assistant") || strings.TrimSpace(text) == "" {
			return
		}
		runes := []rune(text)
		if len(runes) > historyTextRunes {
			text = string(runes[:historyTextRunes]) + "\n[Message truncated for display]"
			h.Truncated = true
		}
		*rows = append(*rows, HistoryMessage{role, text})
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
				Content             []struct{ Type, Text string }
			}
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		p := line.Payload
		if line.Type == "response_item" && p.Type == "message" {
			var parts []string
			for _, c := range p.Content {
				if c.Type == "input_text" || c.Type == "output_text" {
					parts = append(parts, c.Text)
				}
			}
			appendRow(&responses, p.Role, strings.Join(parts, "\n"))
		} else if line.Type == "event_msg" {
			if p.Type == "user_message" {
				appendRow(&events, "user", p.Message)
			}
			if p.Type == "agent_message" {
				appendRow(&events, "assistant", p.Message)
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
