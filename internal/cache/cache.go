// Package cache provides a file-backed snapshot cache so CLI commands,
// the web server, and MCP can read recently-fetched state instead of
// each doing their own full source fan-out. The filesystem is the
// lock: atomic writes (via internal/store) ensure no torn reads; a
// TTL check on read keeps the data fresh.
package cache

import (
	"encoding/json"
	"os"
	"time"

	"github.com/example-org/private-repo/internal/log"
	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

const filename = "snapshot-cache.json"

// Entry holds a cached snapshot with its timestamp.
type Entry struct {
	Projects   []project.Project               `json:"projects"`
	GitData    map[string]project.GitStatus    `json:"git_data,omitempty"`
	GHData     map[string]project.GHStatus     `json:"gh_data,omitempty"`
	ClaudeData map[string]project.ClaudeStatus `json:"claude_data,omitempty"`
	VSCodeData map[string]bool                 `json:"vscode_data,omitempty"`
	Timestamp  time.Time                       `json:"timestamp"`
}

// Path returns the cache file path.
func Path() string {
	return support.Path(filename)
}

// Write atomically writes the snapshot to the cache file.
func Write(e *Entry) error {
	p := Path()
	if p == "" {
		return nil // support dir unavailable; silently skip
	}
	e.Timestamp = time.Now()
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o644)
}

// Invalidate removes the cache file so the next Read returns nil
// (forcing a full source fan-out). Errors are non-fatal: a missing
// file is fine; a permission error just means the next Read will
// see stale data and the TTL will expire it normally.
func Invalidate() {
	p := Path()
	if p == "" {
		return
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		log.Debugf("cache: invalidate failed: %v", err)
	} else if err == nil {
		log.Debugf("cache: invalidated")
	}
}

// Read loads the cached snapshot. Returns nil if the cache doesn't
// exist, can't be parsed, or is older than maxAge.
func Read(maxAge time.Duration) *Entry {
	p := Path()
	if p == "" {
		return nil
	}
	data, err := os.ReadFile(p)
	if err != nil {
		log.Debugf("cache: miss (file unreadable: %v)", err)
		return nil
	}
	var e Entry
	if err := json.Unmarshal(data, &e); err != nil {
		log.Debugf("cache: miss (parse error: %v)", err)
		return nil
	}
	age := time.Since(e.Timestamp)
	if age > maxAge {
		log.Debugf("cache: miss (expired, age %v > maxAge %v)", age, maxAge)
		return nil
	}
	log.Debugf("cache: hit (age %v)", age)
	return &e
}
