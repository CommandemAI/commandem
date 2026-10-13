package codex

import (
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// cwdCacheLimit bounds CwdActivity's cache (in memory AND on disk, see
// activitycache.go) so a long-lived process (the `commandem stream`/daemon
// loop) -- or the persisted file across many process lifetimes -- can't
// grow it without end across months of rollout files. Least-recently-
// touched eviction (evictOldest): a dropped entry just costs one more
// cheap read if that exact file is ever rescanned, never a correctness
// issue.
const cwdCacheLimit = 8000

// walkDirFunc matches filepath.WalkDir's signature; a test substitutes a
// synthetic walker so the cache-hit contract is assertable without a real
// multi-gigabyte corpus on disk.
type walkDirFunc func(root string, fn fs.WalkDirFunc) error

// CwdActivity scans one or more codex sessions roots for the freshest
// write (mtime) seen per cwd, caching each file's cwd by PATH.
//
// Why path (not path+mtime+size as the cache KEY): a rollout's
// session_meta line -- the ONLY place its cwd lives -- is written once at
// session start and never rewritten; only the file's SIZE and MTIME
// change as the session is appended to. So once a file's cwd is known,
// re-reading it on a later tick buys nothing. In steady state (no
// brand-new session files since the last scan) every already-seen file
// costs exactly one stat() (via fs.DirEntry.Info() during the walk) and
// zero opens -- see activity_test.go TestCwdActivity_CachedSecondScanNoReread.
//
// Size IS still tracked per entry, as a cheap IDENTITY check, not a
// freshness check: codex rollouts are append-only while a session is
// active, so a legitimate file at a given path only ever GROWS. If a
// later observation's size is SMALLER than the stored size, the path
// cannot be the same file -- it was deleted and something else was
// created at the exact same name -- so the cwd is re-read rather than
// trusted. See cwdFor.
//
// One instance is meant to live for a process's lifetime (internal/
// snapshot keeps a package-level instance seeded from disk -- see
// LoadCwdActivity in activitycache.go), so the amortization above
// happens both WITHIN one long-lived `commandem stream`/daemon run and
// ACROSS separate one-shot CLI invocations (`commandem status`), which
// would otherwise each pay the full cold-scan cost.
type CwdActivity struct {
	mu      sync.Mutex
	entries map[string]cacheEntry // path -> {cwd, size, touched}
	dirty   bool                  // true when an entry was added/changed since the last successful SaveIfDirty
}

// NewCwdActivity returns an empty, ready-to-use scanner with no disk
// backing (used by tests and anywhere a fresh, unseeded cache is wanted).
// Production callers should prefer LoadCwdActivity (activitycache.go).
func NewCwdActivity() *CwdActivity {
	return &CwdActivity{entries: map[string]cacheEntry{}}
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
		cwd := c.cwdFor(path, info.Size(), readFirst)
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

// cwdFor returns path's cwd. It reads (via readFirst) only on the first
// sighting of this exact path, OR when size is SMALLER than the size
// recorded at the last read -- the identity-mismatch case (a deleted file
// replaced by a different one at the same path). Every observation
// (hit or miss) refreshes the entry's Touched stamp, so eviction drops
// paths that have actually stopped appearing in a scan, never ones still
// being walked every tick.
func (c *CwdActivity) cwdFor(path string, size int64, readFirst func(string) string) string {
	now := time.Now()

	c.mu.Lock()
	if e, ok := c.entries[path]; ok && size >= e.Size {
		e.Touched = now
		c.entries[path] = e
		c.mu.Unlock()
		return e.Cwd
	}
	c.mu.Unlock()

	cwd := readFirst(path)

	c.mu.Lock()
	c.entries[path] = cacheEntry{Cwd: cwd, Size: size, Touched: now}
	c.dirty = true
	if len(c.entries) > cwdCacheLimit {
		c.entries = evictOldest(c.entries, cwdCacheLimit)
	}
	c.mu.Unlock()
	return cwd
}
