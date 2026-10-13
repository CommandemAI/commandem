package codex

import (
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// cwdCacheLimit bounds CwdActivity's in-memory path->cwd cache so a
// long-lived process (the `commandem stream`/daemon loop) can't grow it
// without end across months of rollout files. FIFO eviction, like
// claude.recordCache -- a dropped entry just costs one more cheap read if
// that exact file is ever rescanned, never a correctness issue.
const cwdCacheLimit = 8000

// walkDirFunc matches filepath.WalkDir's signature; a test substitutes a
// synthetic walker so the cache-hit contract is assertable without a real
// multi-gigabyte corpus on disk.
type walkDirFunc func(root string, fn fs.WalkDirFunc) error

// CwdActivity scans one or more codex sessions roots for the freshest
// write (mtime) seen per cwd, caching each file's cwd by PATH ALONE.
//
// Why path-alone (not path+mtime+size): a rollout's session_meta line --
// the ONLY place its cwd lives -- is written once at session start and
// never rewritten; only the file's SIZE and MTIME change as the session is
// appended to. So once a file's cwd is known, re-reading it on a later tick
// buys nothing. In steady state (no brand-new session files since the last
// scan) every already-seen file costs exactly one stat() (via
// fs.DirEntry.Info() during the walk) and zero opens -- see activity_test.go
// TestCwdActivity_CachedSecondScanNoReread.
//
// One instance is meant to live for a process's lifetime (internal/snapshot
// keeps a package-level instance), so the amortization above actually
// happens across `commandem stream`/daemon ticks; a fresh one-shot CLI
// invocation pays the first-scan cost once, same as every other in-memory
// cache in this codebase (e.g. claude.recordCache).
type CwdActivity struct {
	mu    sync.Mutex
	cwd   map[string]string // path -> cwd ("" cached too: a non-session_meta/malformed file is never re-opened)
	order []string          // insertion order, for FIFO eviction
}

// NewCwdActivity returns an empty, ready-to-use scanner.
func NewCwdActivity() *CwdActivity {
	return &CwdActivity{cwd: map[string]string{}}
}

// Scan walks root (a codex sessions directory -- see MatrixSessionsRoot) and
// returns the freshest mtime seen per cwd across every *.jsonl rollout under
// it. A missing/unreadable root yields an empty map, never an error (the
// same best-effort contract as Sessions/DiscoverProjects).
func (c *CwdActivity) Scan(root string) map[string]time.Time {
	return c.scan(root, filepath.WalkDir, readCwd)
}

// scan is the injectable core: walk enumerates files, readFirst extracts one
// file's cwd (a bounded first-line read). Exposed so a test can assert
// readFirst is NOT called again for a path already in the cache.
func (c *CwdActivity) scan(root string, walk walkDirFunc, readFirst func(string) string) map[string]time.Time {
	out := map[string]time.Time{}
	_ = walk(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		cwd := c.cwdFor(path, readFirst)
		if cwd == "" {
			return nil
		}
		cwd = filepath.Clean(cwd)
		if cur, seen := out[cwd]; !seen || info.ModTime().After(cur) {
			out[cwd] = info.ModTime()
		}
		return nil
	})
	return out
}

// cwdFor returns path's cwd, reading it (via readFirst) only on the first
// sighting of this exact path.
func (c *CwdActivity) cwdFor(path string, readFirst func(string) string) string {
	c.mu.Lock()
	if cwd, ok := c.cwd[path]; ok {
		c.mu.Unlock()
		return cwd
	}
	c.mu.Unlock()

	cwd := readFirst(path)

	c.mu.Lock()
	if _, exists := c.cwd[path]; !exists {
		c.order = append(c.order, path)
	}
	c.cwd[path] = cwd
	if len(c.cwd) > cwdCacheLimit {
		drop := c.order[0]
		c.order = c.order[1:]
		delete(c.cwd, drop)
	}
	c.mu.Unlock()
	return cwd
}
