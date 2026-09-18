// Package codex reads OpenAI codex coding sessions for the cross-agent session
// graph. codex stores each session as ~/.codex/sessions/<YYYY>/<MM>/<DD>/
// rollout-<ts>-<uuid>.jsonl, where a `session_meta` line carries the cwd (so a
// session can be scoped to a commandem project) and `event_msg/user_message` +
// `event_msg/agent_message` lines carry the turns. We extract the neutral
// SessionData the graph engine consumes -- no codex-specific structure leaks
// past this package. This is an EXTERNAL contract (codex's on-disk format);
// re-verify on a codex upgrade, same caution as the claude reader.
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

const parseCapLines = 2000 // bound per-file scanning on a long transcript

func sessionsRoot() (string, bool) {
	return sessionsRootAt("")
}

func sessionsRootAt(configured string) (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	root := filepath.Join(home, ".codex", "sessions")
	if configured == "" {
		configured = os.Getenv("CODEX_HOME")
	}
	if configured != "" {
		root = filepath.Join(configured, "sessions")
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return "", false
	}
	return root, true
}

// Discovered is a project found in codex history: its real working_dir (from a
// session's cwd) and how many codex sessions it has.
type Discovered struct {
	WorkingDir   string
	SessionCount int
}

// DiscoverProjects enumerates every working_dir codex has sessions for, so
// `commandem import` can register projects you've used codex (OpenAI) in -- not
// just claude. Reads only the session_meta line of each rollout for the cwd.
func DiscoverProjects() []Discovered {
	root, ok := sessionsRoot()
	if !ok {
		return nil
	}
	counts := map[string]int{}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if cwd := readCwd(path); cwd != "" {
			counts[cwd]++
		}
		return nil
	})
	return discoveredFrom(counts)
}

