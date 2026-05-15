// Package claude reads Claude Code's on-disk session transcripts so
// polaris can surface "what is Claude doing across my projects" — the
// Claude-aware capability called for in the platform-ambition memory
// (track + view sessions/history from within polaris).
//
// Layout (observed): ~/.claude/projects/<encoded-working-dir>/<uuid>.jsonl
// where the encoding replaces every non-alphanumeric character in the
// absolute working_dir with '-'. Each .jsonl is one session; each line
// is an entry with a "type" (user, assistant, ai-title, ...). File
// mtime is the session's last-activity time.
package claude

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// EncodeDir maps an absolute working_dir to Claude Code's session
// directory name (non-alphanumeric -> '-').
func EncodeDir(workingDir string) string {
	return nonAlnum.ReplaceAllString(workingDir, "-")
}

// ProjectsRoot is ~/.claude/projects. Overridable via the function var
// for tests.
var ProjectsRoot = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}

// SessionDir returns the session directory for a working_dir (may not
// exist if Claude has never run there).
func SessionDir(workingDir string) string {
	root := ProjectsRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, EncodeDir(workingDir))
}

// Session is a lightweight per-session summary for list views. Counting
// + title come from a bounded head-scan so listing stays cheap even
// when transcripts are tens of MB.
type Session struct {
	ID           string    `json:"id"`
	Path         string    `json:"path"`
	Title        string    `json:"title"`
	LastActivity time.Time `json:"last_activity"`
	SizeBytes    int64     `json:"size_bytes"`
	Active       bool      `json:"active"` // mtime within ActiveWindow
}

// ActiveWindow is how recently a session must have been written to
// count as "active" (a session you're probably in right now).
var ActiveWindow = 10 * time.Minute

// ListSessions returns the sessions for a working_dir, newest first.
// Returns (nil, nil) when Claude has never run there — absence is not
// an error, it's just "no Claude history for this project".
func ListSessions(workingDir string) ([]Session, error) {
	dir := SessionDir(workingDir)
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var sessions []Session
	now := time.Now()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		s := Session{
			ID:           strings.TrimSuffix(e.Name(), ".jsonl"),
			Path:         path,
			LastActivity: info.ModTime(),
			SizeBytes:    info.Size(),
			Active:       now.Sub(info.ModTime()) <= ActiveWindow,
		}
		s.Title = sessionTitle(path)
		sessions = append(sessions, s)
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].LastActivity.After(sessions[j].LastActivity)
	})
	return sessions, nil
}

// sessionTitle derives a human label: the most recent "ai-title"
// entry's title if present, else the first user message text,
// truncated. Bounded head-scan (256KB) keeps this cheap.
func sessionTitle(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	var firstUser, lastTitle string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var read int64
	for sc.Scan() {
		line := sc.Bytes()
		read += int64(len(line))
		if read > 256*1024 {
			break
		}
		var e struct {
			Type    string `json:"type"`
			Title   string `json:"title"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &e) != nil {
			continue
		}
		switch e.Type {
		case "ai-title":
			if e.Title != "" {
				lastTitle = e.Title
			}
		case "user":
			if firstUser == "" {
				firstUser = extractText(e.Message.Content)
			}
		}
	}
	if lastTitle != "" {
		return lastTitle
	}
	return truncate(firstUser, 60)
}

// Turn is one user/assistant message for the history view.
type Turn struct {
	Role string    `json:"role"`
	Text string    `json:"text"`
	TS   time.Time `json:"ts"`
}

// Tail returns the last n user/assistant turns of a session transcript,
// oldest-first. Reads the whole file (an explicit view command, so the
// cost is acceptable).
func Tail(sessionPath string, n int) ([]Turn, error) {
	f, err := os.Open(sessionPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var turns []Turn
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var e struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			Message   struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if e.Type != "user" && e.Type != "assistant" {
			continue
		}
		text := extractText(e.Message.Content)
		if strings.TrimSpace(text) == "" {
			continue // tool-only / attachment turns aren't useful here
		}
		ts, _ := time.Parse(time.RFC3339Nano, e.Timestamp)
		turns = append(turns, Turn{Role: e.Type, Text: text, TS: ts})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if n > 0 && len(turns) > n {
		turns = turns[len(turns)-n:]
	}
	return turns, nil
}

// extractText pulls readable text out of a message content field, which
// is either a plain string or an array of typed blocks (text/tool_use/
// tool_result/...). Only text blocks contribute.
func extractText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			if b.Type == "text" && b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
