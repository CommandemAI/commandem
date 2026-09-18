package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Keep this bound identical to the classifier: the stall window is the
// minimum idle, not the maximum age. Old files need stat only, never parsing.
const stalledAgentMaxAge = 24 * time.Hour
const stalledReadBytes = 64 * 1024

type stalledActivity struct {
	ID   string
	Last time.Time
}
type stalledIndex map[string]stalledActivity

func stalledRoots() (string, string) {
	home, _ := os.UserHomeDir()
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	geminiHome := os.Getenv("GEMINI_CLI_HOME")
	if geminiHome == "" {
		geminiHome = home
	}
	return filepath.Join(codexHome, "sessions"), filepath.Join(geminiHome, ".gemini")
}

// indexStalledCorpus walks once, independent of the number of projects. The
// injected walker makes that I/O contract observable without timing assertions.
func indexStalledCorpus(root, source string, now time.Time, walk func(string, fs.WalkDirFunc) error) stalledIndex {
	out := stalledIndex{}
	projects := map[string]string{}
	_ = walk(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if source == "gemini" && (filepath.Base(filepath.Dir(path)) != "chats" || !strings.HasPrefix(d.Name(), "session-")) {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) > stalledAgentMaxAge {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		head, _ := io.ReadAll(io.LimitReader(f, stalledReadBytes))
		id := strings.TrimSuffix(d.Name(), ".jsonl")
		cwd := ""
		if source == "codex" {
			var meta struct {
				Type    string
				Payload struct {
					Cwd string
					ID  string
				}
			}
			if json.Unmarshal(bytes.SplitN(head, []byte("\n"), 2)[0], &meta) != nil || meta.Type != "session_meta" {
				return nil
			}
			cwd = meta.Payload.Cwd
			if meta.Payload.ID != "" {
				id = meta.Payload.ID
			}
		} else {
			project := filepath.Base(filepath.Dir(filepath.Dir(path)))
			var cached bool
			cwd, cached = projects[project]
			if !cached {
				for _, base := range []string{"history", "tmp"} {
					marker, err := os.Open(filepath.Join(root, base, project, ".project_root"))
					if err != nil {
						continue
					}
					b, _ := io.ReadAll(io.LimitReader(marker, 4096))
					_ = marker.Close()
					cwd = strings.TrimSpace(string(b))
					if cwd != "" {
						break
					}
				}
				projects[project] = cwd
			}
			var meta struct{ SessionID string }
			if json.Unmarshal(bytes.SplitN(head, []byte("\n"), 2)[0], &meta) == nil && meta.SessionID != "" {
				id = meta.SessionID
			}
		}
		if cwd == "" {
			return nil
		}
		// Seek rather than scanning transcript history. Gemini's final line can be
		// a multi-megabyte snapshot; mtime is the bounded activity fallback when
		// no complete tail record fits. It also prevents an active tool-only turn
		// from being flagged because its last chat message is old.
		last := info.ModTime()
		offset := max(int64(0), info.Size()-stalledReadBytes)
		_, _ = f.Seek(offset, io.SeekStart)
		tail, _ := io.ReadAll(io.LimitReader(f, stalledReadBytes))
		if offset > 0 {
			if i := bytes.IndexByte(tail, '\n'); i >= 0 {
				tail = tail[i+1:]
			} else {
				tail = nil
			}
		}
		for _, line := range bytes.Split(tail, []byte("\n")) {
			var record struct{ Timestamp time.Time }
			if json.Unmarshal(line, &record) == nil && record.Timestamp.After(last) {
				last = record.Timestamp
			}
		}
		cwd = filepath.Clean(cwd)
		if previous, ok := out[cwd]; !ok || last.After(previous.Last) {
			out[cwd] = stalledActivity{ID: id, Last: last}
		}
		return nil
	})
	return out
}