// readCwd reads just the session_meta line's cwd (cheap; no full parse).
func readCwd(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	if sc.Scan() {
		var line struct {
			Type    string `json:"type"`
			Payload struct {
				Cwd string `json:"cwd"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Type == "session_meta" {
			return line.Payload.Cwd
		}
	}
	return ""
}

func discoveredFrom(counts map[string]int) []Discovered {
	home, _ := os.UserHomeDir()
	var out []Discovered
	for cwd, n := range counts {
		if cwd == "" || cwd == "/" || (home != "" && cwd == home) {
			continue
		}
		if strings.HasPrefix(cwd, "/tmp") || strings.HasPrefix(cwd, "/private/tmp") {
			continue
		}
		if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
			continue
		}
		out = append(out, Discovered{WorkingDir: cwd, SessionCount: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionCount > out[j].SessionCount })
	return out
}

// Sessions returns the codex sessions whose cwd matches workingDir, as
// graph-ready SessionData (Source="codex"). Missing codex install -> nil.
func Sessions(workingDir string) ([]sessiongraph.SessionData, error) {
	return SessionsAt("", workingDir)
}

func SessionsAt(home, workingDir string) ([]sessiongraph.SessionData, error) {
	root, ok := sessionsRootAt(home)
	if !ok {
		return nil, nil
	}
	want := filepath.Clean(workingDir)
	var out []sessiongraph.SessionData
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if sd, cwd, ok := parseFile(path); ok && filepath.Clean(cwd) == want {
			out = append(out, sd)
		}
		return nil
	})
	return out, nil
}

// parseFile extracts the session's cwd + SessionData from one rollout jsonl.
func parseFile(path string) (sessiongraph.SessionData, string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return sessiongraph.SessionData{}, "", false
	}
	defer f.Close()
	return parseReader(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
}

// parseReader is the pure core of parseFile: it folds a codex session JSONL
// stream into a SessionData, using idFallback when no session_meta id is found.
// Total -- malformed lines and payloads are skipped, never fatal -- so a corrupt
// or truncated transcript degrades to a partial/empty session rather than a
// panic. Split out so the fold is fuzzable without a temp file.
func parseReader(r io.Reader, idFallback string) (sessiongraph.SessionData, string, bool) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	var sd sessiongraph.SessionData
	sd.Source = "codex"
	var cwd, firstUser string
	turns := 0

	for n := 0; sc.Scan() && n < parseCapLines; n++ {
		var line struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, line.Timestamp)

		switch line.Type {
		case "session_meta":
			var p struct {
				ID        string `json:"id"`
				Cwd       string `json:"cwd"`
				Timestamp string `json:"timestamp"`
			}
			if json.Unmarshal(line.Payload, &p) == nil {
				cwd = p.Cwd
				if p.ID != "" {
					sd.ID = p.ID
				}
			}
		case "event_msg":
			var p struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			}
			if json.Unmarshal(line.Payload, &p) != nil {
				continue
			}
			if p.Type == "user_message" || p.Type == "agent_message" {
				turns++
				if !ts.IsZero() {
					sd.Times = append(sd.Times, ts)
				}
				if p.Type == "user_message" && firstUser == "" {
					if mp := sessiongraph.MeaningfulPrompt(p.Message); mp != "" {
						firstUser = mp
					}
				}
			}
		}
	}

	if sd.ID == "" {
		sd.ID = idFallback
	}
	if turns == 0 {
		return sessiongraph.SessionData{}, cwd, false // empty/aborted session
	}
	sd.Title = trunc(firstUser, 60)
	if sd.Title == "" {
		sd.Title = "(untitled codex session)"
	}
	sd.Summary = strings.TrimSpace(sd.Title + " " + trunc(firstUser, 400))
	return sd, cwd, true
}

func trunc(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if r := []rune(s); n >= 0 && len(r) > n {
		return string(r[:n])
	}
	return s
}

// SearchSessions returns the codex sessions whose cwd matches workingDir
// with their FULL turns, for cross-engine conversation search
// (`chatsearch`). Sessions() carries only the summary; this collects every
// user_message/agent_message. Missing codex install -> nil.
func SearchSessions(workingDir string) ([]sessiongraph.ConvSession, error) {
	root, ok := sessionsRoot()
	if !ok {
		return nil, nil
	}
	want := filepath.Clean(workingDir)
	var out []sessiongraph.ConvSession
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if cs, cwd, ok := parseConvFile(path); ok && filepath.Clean(cwd) == want {
			out = append(out, cs)
		}
		return nil
	})
	return out, nil
}

func parseConvFile(path string) (sessiongraph.ConvSession, string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return sessiongraph.ConvSession{}, "", false
	}
	defer f.Close()
	return parseConvReader(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
}

// parseConvReader folds a codex rollout JSONL into a ConvSession carrying
// every turn (vs parseReader, which keeps only the first prompt for the
// graph). Total: malformed lines are skipped, never fatal.
func parseConvReader(r io.Reader, idFallback string) (sessiongraph.ConvSession, string, bool) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	cs := sessiongraph.ConvSession{Source: "codex"}
	var cwd, firstUser string

	for n := 0; sc.Scan() && n < parseCapLines; n++ {
		var line struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, line.Timestamp)

		switch line.Type {
		case "session_meta":
			var p struct {
				ID  string `json:"id"`
				Cwd string `json:"cwd"`
			}
			if json.Unmarshal(line.Payload, &p) == nil {
				cwd = p.Cwd
				if p.ID != "" {
					cs.ID = p.ID
				}
			}
		case "event_msg":
			var p struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			}
			if json.Unmarshal(line.Payload, &p) != nil {
				continue
			}
			role := ""
			switch p.Type {
			case "user_message":
				role = "user"
			case "agent_message":
				role = "assistant"
			default:
				continue
			}
			text := strings.TrimSpace(p.Message)
			if text == "" {
				continue
			}
			cs.Turns = append(cs.Turns, sessiongraph.ConvTurn{Role: role, Text: text, TS: ts})
			if !ts.IsZero() && ts.After(cs.LastActivity) {
				cs.LastActivity = ts
			}
			if role == "user" && firstUser == "" {
				if mp := sessiongraph.MeaningfulPrompt(text); mp != "" {
					firstUser = mp
				}
			}
		}
	}

	if cs.ID == "" {
		cs.ID = idFallback
	}
	if len(cs.Turns) == 0 {
		return sessiongraph.ConvSession{}, "", false
	}
	cs.Title = trunc(firstUser, 60)
	return cs, cwd, true
}
