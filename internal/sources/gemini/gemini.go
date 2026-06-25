// Package gemini reads Gemini CLI coding sessions for the cross-agent session
// graph. Gemini stores transcripts at ~/.gemini/tmp/<project>/chats/
// session-*.jsonl and maps each <project> dir to a real cwd via
// ~/.gemini/history/<project>/.project_root. The transcript is event-sourced:
// each `{"$set":{"messages":[...]}}` line is a full snapshot, so the LAST one
// holds the complete message list. We extract the neutral SessionData the graph
// engine consumes. EXTERNAL contract (Gemini's on-disk format); re-verify on a
// Gemini CLI upgrade.
package gemini

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/sessiongraph"
)

func geminiHome() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	g := filepath.Join(home, ".gemini")
	if info, err := os.Stat(g); err != nil || !info.IsDir() {
		return "", false
	}
	return g, true
}

// projectDir returns the gemini <project> name whose .project_root resolves to
// workingDir, by scanning ~/.gemini/history/*/.project_root.
func projectDir(geminiRoot, workingDir string) string {
	want := filepath.Clean(workingDir)
	entries, err := os.ReadDir(filepath.Join(geminiRoot, "history"))
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(geminiRoot, "history", e.Name(), ".project_root"))
		if err != nil {
			continue
		}
		if filepath.Clean(strings.TrimSpace(string(b))) == want {
			return e.Name()
		}
	}
	return ""
}

// Sessions returns the Gemini sessions for workingDir as graph-ready
// SessionData (Source="gemini"). Missing gemini install / no matching project
// -> nil.
func Sessions(workingDir string) ([]sessiongraph.SessionData, error) {
	root, ok := geminiHome()
	if !ok {
		return nil, nil
	}
	proj := projectDir(root, workingDir)
	if proj == "" {
		return nil, nil
	}
	chats := filepath.Join(root, "tmp", proj, "chats")
	entries, err := os.ReadDir(chats)
	if err != nil {
		return nil, nil
	}
	var out []sessiongraph.SessionData
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "session-") || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		if sd, ok := parseFile(filepath.Join(chats, e.Name())); ok {
			out = append(out, sd)
		}
	}
	return out, nil
}

// geminiMessage is one entry in a $set.messages snapshot.
type geminiMessage struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"` // "user" | "gemini"/"model" | "..."
	Content   []struct {
		Text string `json:"text"`
	} `json:"content"`
}

func parseFile(path string) (sessiongraph.SessionData, bool) {
	f, err := os.Open(path)
	if err != nil {
		return sessiongraph.SessionData{}, false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

	sd := sessiongraph.SessionData{Source: "gemini"}
	var latest []geminiMessage

	for sc.Scan() {
		var meta struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(sc.Bytes(), &meta) == nil && meta.SessionID != "" {
			sd.ID = meta.SessionID
		}
		var upd struct {
			Set struct {
				Messages []geminiMessage `json:"messages"`
			} `json:"$set"`
		}
		if json.Unmarshal(sc.Bytes(), &upd) == nil && upd.Set.Messages != nil {
			latest = upd.Set.Messages // event-sourced: keep the newest snapshot
		}
	}

	if sd.ID == "" {
		sd.ID = strings.TrimSuffix(filepath.Base(path), ".jsonl")
	}
	var firstUser string
	turns := 0
	for _, m := range latest {
		t := strings.ToLower(m.Type)
		if t != "user" && t != "gemini" && t != "model" {
			continue // skip system/context entries
		}
		turns++
		if ts, err := time.Parse(time.RFC3339Nano, m.Timestamp); err == nil {
			sd.Times = append(sd.Times, ts)
		}
		if t == "user" && firstUser == "" {
			txt := messageText(m)
			// Gemini's first user turn is a "<session_context>..." setup
			// injection, not a real prompt -- skip it so the title is the
			// first genuine question.
			if !strings.HasPrefix(strings.TrimSpace(txt), "<session_context>") {
				firstUser = txt
			}
		}
	}
	if turns == 0 {
		return sessiongraph.SessionData{}, false
	}
	sd.Title = trunc(firstUser, 60)
	if sd.Title == "" {
		sd.Title = "(untitled gemini session)"
	}
	sd.Summary = strings.TrimSpace(sd.Title + " " + trunc(firstUser, 400))
	return sd, true
}

func messageText(m geminiMessage) string {
	var parts []string
	for _, c := range m.Content {
		if c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func trunc(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
