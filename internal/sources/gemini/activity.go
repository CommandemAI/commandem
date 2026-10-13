package gemini

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// projectCacheLimit bounds CwdActivity's project-name->cwd cache. Gemini's
// corpus is organized per-project (unlike codex's per-session cwd), so the
// number of distinct entries is the number of projects ever used, not the
// number of session files -- a much smaller number; the limit is a safety
// net, not an expected ceiling.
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
// transcript -- and that marker never changes once written. So a known
// project's freshest activity costs one stat() per session file plus zero
// content reads of either the marker or the transcript.
type CwdActivity struct {
	mu    sync.Mutex
	cwd   map[string]string
	order []string
}

func NewCwdActivity() *CwdActivity {
	return &CwdActivity{cwd: map[string]string{}}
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
// (via readRoot) only on the first sighting of this project name. Checks
// "history" then "tmp" -- the same fallback order as projectDir/
// DiscoverProjects, since either base may hold the marker.
func (c *CwdActivity) cwdForProject(root, project string, readRoot func(string) string) string {
	c.mu.Lock()
	if cwd, ok := c.cwd[project]; ok {
		c.mu.Unlock()
		return cwd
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
	if _, exists := c.cwd[project]; !exists {
		c.order = append(c.order, project)
	}
	c.cwd[project] = cwd
	if len(c.cwd) > projectCacheLimit {
		drop := c.order[0]
		c.order = c.order[1:]
		delete(c.cwd, drop)
	}
	c.mu.Unlock()
	return cwd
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
