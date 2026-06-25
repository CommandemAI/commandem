// Package codex reads OpenAI codex coding sessions for the cross-agent session
// graph. codex stores each session as ~/.codex/sessions/<YYYY>/<MM>/<DD>/
// rollout-<ts>-<uuid>.jsonl, where a `session_meta` line carries the cwd (so a
// session can be scoped to a polaris project) and `event_msg/user_message` +
// `event_msg/agent_message` lines carry the turns. We extract the neutral
// SessionData the graph engine consumes -- no codex-specific structure leaks
// past this package. This is an EXTERNAL contract (codex's on-disk format);
// re-verify on a codex upgrade, same caution as the claude reader.
package codex

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/example-org/private-repo/internal/sessiongraph"
)

const parseCapLines = 2000 // bound per-file scanning on a long transcript

func sessionsRoot() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	root := filepath.Join(home, ".codex", "sessions")
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return "", false
	}
	return root, true
}

// Sessions returns the codex sessions whose cwd matches workingDir, as
// graph-ready SessionData (Source="codex"). Missing codex install -> nil.
func Sessions(workingDir string) ([]sessiongraph.SessionData, error) {
	root, ok := sessionsRoot()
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

	sc := bufio.NewScanner(f)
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
		sd.ID = strings.TrimSuffix(filepath.Base(path), ".jsonl")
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
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
