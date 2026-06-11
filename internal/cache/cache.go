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

// Entry holds a cached snapshot with its timestamp. It stores ONLY the
// merged Projects: the per-source maps (git/gh/claude/vscode) used to be
// stored alongside, but every project already carries its merged
// Git/GH/Claude/VSCodeOpen, so the maps were a second serialized copy of
// the same data -- doubling the cache file and its marshal/unmarshal cost
// on every read/write (every stream tick). Consumers that need the git/gh
// maps reconstruct them from Projects on read (see status.go). Old cache
// files carrying the extra fields still parse (unknown JSON fields are
// ignored).
type Entry struct {
	Projects  []project.Project `json:"projects"`
	Timestamp time.Time         `json:"timestamp"`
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
