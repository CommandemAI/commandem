package gemini

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// projectCacheLimit bounds CwdActivity's project-name->cwd cache (in
// memory AND on disk, see activitycache.go). Gemini's corpus is organized
// per-project (unlike codex's per-session cwd), so the number of distinct
// entries is the number of projects ever used, not the number of session
// files -- a much smaller number; the limit is a safety net, not an
// expected ceiling.
const projectCacheLimit = 2000

type walkDirFunc func(root string, fn fs.WalkDirFunc) error

// CwdActivity scans one or more Gemini roots (see MatrixRoot) for the
// freshest write (mtime) seen per cwd, caching each PROJECT DIRECTORY's cwd
// (its ".project_root" marker file) by name.
//
// Gemini's layout makes this cheaper than codex's: unlike a codex rollout
// (whose cwd lives inside the file itself), a Gemini session's cwd is
// resolved once per PROJECT via ~/.gemini/{history,tmp}/<project>/
// .project_root -- a tiny marker file, not the (potentially large) session
// transcript. Unlike a codex rollout, the marker is NOT append-only: it is
// written once and never grows, so Size is an EXACT-match identity check
// here (any difference, not just a shrink, means the marker was replaced),
// not a low-water mark. A known project's freshest activity costs one
// stat() of its marker (the identity check) plus one stat() per session
// file (for mtime) -- zero content reads of either the marker or the
// transcript, once cached.
//
// One instance is meant to live for a process's lifetime (internal/
// snapshot keeps a package-level instance seeded from disk -- see
// LoadCwdActivity in activitycache.go), so a cold `commandem status`
// invocation inherits whatever a prior process already learned.
type CwdActivity struct {
	mu      sync.Mutex
	entries map[string]cacheEntry // project name -> {cwd, marker size, touched}
	dirty   bool
}

// NewCwdActivity returns an empty, ready-to-use scanner with no disk
// backing (used by tests and anywhere a fresh, unseeded cache is wanted).
// Production callers should prefer LoadCwdActivity (activitycache.go).
func NewCwdActivity() *CwdActivity {
	return &CwdActivity{entries: map[string]cacheEntry{}}
}

// Scan walks root/tmp/*/chats for session-*.jsonl files and returns the
// freshest mtime seen per cwd. A missing/unreadable root yields an empty
// map, never an error (DiscoverProjects' contract).
func (c *CwdActivity) Scan(root string) map[string]time.Time {
	return c.scan(root, filepath.WalkDir, readProjectRoot)
}

// scan is the injectable core: walk enumerates session files, readRoot reads
// one project directory's ".project_root" marker. Exposed so a test can
// assert readRoot is NOT called again for a project already in the cache.
func (c *CwdActivity) scan(root string, walk walkDirFunc, readRoot func(dir string) string) map[string]time.Time {
	out := map[string]time.Time{}
	tmpRoot := filepath.Join(root, "tmp")
	_ = walk(tmpRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), "session-") || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if filepath.Base(filepath.Dir(path)) != "chats" {
			return nil
		}
		project := filepath.Base(filepath.Dir(filepath.Dir(path)))
		if project == "" || project == "." {
			return nil
		}
		cwd := c.cwdForProject(root, project, readRoot)
		if cwd == "" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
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

// cwdForProject returns project's cwd, reading its .project_root marker
// (via readRoot) on the first sighting of this project name, OR when the
// marker's current size no longer matches the size recorded at the last
// read (the identity-mismatch case: the project directory was removed and
// a different one created with the same name). Checks "history" then
// "tmp" -- the same fallback order as projectDir/DiscoverProjects, since
// either base may hold the marker.
func (c *CwdActivity) cwdForProject(root, project string, readRoot func(string) string) string {
	now := time.Now()
	size := markerSize(root, project)

	c.mu.Lock()
	if e, ok := c.entries[project]; ok && size == e.Size {
		e.Touched = now
		c.entries[project] = e
		c.mu.Unlock()
		return e.Cwd
	}
	c.mu.Unlock()

	var cwd string
	for _, base := range []string{"history", "tmp"} {
		cwd = readRoot(filepath.Join(root, base, project))
		if cwd != "" {
			break
		}
	}

	c.mu.Lock()
	c.entries[project] = cacheEntry{Cwd: cwd, Size: size, Touched: now}
	c.dirty = true
	if len(c.entries) > projectCacheLimit {
		c.entries = evictOldest(c.entries, projectCacheLimit)
	}
	c.mu.Unlock()
	return cwd
}

// markerSize returns the size of project's ".project_root" marker
// (checking "history" then "tmp"), or 0 if neither exists. Used ONLY for
// the identity check above -- it costs one stat(), never a content read.
func markerSize(root, project string) int64 {
	for _, base := range []string{"history", "tmp"} {
		if info, err := os.Stat(filepath.Join(root, base, project, ".project_root")); err == nil {
			return info.Size()
		}
	}
	return 0
}

// readProjectRoot reads dir's ".project_root" marker (a few bytes: the
// absolute working_dir path), bounded, never fatal.
func readProjectRoot(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, ".project_root"))
	if err != nil {
		return ""
	}
	return filepath.Clean(strings.TrimSpace(string(b)))
}
