package codex

import (
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// cwdCacheLimit bounds the retained cache in memory and on disk. A scan
// can stage up to this many additional entries without displacing paths
// it has yet to visit.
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
	mu       sync.Mutex
	entries  map[string]cacheEntry // path -> {cwd, size, touched}
	dirty    bool                  // retained mappings changed since the last successful save
	revision uint64                // guards changes made during a concurrent save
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
	return c.ScanRoots([]string{root})
}

// ScanRoots treats all configured profile roots as one activity scan so
// scanning an earlier profile cannot displace a later profile's live entries.
func (c *CwdActivity) ScanRoots(roots []string) map[string]time.Time {
	return c.scanRoots(roots, filepath.WalkDir, readCwd)
}

func (c *CwdActivity) scan(root string, walk walkDirFunc, readFirst func(string) string) map[string]time.Time {
	return c.scanRoots([]string{root}, walk, readFirst)
}

func (c *CwdActivity) scanRoots(roots []string, walk walkDirFunc, readFirst func(string) string) map[string]time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	started := time.Now()
	out := map[string]time.Time{}
	pending := map[string]cacheEntry{}
	changed := false
	for _, root := range roots {
		_ = walk(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			size := info.Size()
			entry, retained := c.entries[path]
			if !retained {
				entry = pending[path]
			}
			if entry.Touched.IsZero() || size < entry.Size {
				entry = cacheEntry{Cwd: readFirst(path), Size: size}
				changed = changed || retained
			}
			entry.Touched = started
			if retained {
				c.entries[path] = entry
			} else if _, staged := pending[path]; staged || len(pending) < cwdCacheLimit {
				pending[path] = entry
			}
			if entry.Cwd == "" {
				return nil
			}
			cwd := filepath.Clean(entry.Cwd)
			if cur, seen := out[cwd]; !seen || info.ModTime().After(cur) {
				out[cwd] = info.ModTime()
			}
			return nil
		})
	}

	// Preserve entries seen on this pass. Evicting them for each miss
	// makes a fixed walk order evict the next hit before reading it.
	// Unobserved paths make room when the archive changes.
	shortage := len(c.entries) + len(pending) - cwdCacheLimit
	if shortage > 0 {
		for path, entry := range c.entries {
			if !entry.Touched.Equal(started) {
				delete(c.entries, path)
				shortage--
				if shortage == 0 {
					break
				}
			}
		}
	}
	for path, entry := range pending {
		if len(c.entries) == cwdCacheLimit {
			break
		}
		c.entries[path] = entry
		changed = true
	}
	if changed {
		c.dirty = true
		c.revision++
	}
	return out
}
