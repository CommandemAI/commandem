package checks

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// HistoryEntry is one event in the append-only history.jsonl. Mirrors
// beacon's event vocabulary (check_failed, check_recovered, completed,
// stopped, started, error) so consumers can switch between sources
// without rewriting their decoder.
type HistoryEntry struct {
	TS      time.Time      `json:"ts"`
	Project string         `json:"project"`
	Event   string         `json:"event"`
	Detail  map[string]any `json:"detail,omitempty"`
}

// History is the append-only on-disk log of state transitions
// (check_failed, check_recovered, etc.). Phase 11c — replaces beacon's
// history.jsonl. Located at ~/Library/Application Support/polaris/
// history.jsonl.
type History struct {
	path string
	mu   sync.Mutex
}

// HistoryPath returns the canonical on-disk location.
func HistoryPath() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Library", "Application Support", "polaris", "history.jsonl")
	}
	return ""
}

// OpenHistory returns a History handle at the canonical location.
func OpenHistory() (*History, error) {
	return OpenHistoryAt(HistoryPath())
}

// OpenHistoryAt returns a History handle at an explicit path. Doesn't
// open a long-lived file descriptor — each Append opens/writes/closes
// so external tools can tail the file without polaris holding it
// locked. Path injection exists for testability.
func OpenHistoryAt(p string) (*History, error) {
	if p == "" {
		return nil, errors.New("could not determine history path")
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create history dir: %w", err)
	}
	return &History{path: p}, nil
}

// Append writes one event to history.jsonl. Safe for concurrent use.
func (h *History) Append(e HistoryEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	data, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal history entry: %w", err)
	}
	f, err := os.OpenFile(h.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open history: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if _, err := f.Write([]byte("\n")); err != nil {
		return err
	}
	return nil
}

// Tail returns the last n entries from history.jsonl, oldest-first.
// Used by `polaris history`. Reads the whole file because the file is
// small enough (entries are state transitions, not every tick); switch
// to reverse-seek when growth justifies it.
func (h *History) Tail(n int) ([]HistoryEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f, err := os.Open(h.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("open history: %w", err)
	}
	defer f.Close()
	var entries []HistoryEntry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var e HistoryEntry
		if err := json.Unmarshal(line, &e); err != nil {
			// Skip malformed lines rather than abort — history is
			// append-only and corruption shouldn't kill the reader.
			continue
		}
		entries = append(entries, e)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if n > 0 && len(entries) > n {
		entries = entries[len(entries)-n:]
	}
	return entries, nil
}
