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
	"io"
	"os"
	"path/filepath"
	"sort"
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

// Discovered is a project found in gemini history: its real working_dir (from
// the project's .project_root) and how many gemini sessions it has.
type Discovered struct {
	WorkingDir   string
	SessionCount int
}

// DiscoverProjects enumerates every working_dir gemini has sessions for, so
// `polaris import` can register projects you've used the Gemini CLI in.
func DiscoverProjects() []Discovered {
	root, ok := geminiHome()
	if !ok {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(root, "history"))
	if err != nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	var out []Discovered
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, "history", e.Name(), ".project_root"))
		if err != nil {
			continue
		}
		cwd := filepath.Clean(strings.TrimSpace(string(b)))
		if cwd == "" || cwd == "/" || (home != "" && cwd == home) ||
			strings.HasPrefix(cwd, "/tmp") || strings.HasPrefix(cwd, "/private/tmp") {
			continue
		}
		if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
			continue
		}
		n := 0
		if ce, err := os.ReadDir(filepath.Join(root, "tmp", e.Name(), "chats")); err == nil {
			for _, c := range ce {
				if !c.IsDir() && strings.HasPrefix(c.Name(), "session-") && strings.HasSuffix(c.Name(), ".jsonl") {
					n++
				}
			}
		}
		if n > 0 {
			out = append(out, Discovered{WorkingDir: cwd, SessionCount: n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionCount > out[j].SessionCount })
	return out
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
	return parseReader(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
}

// parseReader is the pure core of parseFile: it folds gemini's event-sourced
// session JSONL (each "$set" line carries the newest full message snapshot) into
// a SessionData, using idFallback when no sessionId is seen. Total -- malformed
// lines and entries are skipped -- so a corrupt or truncated chat degrades to a
// partial/empty session rather than a panic. Split out so the fold is fuzzable
// without a temp file.
func parseReader(r io.Reader, idFallback string) (sessiongraph.SessionData, bool) {
	sc := bufio.NewScanner(r)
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
		sd.ID = idFallback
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
			// Strip the "<session_context>..." setup injection so the title is
			// the first real question (shared cleaner across all parsers).
			if mp := sessiongraph.MeaningfulPrompt(messageText(m)); mp != "" {
				firstUser = mp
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
	if r := []rune(s); n >= 0 && len(r) > n {
		return string(r[:n])
	}
	return s
}
